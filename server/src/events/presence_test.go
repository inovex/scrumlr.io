package events

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"pgregory.net/rapid"
	"scrumlr.io/server/eventfilter"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/websocket"
)

// testingT is what mockery mocks need; *testing.T and *rapid.T both provide it.
type testingT interface {
	mock.TestingT
	Cleanup(func())
}

// fakeConnection records the events written to it, in order. It is a pointer type, so
// every instance is a distinct connection, like a browser tab.
type fakeConnection struct {
	mu       sync.Mutex
	received []*realtime.BoardEvent
	aborted  []string
	writeErr error
}

func (c *fakeConnection) WriteJSON(_ context.Context, data any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.writeErr != nil {
		return c.writeErr
	}
	if event, ok := data.(*realtime.BoardEvent); ok {
		c.received = append(c.received, event)
	}
	return nil
}

func (c *fakeConnection) Read(_ context.Context) (websocket.MessageType, []byte, error) {
	return 0, nil, errors.New("not readable")
}

func (c *fakeConnection) Close(_ string) error { return nil }

func (c *fakeConnection) Abort(reason string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.aborted = append(c.aborted, reason)
	return nil
}

func (c *fakeConnection) events() []*realtime.BoardEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]*realtime.BoardEvent{}, c.received...)
}

func (c *fakeConnection) abortReasons() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.aborted...)
}

// newRealManager builds the real board connection manager with a controllable board channel.
func newRealManager(t testingT) (*boardConnectionManager, func() chan *realtime.BoardEvent) {
	var mu sync.Mutex
	var channel chan *realtime.BoardEvent
	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, string) (chan *realtime.BoardEvent, error) {
			mu.Lock()
			defer mu.Unlock()
			channel = make(chan *realtime.BoardEvent)
			return channel, nil
		}).Maybe()
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Filter(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, event *realtime.BoardEvent, _, _ uuid.UUID) *realtime.BoardEvent {
			return event
		}).Maybe()

	manager := NewBoardConnectionManager(broker, timeprovider.NewMockTimeProvider(t), filter).(*boardConnectionManager)
	return manager, func() chan *realtime.BoardEvent {
		mu.Lock()
		defer mu.Unlock()
		return channel
	}
}

// presenceStore is a session service fake that records the persisted connection state.
type presenceStore struct {
	mu          sync.Mutex
	connected   map[uuid.UUID]bool
	disconnects int
	slow        bool
}

func newPresenceStore() *presenceStore {
	return &presenceStore{connected: map[uuid.UUID]bool{}}
}

func (s *presenceStore) set(user uuid.UUID, value bool) {
	if s.slow {
		// widen the window between deciding and persisting to provoke races
		time.Sleep(time.Duration(rand.IntN(200)) * time.Microsecond)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connected[user] = value
	if !value {
		s.disconnects++
	}
}

func (s *presenceStore) isConnected(user uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected[user]
}

func (s *presenceStore) disconnectCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.disconnects
}

func (s *presenceStore) service(t testingT) sessions.SessionService {
	service := sessions.NewMockSessionService(t)
	service.EXPECT().Connect(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _, user uuid.UUID) error {
			s.set(user, true)
			return nil
		}).Maybe()
	service.EXPECT().Disconnect(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _, user uuid.UUID) error {
			s.set(user, false)
			return nil
		}).Maybe()
	return service
}

func newPresenceListener(t testingT, manager BoardConnectionManager, store *presenceStore) *eventListener {
	return NewEventListener(websocket.NewMockUpgrader(t), false, manager, NewMockSessionRequestConnectionManager(t), store.service(t), notes.NewMockNotesService(t)).(*eventListener)
}

// Property: for any sequence of opening and closing connections (several users, several
// tabs each), a user is persisted as connected exactly while at least one of their
// connections is open, and a disconnect is only persisted when the last one closes.
func TestBoardPresence_ConnectedIffAnyConnectionOpen(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		manager, _ := newRealManager(rt)
		store := newPresenceStore()
		listener := newPresenceListener(rt, manager, store)
		boardId := uuid.New()
		users := []uuid.UUID{uuid.New(), uuid.New()}

		type openConnection struct {
			connection *fakeConnection
			user       uuid.UUID
		}
		var open []openConnection
		expectedDisconnects := 0
		openFor := func(user uuid.UUID) int {
			count := 0
			for _, c := range open {
				if c.user == user {
					count++
				}
			}
			return count
		}

		rt.Repeat(map[string]func(*rapid.T){
			"open": func(rt *rapid.T) {
				user := users[rapid.IntRange(0, len(users)-1).Draw(rt, "user")]
				connection := &fakeConnection{}
				if err := listener.joinBoard(context.Background(), connection, boardId, user); err != nil {
					rt.Fatalf("join failed: %v", err)
				}
				open = append(open, openConnection{connection, user})
			},
			"close": func(rt *rapid.T) {
				if len(open) == 0 {
					rt.Skip("no open connection")
				}
				i := rapid.IntRange(0, len(open)-1).Draw(rt, "connection")
				closing := open[i]
				open = append(open[:i], open[i+1:]...)
				listener.leaveBoard(context.Background(), closing.connection, boardId, closing.user)
				if openFor(closing.user) == 0 {
					expectedDisconnects++
				}
			},
			"": func(rt *rapid.T) {
				for _, user := range users {
					if store.isConnected(user) != (openFor(user) > 0) {
						rt.Fatalf("user persisted connected=%v with %d open connections", store.isConnected(user), openFor(user))
					}
				}
				if store.disconnectCount() != expectedDisconnects {
					rt.Fatalf("persisted %d disconnects, expected %d", store.disconnectCount(), expectedDisconnects)
				}
			},
		})

		for _, c := range open {
			listener.leaveBoard(context.Background(), c.connection, boardId, c.user)
		}
	})
}

// Concurrency: tabs of one user open and close in parallel (reconnects, several tabs).
// After everything settled, the persisted state must match the connections left open.
func TestBoardPresence_ConcurrentJoinAndLeave_EndsInConsistentState(t *testing.T) {
	for iteration := range 100 {
		manager, _ := newRealManager(t)
		store := newPresenceStore()
		store.slow = true
		listener := newPresenceListener(t, manager, store)
		boardId := uuid.New()
		userId := uuid.New()
		stayOpen := iteration%2 == 0
		var remaining *fakeConnection

		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				connection := &fakeConnection{}
				assert.NoError(t, listener.joinBoard(context.Background(), connection, boardId, userId))
				listener.leaveBoard(context.Background(), connection, boardId, userId)
			})
		}
		if stayOpen {
			remaining = &fakeConnection{}
			wg.Go(func() {
				assert.NoError(t, listener.joinBoard(context.Background(), remaining, boardId, userId))
			})
		}
		wg.Wait()

		if store.isConnected(userId) != stayOpen {
			t.Fatalf("iteration %d: persisted connected=%v but a connection stays open=%v", iteration, store.isConnected(userId), stayOpen)
		}
		if remaining != nil {
			listener.leaveBoard(context.Background(), remaining, boardId, userId)
		}
		if listener.sessionLocks.size() != 0 {
			t.Fatalf("iteration %d: %d session locks leaked", iteration, listener.sessionLocks.size())
		}
	}
}

// The per-user lock must be released even if persisting the state panics, otherwise the
// user could never connect to the board again until the server restarts.
func TestSessionLocks_PanickingAction_DoesNotBlockTheUser(t *testing.T) {
	locks := newSessionLocks()
	boardId := uuid.New()
	userId := uuid.New()

	assert.Panics(t, func() {
		locks.with(boardId, userId, func() { panic("connect failed") })
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		locks.with(boardId, userId, func() {})
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("session lock is still held after a panicking action")
	}
	assert.Equal(t, 0, locks.size())
}

// Property: actions of the same board and user never overlap, whatever the interleaving.
func TestSessionLocks_SerializeActionsOfSameUser(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		locks := newSessionLocks()
		boardId := uuid.New()
		users := []uuid.UUID{uuid.New(), uuid.New()}
		workers := rapid.IntRange(2, 12).Draw(rt, "workers")
		active := map[uuid.UUID]*atomic.Int32{users[0]: {}, users[1]: {}}
		var overlaps atomic.Int32

		var wg sync.WaitGroup
		for i := range workers {
			user := users[i%len(users)]
			wg.Go(func() {
				locks.with(boardId, user, func() {
					if active[user].Add(1) > 1 {
						overlaps.Add(1)
					}
					time.Sleep(time.Duration(rand.IntN(50)) * time.Microsecond)
					active[user].Add(-1)
				})
			})
		}
		wg.Wait()

		if overlaps.Load() != 0 {
			rt.Fatalf("%d overlapping actions for the same user", overlaps.Load())
		}
		if locks.size() != 0 {
			rt.Fatalf("%d session locks leaked", locks.size())
		}
	})
}

// blockingConnection stays open until closeFromClient is called, like a browser tab.
type blockingConnection struct {
	fakeConnection
	closed   chan struct{}
	once     sync.Once
	initErr  error
	closeMux sync.Mutex
	closes   int
}

func newBlockingConnection() *blockingConnection {
	return &blockingConnection{closed: make(chan struct{})}
}

func (c *blockingConnection) WriteJSON(ctx context.Context, data any) error {
	if event, ok := data.(*realtime.BoardEvent); ok && event.Type == realtime.BoardEventInit && c.initErr != nil {
		return c.initErr
	}
	return c.fakeConnection.WriteJSON(ctx, data)
}

func (c *blockingConnection) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	select {
	case <-c.closed:
	case <-ctx.Done():
	}
	return 0, nil, errors.New("closed by client")
}

func (c *blockingConnection) Close(_ string) error {
	c.closeMux.Lock()
	defer c.closeMux.Unlock()
	c.closes++
	return nil
}

func (c *blockingConnection) closeCount() int {
	c.closeMux.Lock()
	defer c.closeMux.Unlock()
	return c.closes
}

func (c *blockingConnection) closeFromClient() { c.once.Do(func() { close(c.closed) }) }

func openBoardSocketAsync(listener EventListener, ctx context.Context) chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		listener.OpenBoardSocket(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", "/boards", nil))
	}()
	return done
}

func boardContext(t *testing.T, boardId, userId uuid.UUID) context.Context {
	ctx := context.WithValue(t.Context(), identifiers.BoardIdentifier, boardId)
	return context.WithValue(ctx, identifiers.UserIdentifier, userId)
}

// Regression: closing one of two tabs of the same user must not mark the user as offline.
func TestOpenBoardSocket_ClosingOneOfTwoTabs_DoesNotDisconnectUser(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()
	firstTab := newBlockingConnection()
	secondTab := newBlockingConnection()

	ws := websocket.NewMockUpgrader(t)
	ws.EXPECT().Accept(mock.Anything, mock.Anything, false).Return(firstTab, nil).Once()
	ws.EXPECT().Accept(mock.Anything, mock.Anything, false).Return(secondTab, nil).Once()
	ws.EXPECT().IsNormalClose(mock.Anything).Return(true).Maybe()

	manager, _ := newRealManager(t)
	store := newPresenceStore()
	listener := NewEventListener(ws, false, manager, NewMockSessionRequestConnectionManager(t), store.service(t), notes.NewMockNotesService(t))
	ctx := boardContext(t, boardId, userId)

	firstDone := openBoardSocketAsync(listener, ctx)
	assert.Eventually(t, func() bool { return len(firstTab.events()) == 1 }, time.Second, time.Millisecond, "INIT not sent to first tab")
	secondDone := openBoardSocketAsync(listener, ctx)
	assert.Eventually(t, func() bool { return len(secondTab.events()) == 1 }, time.Second, time.Millisecond, "INIT not sent to second tab")

	firstTab.closeFromClient()
	<-firstDone
	assert.True(t, store.isConnected(userId), "user still has an open tab and must stay connected")
	assert.Equal(t, 0, store.disconnectCount())

	secondTab.closeFromClient()
	<-secondDone
	assert.False(t, store.isConnected(userId))
	assert.Equal(t, 1, store.disconnectCount(), "closing the last tab disconnects the user once")
}

// Regression: when the INIT event cannot be sent to a new tab, the user's other open tab
// must keep the user connected, and the failed socket is closed exactly once.
func TestOpenBoardSocket_InitFailsOnSecondTab_KeepsUserConnected(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()
	firstTab := newBlockingConnection()
	failingTab := newBlockingConnection()
	failingTab.initErr = errors.New("client went away")

	ws := websocket.NewMockUpgrader(t)
	ws.EXPECT().Accept(mock.Anything, mock.Anything, false).Return(firstTab, nil).Once()
	ws.EXPECT().Accept(mock.Anything, mock.Anything, false).Return(failingTab, nil).Once()
	ws.EXPECT().IsNormalClose(mock.Anything).Return(true).Maybe()

	manager, _ := newRealManager(t)
	store := newPresenceStore()
	listener := NewEventListener(ws, false, manager, NewMockSessionRequestConnectionManager(t), store.service(t), notes.NewMockNotesService(t))
	ctx := boardContext(t, boardId, userId)

	firstDone := openBoardSocketAsync(listener, ctx)
	assert.Eventually(t, func() bool { return len(firstTab.events()) == 1 }, time.Second, time.Millisecond, "INIT not sent to first tab")

	<-openBoardSocketAsync(listener, ctx)

	assert.True(t, store.isConnected(userId), "the first tab is still open")
	assert.Equal(t, 0, store.disconnectCount())
	assert.Equal(t, 1, failingTab.closeCount(), "the failed socket is closed exactly once")

	firstTab.closeFromClient()
	<-firstDone
	assert.False(t, store.isConnected(userId))
}

// Regression (review of #7072): a write error that wraps context.Canceled is still a write
// error. The connection must be aborted so the client reconnects, instead of silently
// stopping to receive events.
func TestBoardConnectionManager_WriteErrorWrappingCanceled_AbortsClient(t *testing.T) {
	manager, channel := newRealManager(t)
	boardId := uuid.New()
	userId := uuid.New()
	connection := &fakeConnection{writeErr: fmt.Errorf("failed to write frame: %w", context.Canceled)}

	assert.NoError(t, manager.Register(t.Context(), connection, boardId, userId))
	channel() <- &realtime.BoardEvent{Type: realtime.BoardEventBoardTimerUpdated}

	assert.Eventually(t, func() bool { return len(connection.abortReasons()) == 1 }, time.Second, time.Millisecond,
		"connection with a failed write must be aborted")
	assert.Equal(t, []string{"write failed"}, connection.abortReasons())
	manager.Unregister(t.Context(), connection, boardId, userId)
}

// Property: for any interleaving of connecting, disconnecting and board events, every open
// connection receives exactly the events published while it was registered, in order, and
// closed connections receive nothing anymore.
func TestBoardConnectionManager_EventsReachOpenConnectionsInOrder(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		manager, channel := newRealManager(rt)
		boardId := uuid.New()
		users := []uuid.UUID{uuid.New(), uuid.New()}

		type client struct {
			connection *fakeConnection
			user       uuid.UUID
			expected   []*realtime.BoardEvent
		}
		var open []*client
		var closed []*client
		sequence := 0

		awaitDelivery := func(rt *rapid.T) {
			deadline := time.Now().Add(2 * time.Second)
			for _, c := range open {
				for len(c.connection.events()) < len(c.expected) {
					if time.Now().After(deadline) {
						rt.Fatalf("connection received %d of %d events", len(c.connection.events()), len(c.expected))
					}
					time.Sleep(100 * time.Microsecond)
				}
			}
		}

		rt.Repeat(map[string]func(*rapid.T){
			"open": func(rt *rapid.T) {
				c := &client{connection: &fakeConnection{}, user: users[rapid.IntRange(0, 1).Draw(rt, "user")]}
				if err := manager.Register(context.Background(), c.connection, boardId, c.user); err != nil {
					rt.Fatalf("register failed: %v", err)
				}
				open = append(open, c)
			},
			"close": func(rt *rapid.T) {
				if len(open) == 0 {
					rt.Skip("no open connection")
				}
				awaitDelivery(rt)
				i := rapid.IntRange(0, len(open)-1).Draw(rt, "connection")
				manager.Unregister(context.Background(), open[i].connection, boardId, open[i].user)
				closed = append(closed, open[i])
				open = append(open[:i], open[i+1:]...)
			},
			"publish": func(rt *rapid.T) {
				if len(open) == 0 {
					rt.Skip("no subscription without open connections")
				}
				sequence++
				event := &realtime.BoardEvent{Type: realtime.BoardEventNotesUpdated, Data: sequence}
				channel() <- event
				for _, c := range open {
					c.expected = append(c.expected, event)
				}
			},
			"": func(rt *rapid.T) {
				awaitDelivery(rt)
				for _, c := range append(append([]*client{}, open...), closed...) {
					got := c.connection.events()
					if len(got) != len(c.expected) {
						rt.Fatalf("connection received %d events, expected %d", len(got), len(c.expected))
					}
					for i := range got {
						if got[i] != c.expected[i] {
							rt.Fatalf("event %d out of order: got %v, expected %v", i, got[i].Data, c.expected[i].Data)
						}
					}
					if reasons := c.connection.abortReasons(); len(reasons) != 0 {
						rt.Fatalf("healthy connection was aborted: %v", reasons)
					}
				}
			},
		})

		for _, c := range open {
			manager.Unregister(context.Background(), c.connection, boardId, c.user)
		}
	})
}
