package events

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/eventfilter"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/websocket"
)

const accountDeletedStatus = websocket.StatusCode(4401)
const accountDeletedReason = "account deleted"

// boardSubscriptionRecorder hands out one event channel per subscribed board and remembers the subscription contexts.
type boardSubscriptionRecorder struct {
	mux      sync.Mutex
	channels map[string]chan *realtime.BoardEvent
	contexts map[string]context.Context
}

func (r *boardSubscriptionRecorder) channel(boardId uuid.UUID) chan *realtime.BoardEvent {
	r.mux.Lock()
	defer r.mux.Unlock()
	return r.channels[fmt.Sprintf("board.%s", boardId)]
}

func (r *boardSubscriptionRecorder) context(boardId uuid.UUID) context.Context {
	r.mux.Lock()
	defer r.mux.Unlock()
	return r.contexts[fmt.Sprintf("board.%s", boardId)]
}

func newBoardManagerForRevocation(t *testing.T) (*boardConnectionManager, *boardSubscriptionRecorder) {
	t.Helper()
	manager, recorder, _ := newBoardManagerForRevocationWithClock(t)
	return manager, recorder
}

func newBoardManagerForRevocationWithClock(t *testing.T) (*boardConnectionManager, *boardSubscriptionRecorder, *manualClock) {
	t.Helper()
	recorder := &boardSubscriptionRecorder{
		channels: map[string]chan *realtime.BoardEvent{},
		contexts: map[string]context.Context{},
	}

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, subject string) (chan *realtime.BoardEvent, error) {
			recorder.mux.Lock()
			defer recorder.mux.Unlock()
			channel := make(chan *realtime.BoardEvent)
			recorder.channels[subject] = channel
			recorder.contexts[subject] = ctx
			return channel, nil
		}).Maybe()
	broker := &realtime.Broker{Con: mockBroker}

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Filter(mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, event *realtime.BoardEvent, _ uuid.UUID, _ uuid.UUID) *realtime.BoardEvent {
			return event
		}).Maybe()

	clock := newManualClock(t)
	manager := NewBoardConnectionManager(broker, clock, filter)
	return manager.(*boardConnectionManager), recorder, clock
}

func boardClients(manager *boardConnectionManager, boardId uuid.UUID) (map[uuid.UUID]websocket.Connection, bool) {
	manager.mux.RLock()
	subscription, exists := manager.subscriptions[boardId]
	manager.mux.RUnlock()
	if !exists {
		return nil, false
	}

	subscription.mux.RLock()
	defer subscription.mux.RUnlock()
	clients := make(map[uuid.UUID]websocket.Connection, len(subscription.clients))
	for userId, connection := range subscription.clients {
		clients[userId] = connection
	}
	return clients, true
}

func TestBoardConnectionManager_CloseUserClosesTheUsersConnectionWithStatusAccountDeleted(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	boardId := uuid.New()
	deletedUser := uuid.New()
	otherUser := uuid.New()

	deletedUserConnection := websocket.NewMockConnection(t)
	deletedUserConnection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()
	otherUserConnection := websocket.NewMockConnection(t) // no expectations: must neither be closed nor written to

	require.NoError(t, manager.Register(ctx, deletedUserConnection, boardId, deletedUser))
	require.NoError(t, manager.Register(ctx, otherUserConnection, boardId, otherUser))

	manager.CloseUser(ctx, deletedUser)

	clients, exists := boardClients(manager, boardId)
	require.True(t, exists, "the board subscription is still needed by the other user")
	assert.NotContains(t, clients, deletedUser)
	assert.Equal(t, otherUserConnection, clients[otherUser], "other users stay connected")
}

func TestBoardConnectionManager_CloseUserEndsTheBoardSubscriptionWhenTheLastClientIsClosed(t *testing.T) {
	ctx := t.Context()
	manager, subscriptions := newBoardManagerForRevocation(t)

	boardId := uuid.New()
	deletedUser := uuid.New()

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()

	require.NoError(t, manager.Register(ctx, connection, boardId, deletedUser))

	manager.CloseUser(ctx, deletedUser)

	_, exists := boardClients(manager, boardId)
	assert.False(t, exists, "the subscription of a board without clients must be removed")

	select {
	case <-subscriptions.context(boardId).Done():
	case <-time.After(time.Second):
		t.Fatal("the broker subscription of the board must be ended")
	}
}

func TestBoardConnectionManager_CloseUserClosesTheUsersConnectionsOnAllBoards(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	firstBoard := uuid.New()
	secondBoard := uuid.New()
	deletedUser := uuid.New()
	otherUser := uuid.New()

	firstConnection := websocket.NewMockConnection(t)
	firstConnection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()
	secondConnection := websocket.NewMockConnection(t)
	secondConnection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()
	otherUserConnection := websocket.NewMockConnection(t)

	require.NoError(t, manager.Register(ctx, firstConnection, firstBoard, deletedUser))
	require.NoError(t, manager.Register(ctx, secondConnection, secondBoard, deletedUser))
	require.NoError(t, manager.Register(ctx, otherUserConnection, secondBoard, otherUser))

	manager.CloseUser(ctx, deletedUser)

	_, firstBoardSubscribed := boardClients(manager, firstBoard)
	assert.False(t, firstBoardSubscribed)

	clients, secondBoardSubscribed := boardClients(manager, secondBoard)
	require.True(t, secondBoardSubscribed)
	assert.NotContains(t, clients, deletedUser)
	assert.Contains(t, clients, otherUser)
}

func TestBoardConnectionManager_CloseUserWithoutConnectionsChangesNothing(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	boardId := uuid.New()
	otherUser := uuid.New()
	otherUserConnection := websocket.NewMockConnection(t)
	require.NoError(t, manager.Register(ctx, otherUserConnection, boardId, otherUser))

	assert.NotPanics(t, func() {
		manager.CloseUser(ctx, uuid.New())
	})

	clients, exists := boardClients(manager, boardId)
	require.True(t, exists)
	assert.Equal(t, otherUserConnection, clients[otherUser])
}

func TestBoardConnectionManager_CloseUserTwiceClosesTheConnectionOnlyOnce(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	boardId := uuid.New()
	deletedUser := uuid.New()

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()
	require.NoError(t, manager.Register(ctx, connection, boardId, deletedUser))

	manager.CloseUser(ctx, deletedUser)
	manager.CloseUser(ctx, deletedUser)

	_, exists := boardClients(manager, boardId)
	assert.False(t, exists)
}

func TestBoardConnectionManager_CloseUserRemovesConnectionsEvenWhenClosingFails(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	firstBoard := uuid.New()
	secondBoard := uuid.New()
	deletedUser := uuid.New()

	failingConnection := websocket.NewMockConnection(t)
	failingConnection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).
		Return(errors.New("connection already gone")).Once()
	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()

	require.NoError(t, manager.Register(ctx, failingConnection, firstBoard, deletedUser))
	require.NoError(t, manager.Register(ctx, connection, secondBoard, deletedUser))

	manager.CloseUser(ctx, deletedUser)

	_, firstBoardSubscribed := boardClients(manager, firstBoard)
	_, secondBoardSubscribed := boardClients(manager, secondBoard)
	assert.False(t, firstBoardSubscribed)
	assert.False(t, secondBoardSubscribed)
}

func TestBoardConnectionManager_ClosedUserReceivesNoFurtherBoardEvents(t *testing.T) {
	ctx := t.Context()
	manager, subscriptions := newBoardManagerForRevocation(t)

	boardId := uuid.New()
	deletedUser := uuid.New()
	otherUser := uuid.New()

	event := &realtime.BoardEvent{Type: realtime.BoardEventNotesUpdated}

	deletedUserConnection := websocket.NewMockConnection(t) // a WriteJSON would fail the test
	deletedUserConnection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()

	delivered := make(chan struct{})
	otherUserConnection := websocket.NewMockConnection(t)
	otherUserConnection.EXPECT().WriteJSON(mock.Anything, event).
		RunAndReturn(func(context.Context, any) error {
			close(delivered)
			return nil
		}).Once()

	require.NoError(t, manager.Register(ctx, deletedUserConnection, boardId, deletedUser))
	require.NoError(t, manager.Register(ctx, otherUserConnection, boardId, otherUser))

	manager.CloseUser(ctx, deletedUser)

	select {
	case subscriptions.channel(boardId) <- event:
	case <-time.After(time.Second):
		t.Fatal("the board subscription must still listen for the other user")
	}

	select {
	case <-delivered:
	case <-time.After(time.Second):
		t.Fatal("the other user must still receive board events")
	}
}

func TestBoardConnectionManager_CloseUserDoesNotBlockOtherRegistrationsWhileClosing(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	deletedUser := uuid.New()
	closing := make(chan struct{})
	release := make(chan struct{})

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).
		RunAndReturn(func(websocket.StatusCode, string) error {
			close(closing)
			<-release // closing a websocket waits for the close handshake of the client
			return nil
		}).Once()
	require.NoError(t, manager.Register(ctx, connection, uuid.New(), deletedUser))

	closed := make(chan struct{})
	go func() {
		manager.CloseUser(ctx, deletedUser)
		close(closed)
	}()
	defer func() {
		close(release)
		<-closed
	}()

	select {
	case <-closing:
	case <-time.After(time.Second):
		t.Fatal("the connection of the deleted user must be closed")
	}

	registered := make(chan error, 1)
	go func() {
		registered <- manager.Register(ctx, websocket.NewMockConnection(t), uuid.New(), uuid.New())
	}()

	select {
	case err := <-registered:
		assert.NoError(t, err)
	case <-time.After(time.Second):
		t.Fatal("other users must be able to connect while a slow connection of a deleted user is being closed")
	}
}

// Run with -race: a revocation racing with registrations must close every connection registered before it and
// must never leave a closed connection registered.
func TestBoardConnectionManager_CloseUserConcurrentWithRegister(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	deletedUser := uuid.New()

	type registration struct {
		boardId uuid.UUID
		closed  chan struct{}
	}
	newRegistration := func() (registration, *websocket.MockConnection) {
		reg := registration{boardId: uuid.New(), closed: make(chan struct{})}
		connection := websocket.NewMockConnection(t)
		connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).
			RunAndReturn(func(websocket.StatusCode, string) error {
				close(reg.closed)
				return nil
			}).Maybe()
		return reg, connection
	}
	isClosed := func(reg registration) bool {
		select {
		case <-reg.closed:
			return true
		default:
			return false
		}
	}

	var before []registration
	for range 10 {
		reg, connection := newRegistration()
		require.NoError(t, manager.Register(ctx, connection, reg.boardId, deletedUser))
		before = append(before, reg)
	}

	var wg sync.WaitGroup
	concurrent := make([]registration, 20)
	for i := range concurrent {
		reg, connection := newRegistration()
		concurrent[i] = reg
		wg.Go(func() {
			assert.NoError(t, manager.Register(ctx, connection, reg.boardId, deletedUser))
		})
	}
	for range 3 {
		wg.Go(func() {
			manager.CloseUser(ctx, deletedUser)
		})
	}
	wg.Wait()

	for _, reg := range before {
		assert.True(t, isClosed(reg), "connections registered before the revocation must be closed")
		_, subscribed := boardClients(manager, reg.boardId)
		assert.False(t, subscribed, "closed connections must be removed")
	}
	for _, reg := range concurrent {
		clients, _ := boardClients(manager, reg.boardId)
		_, registered := clients[deletedUser]
		assert.False(t, registered && isClosed(reg), "a closed connection must not stay registered")
	}
}

func TestBoardConnectionManager_RegisterShortlyAfterCloseUserClosesTheConnectionImmediately(t *testing.T) {
	ctx := t.Context()
	manager, _, clock := newBoardManagerForRevocationWithClock(t)

	boardId := uuid.New()
	deletedUser := uuid.New()

	manager.CloseUser(ctx, deletedUser)
	clock.advance(RevokedUserTTL - time.Second)

	// a websocket upgrade that passed the existence check right before the revocation
	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()

	assert.NoError(t, manager.Register(ctx, connection, boardId, deletedUser))

	clients, _ := boardClients(manager, boardId)
	assert.NotContains(t, clients, deletedUser, "a connection of a revoked user must not be registered")
}

func TestBoardConnectionManager_RegisterAfterTheRevocationExpiredIsAccepted(t *testing.T) {
	ctx := t.Context()
	manager, _, clock := newBoardManagerForRevocationWithClock(t)

	boardId := uuid.New()
	userId := uuid.New()

	manager.CloseUser(ctx, userId)
	clock.advance(RevokedUserTTL)

	connection := websocket.NewMockConnection(t) // must not be closed
	require.NoError(t, manager.Register(ctx, connection, boardId, userId))

	clients, exists := boardClients(manager, boardId)
	require.True(t, exists)
	assert.Equal(t, connection, clients[userId])
}

func TestBoardConnectionManager_RevocationTTLIsOneMinute(t *testing.T) {
	assert.Equal(t, time.Minute, RevokedUserTTL)
}

// hangingConnection returns a connection whose close waits until the test ends, like a client that never answers
// the close handshake, and a channel that is closed when the close started.
func hangingConnection(t *testing.T) (*websocket.MockConnection, chan struct{}) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })

	started := make(chan struct{})
	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).
		RunAndReturn(func(websocket.StatusCode, string) error {
			close(started)
			<-release
			return nil
		}).Once()
	return connection, started
}

// signallingConnection returns a connection that reports when it is closed.
func signallingConnection(t *testing.T) (*websocket.MockConnection, chan struct{}) {
	closed := make(chan struct{})
	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).
		RunAndReturn(func(websocket.StatusCode, string) error {
			close(closed)
			return nil
		}).Once()
	return connection, closed
}

func waitClosed(t *testing.T, closed chan struct{}, message string) {
	t.Helper()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal(message)
	}
}

func TestBoardConnectionManager_HangingCloseDoesNotDelayOtherConnectionsOfTheUser(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	deletedUser := uuid.New()
	hanging, closeStarted := hangingConnection(t)
	require.NoError(t, manager.Register(ctx, hanging, uuid.New(), deletedUser))
	connection, closed := signallingConnection(t)
	require.NoError(t, manager.Register(ctx, connection, uuid.New(), deletedUser))

	go manager.CloseUser(ctx, deletedUser)

	waitClosed(t, closed, "every connection of the user must be closed, also when another one hangs")
	waitClosed(t, closeStarted, "the hanging connection must be closed too")
}

func TestBoardConnectionManager_HangingCloseDoesNotDelayClosingOtherUsers(t *testing.T) {
	ctx := t.Context()
	manager, _ := newBoardManagerForRevocation(t)

	firstUser := uuid.New()
	secondUser := uuid.New()
	hanging, closeStarted := hangingConnection(t)
	require.NoError(t, manager.Register(ctx, hanging, uuid.New(), firstUser))
	connection, closed := signallingConnection(t)
	require.NoError(t, manager.Register(ctx, connection, uuid.New(), secondUser))

	returned := make(chan struct{})
	go func() {
		manager.CloseUser(ctx, firstUser)
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(3 * time.Second):
		t.Fatal("a hanging close must not block the revocations of other users")
	}
	waitClosed(t, closeStarted, "the connection of the first user must be closed")

	go manager.CloseUser(ctx, secondUser)
	waitClosed(t, closed, "the connection of the other user must be closed")
}
