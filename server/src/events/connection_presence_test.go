package events

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"net/http/httptest"
	"pgregory.net/rapid"

	"scrumlr.io/server/eventfilter"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/websocket"
)

// fakeConnection counts the events written to it. It is a pointer type, so every
// instance is a distinct connection, like a browser tab.
type fakeConnection struct {
	mu     sync.Mutex
	writes int
}

func (c *fakeConnection) WriteJSON(_ context.Context, _ any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.writes++
	return nil
}

func (c *fakeConnection) Read(_ context.Context) (websocket.MessageType, []byte, error) {
	return 0, nil, errors.New("not readable")
}

func (c *fakeConnection) Close(_ string) error { return nil }

func (c *fakeConnection) writeCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.writes
}

func newManagerForPresenceTest(t interface {
	mock.TestingT
	Cleanup(func())
}) *boardConnectionManager {
	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, string) (chan *realtime.BoardEvent, error) {
			return make(chan *realtime.BoardEvent), nil
		}).Maybe()
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Filter(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, event *realtime.BoardEvent, _, _ uuid.UUID) *realtime.BoardEvent {
			return event
		}).Maybe()

	return NewBoardConnectionManager(broker, timeprovider.NewMockTimeProvider(t), filter).(*boardConnectionManager)
}

// broadcastNow delivers an event synchronously to all connections registered on the board.
func broadcastNow(manager *boardConnectionManager, boardId uuid.UUID) {
	manager.mux.RLock()
	subscription, exists := manager.subscriptions[boardId]
	manager.mux.RUnlock()
	if !exists {
		return
	}
	manager.broadcast(context.Background(), subscription, &realtime.BoardEvent{Type: realtime.BoardEventBoardTimerUpdated})
}

// Regression: a second tab of the same user must not silence the first tab.
func TestBoardConnectionManager_SameUserTwoConnections_BothReceiveEvents(t *testing.T) {
	ctx := t.Context()
	manager := newManagerForPresenceTest(t)
	boardId := uuid.New()
	userId := uuid.New()
	firstTab := &fakeConnection{}
	secondTab := &fakeConnection{}

	assert.NoError(t, manager.Register(ctx, firstTab, boardId, userId))
	assert.NoError(t, manager.Register(ctx, secondTab, boardId, userId))
	broadcastNow(manager, boardId)

	assert.Equal(t, 1, firstTab.writeCount())
	assert.Equal(t, 1, secondTab.writeCount())
}

// Regression: when the old connection of a reconnecting client closes after the new one
// was registered, the new connection must keep receiving events.
func TestBoardConnectionManager_UnregisterOldConnection_KeepsNewConnectionOfSameUser(t *testing.T) {
	ctx := t.Context()
	manager := newManagerForPresenceTest(t)
	boardId := uuid.New()
	userId := uuid.New()
	oldConnection := &fakeConnection{}
	newConnection := &fakeConnection{}

	assert.NoError(t, manager.Register(ctx, oldConnection, boardId, userId))
	assert.NoError(t, manager.Register(ctx, newConnection, boardId, userId))
	manager.Unregister(ctx, oldConnection, boardId)
	broadcastNow(manager, boardId)

	assert.Equal(t, 0, oldConnection.writeCount())
	assert.Equal(t, 1, newConnection.writeCount())
}

// Property: for any sequence of opening and closing connections (several users, several
// tabs each), an event reaches exactly the connections that are still open, and the board
// subscription exists exactly while at least one connection is open.
func TestBoardConnectionManager_EventsReachExactlyTheOpenConnections(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		manager := newManagerForPresenceTest(rt)
		boardId := uuid.New()
		users := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}

		var open []*fakeConnection
		var closed []*fakeConnection
		expected := map[*fakeConnection]int{}

		rt.Repeat(map[string]func(*rapid.T){
			"open": func(rt *rapid.T) {
				user := users[rapid.IntRange(0, len(users)-1).Draw(rt, "user")]
				connection := &fakeConnection{}
				if err := manager.Register(context.Background(), connection, boardId, user); err != nil {
					rt.Fatalf("register failed: %v", err)
				}
				open = append(open, connection)
			},
			"close": func(rt *rapid.T) {
				if len(open) == 0 {
					rt.Skip("no open connection")
				}
				i := rapid.IntRange(0, len(open)-1).Draw(rt, "connection")
				manager.Unregister(context.Background(), open[i], boardId)
				closed = append(closed, open[i])
				open = append(open[:i], open[i+1:]...)
			},
			"": func(rt *rapid.T) {
				broadcastNow(manager, boardId)
				for _, c := range open {
					expected[c]++
				}
				for _, c := range append(append([]*fakeConnection{}, open...), closed...) {
					if c.writeCount() != expected[c] {
						rt.Fatalf("connection received %d events, expected %d", c.writeCount(), expected[c])
					}
				}
				manager.mux.RLock()
				_, exists := manager.subscriptions[boardId]
				manager.mux.RUnlock()
				if exists != (len(open) > 0) {
					rt.Fatalf("subscription exists=%v with %d open connections", exists, len(open))
				}
			},
		})
	})
}

// presenceStore records the connection state the session service would persist.
type presenceStore struct {
	mu          sync.Mutex
	connected   map[uuid.UUID]bool
	disconnects int
	slow        bool
}

func newPresenceStore() *presenceStore {
	return &presenceStore{connected: map[uuid.UUID]bool{}}
}

func (s *presenceStore) set(user uuid.UUID, value bool) func() {
	return func() {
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
}

func (s *presenceStore) isConnected(user uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected[user]
}

// Property: for any sequence of joins and leaves, a user is persisted as connected exactly
// while at least one of their connections is open, and a disconnect is only persisted
// when the last connection closes.
func TestPresenceTracker_ConnectedIffAnyConnectionOpen(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		tracker := newPresenceTracker()
		store := newPresenceStore()
		boards := []uuid.UUID{uuid.New(), uuid.New()}
		users := []uuid.UUID{uuid.New(), uuid.New()}
		type key struct{ board, user int }
		open := map[key]int{}
		expectedDisconnects := 0

		rt.Repeat(map[string]func(*rapid.T){
			"join": func(rt *rapid.T) {
				k := key{rapid.IntRange(0, 1).Draw(rt, "board"), rapid.IntRange(0, 1).Draw(rt, "user")}
				tracker.Join(boards[k.board], users[k.user], store.set(users[k.user], true))
				open[k]++
			},
			"leave": func(rt *rapid.T) {
				k := key{rapid.IntRange(0, 1).Draw(rt, "board"), rapid.IntRange(0, 1).Draw(rt, "user")}
				if open[k] == 0 {
					rt.Skip("no open connection for this board and user")
				}
				tracker.Leave(boards[k.board], users[k.user], store.set(users[k.user], false))
				open[k]--
				if open[k] == 0 {
					expectedDisconnects++
				}
			},
			"": func(rt *rapid.T) {
				if store.disconnects != expectedDisconnects {
					rt.Fatalf("persisted %d disconnects, expected %d", store.disconnects, expectedDisconnects)
				}
			},
		})
	})
}

// Concurrency: tabs of one user open and close in parallel (reconnects, several tabs).
// After everything settled, the persisted state must match the connections left open.
func TestPresenceTracker_ConcurrentJoinAndLeave_EndsInConsistentState(t *testing.T) {
	for iteration := range 200 {
		tracker := newPresenceTracker()
		store := newPresenceStore()
		store.slow = true
		boardId := uuid.New()
		userId := uuid.New()
		stayOpen := iteration%2 == 0

		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				tracker.Join(boardId, userId, store.set(userId, true))
				tracker.Leave(boardId, userId, store.set(userId, false))
			})
		}
		if stayOpen {
			wg.Go(func() {
				tracker.Join(boardId, userId, store.set(userId, true))
			})
		}
		wg.Wait()

		if !stayOpen && len(tracker.entries) != 0 {
			t.Fatalf("iteration %d: tracker leaked %d entries after all connections closed", iteration, len(tracker.entries))
		}
		if store.isConnected(userId) != stayOpen {
			t.Fatalf("iteration %d: persisted connected=%v but a connection stays open=%v", iteration, store.isConnected(userId), stayOpen)
		}
	}
}

// The tracker must not keep entries for users without connections (memory leak).
func TestPresenceTracker_ForgetsUsersWithoutConnections(t *testing.T) {
	tracker := newPresenceTracker()
	boardId := uuid.New()
	userId := uuid.New()

	tracker.Join(boardId, userId, func() {})
	tracker.Join(boardId, userId, func() {})
	tracker.Leave(boardId, userId, func() {})
	assert.Len(t, tracker.entries, 1)

	tracker.Leave(boardId, userId, func() {})
	assert.Empty(t, tracker.entries)
}

// blockingConnection stays open until closeFromClient is called, like a browser tab.
type blockingConnection struct {
	fakeConnection
	closed chan struct{}
	once   sync.Once
}

func newBlockingConnection() *blockingConnection {
	return &blockingConnection{closed: make(chan struct{})}
}

func (c *blockingConnection) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	select {
	case <-c.closed:
	case <-ctx.Done():
	}
	return 0, nil, errors.New("closed by client")
}

func (c *blockingConnection) closeFromClient() { c.once.Do(func() { close(c.closed) }) }

// Regression: closing one of two tabs of the same user must not mark the user as offline.
func TestOpenBoardSocket_ClosingOneOfTwoTabs_DoesNotDisconnectUser(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()
	ctx := context.WithValue(t.Context(), identifiers.BoardIdentifier, boardId)
	ctx = context.WithValue(ctx, identifiers.UserIdentifier, userId)

	firstTab := newBlockingConnection()
	secondTab := newBlockingConnection()

	ws := websocket.NewMockUpgrader(t)
	ws.EXPECT().Accept(mock.Anything, mock.Anything, false).Return(firstTab, nil).Once()
	ws.EXPECT().Accept(mock.Anything, mock.Anything, false).Return(secondTab, nil).Once()
	ws.EXPECT().IsNormalClose(mock.Anything).Return(true).Maybe()

	var mu sync.Mutex
	disconnects := 0
	sessionService := sessions.NewMockSessionService(t)
	sessionService.EXPECT().Connect(mock.Anything, boardId, userId).Return(nil)
	sessionService.EXPECT().Disconnect(mock.Anything, boardId, userId).
		RunAndReturn(func(context.Context, uuid.UUID, uuid.UUID) error {
			mu.Lock()
			defer mu.Unlock()
			disconnects++
			return nil
		}).Maybe()
	disconnectCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return disconnects
	}

	manager := newManagerForPresenceTest(t)
	listener := NewEventListener(ws, false, manager, NewMockSessionRequestConnectionManager(t), sessionService, notes.NewMockNotesService(t))

	open := func(connection *blockingConnection) chan struct{} {
		done := make(chan struct{})
		go func() {
			defer close(done)
			listener.OpenBoardSocket(httptest.NewRecorder(), httptest.NewRequestWithContext(ctx, "GET", "/boards", nil))
		}()
		assert.Eventually(t, func() bool { return connection.writeCount() == 1 }, time.Second, time.Millisecond, "INIT not sent")
		return done
	}

	firstDone := open(firstTab)
	secondDone := open(secondTab)

	firstTab.closeFromClient()
	<-firstDone
	assert.Equal(t, 0, disconnectCount(), "user still has an open tab and must stay connected")

	secondTab.closeFromClient()
	<-secondDone
	assert.Equal(t, 1, disconnectCount(), "closing the last tab disconnects the user once")
}

// Regression: a panic while persisting the state (e.g. in Connect) must not leave the
// user's lock held, otherwise the deferred Leave and every later connect of that user
// to the board would block forever.
func TestPresenceTracker_PanickingCallback_DoesNotBlockTheUser(t *testing.T) {
	tracker := newPresenceTracker()
	boardId := uuid.New()
	userId := uuid.New()

	assert.Panics(t, func() {
		tracker.Join(boardId, userId, func() { panic("connect failed") })
	})

	done := make(chan struct{})
	disconnected := false
	go func() {
		defer close(done)
		tracker.Leave(boardId, userId, func() { disconnected = true })
		tracker.Join(boardId, userId, func() {})
		tracker.Leave(boardId, userId, func() {})
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("tracker is deadlocked after a panicking callback")
	}
	assert.True(t, disconnected, "the connection counted before the panic is released by its Leave")
	assert.Empty(t, tracker.entries)
}
