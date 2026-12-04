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
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/websocket"
)

// requestSubscriptionContexts remembers the broker subscription context of every board and user.
type requestSubscriptionContexts struct {
	mux      sync.Mutex
	contexts map[string]context.Context
}

func (r *requestSubscriptionContexts) of(boardId, userId uuid.UUID) context.Context {
	r.mux.Lock()
	defer r.mux.Unlock()
	return r.contexts[fmt.Sprintf("request.%s.%s", boardId, userId)]
}

func newSessionRequestManagerForRevocation(t *testing.T) (*sessionRequestConnectionManager, *requestSubscriptionContexts) {
	t.Helper()
	manager, contexts, _ := newSessionRequestManagerForRevocationWithClock(t)
	return manager, contexts
}

func newSessionRequestManagerForRevocationWithClock(t *testing.T) (*sessionRequestConnectionManager, *requestSubscriptionContexts, *manualClock) {
	t.Helper()
	contexts := &requestSubscriptionContexts{contexts: map[string]context.Context{}}

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardSessionEvents(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, subject string) (chan *realtime.BoardSessionRequestEventType, error) {
			contexts.mux.Lock()
			defer contexts.mux.Unlock()
			contexts.contexts[subject] = ctx
			return make(chan *realtime.BoardSessionRequestEventType), nil
		}).Maybe()

	clock := newManualClock(t)
	manager := NewSessionRequestConnectionManager(&realtime.Broker{Con: mockBroker}, clock)
	return manager.(*sessionRequestConnectionManager), contexts, clock
}

func sessionRequestClients(manager *sessionRequestConnectionManager, boardId uuid.UUID) (map[uuid.UUID]websocket.Connection, bool) {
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

func assertDone(t *testing.T, ctx context.Context, message string) {
	t.Helper()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal(message)
	}
}

func TestSessionRequestConnectionManager_CloseUserClosesTheUsersConnectionsOnAllBoards(t *testing.T) {
	ctx := t.Context()
	manager, subscriptions := newSessionRequestManagerForRevocation(t)

	firstBoard := uuid.New()
	secondBoard := uuid.New()
	deletedUser := uuid.New()
	otherUser := uuid.New()

	firstConnection := websocket.NewMockConnection(t)
	firstConnection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()
	secondConnection := websocket.NewMockConnection(t)
	secondConnection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()
	otherUserConnection := websocket.NewMockConnection(t) // no expectations: must not be closed

	require.NoError(t, manager.Register(ctx, firstConnection, firstBoard, deletedUser))
	require.NoError(t, manager.Register(ctx, secondConnection, secondBoard, deletedUser))
	require.NoError(t, manager.Register(ctx, otherUserConnection, secondBoard, otherUser))

	manager.CloseUser(ctx, deletedUser)

	_, firstBoardSubscribed := sessionRequestClients(manager, firstBoard)
	assert.False(t, firstBoardSubscribed, "a board without waiting clients must be removed")

	clients, secondBoardSubscribed := sessionRequestClients(manager, secondBoard)
	require.True(t, secondBoardSubscribed)
	assert.NotContains(t, clients, deletedUser)
	assert.Equal(t, otherUserConnection, clients[otherUser], "other users stay connected")

	assertDone(t, subscriptions.of(firstBoard, deletedUser), "the request subscription of the deleted user must be ended")
	assertDone(t, subscriptions.of(secondBoard, deletedUser), "the request subscription of the deleted user must be ended")
	assert.NoError(t, subscriptions.of(secondBoard, otherUser).Err(), "the request subscription of other users must stay")
}

func TestSessionRequestConnectionManager_CloseUserWithoutConnectionsChangesNothing(t *testing.T) {
	ctx := t.Context()
	manager, _ := newSessionRequestManagerForRevocation(t)

	boardId := uuid.New()
	otherUser := uuid.New()
	otherUserConnection := websocket.NewMockConnection(t)
	require.NoError(t, manager.Register(ctx, otherUserConnection, boardId, otherUser))

	assert.NotPanics(t, func() {
		manager.CloseUser(ctx, uuid.New())
	})

	clients, exists := sessionRequestClients(manager, boardId)
	require.True(t, exists)
	assert.Equal(t, otherUserConnection, clients[otherUser])
}

func TestSessionRequestConnectionManager_CloseUserTwiceClosesTheConnectionOnlyOnce(t *testing.T) {
	ctx := t.Context()
	manager, _ := newSessionRequestManagerForRevocation(t)

	boardId := uuid.New()
	deletedUser := uuid.New()

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()
	require.NoError(t, manager.Register(ctx, connection, boardId, deletedUser))

	manager.CloseUser(ctx, deletedUser)
	manager.CloseUser(ctx, deletedUser)

	_, exists := sessionRequestClients(manager, boardId)
	assert.False(t, exists)
}

func TestSessionRequestConnectionManager_CloseUserRemovesConnectionsEvenWhenClosingFails(t *testing.T) {
	ctx := t.Context()
	manager, _ := newSessionRequestManagerForRevocation(t)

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

	_, firstBoardSubscribed := sessionRequestClients(manager, firstBoard)
	_, secondBoardSubscribed := sessionRequestClients(manager, secondBoard)
	assert.False(t, firstBoardSubscribed)
	assert.False(t, secondBoardSubscribed)
}

// Run with -race.
func TestSessionRequestConnectionManager_CloseUserConcurrentWithRegister(t *testing.T) {
	ctx := t.Context()
	manager, _ := newSessionRequestManagerForRevocation(t)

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
	}
	for _, reg := range concurrent {
		clients, _ := sessionRequestClients(manager, reg.boardId)
		_, registered := clients[deletedUser]
		assert.False(t, registered && isClosed(reg), "a closed connection must not stay registered")
	}
}

func TestSessionRequestConnectionManager_RegisterShortlyAfterCloseUserClosesTheConnectionImmediately(t *testing.T) {
	ctx := t.Context()
	manager, contexts, clock := newSessionRequestManagerForRevocationWithClock(t)

	boardId := uuid.New()
	deletedUser := uuid.New()

	manager.CloseUser(ctx, deletedUser)
	clock.advance(RevokedUserTTL - time.Second)

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().CloseWithStatus(accountDeletedStatus, accountDeletedReason).Return(nil).Once()

	assert.NoError(t, manager.Register(ctx, connection, boardId, deletedUser))

	clients, _ := sessionRequestClients(manager, boardId)
	assert.NotContains(t, clients, deletedUser, "a connection of a revoked user must not be registered")
	assert.Nil(t, contexts.of(boardId, deletedUser), "a revoked user must not subscribe to session requests")
}

func TestSessionRequestConnectionManager_RegisterAfterTheRevocationExpiredIsAccepted(t *testing.T) {
	ctx := t.Context()
	manager, _, clock := newSessionRequestManagerForRevocationWithClock(t)

	boardId := uuid.New()
	userId := uuid.New()

	manager.CloseUser(ctx, userId)
	clock.advance(RevokedUserTTL)

	connection := websocket.NewMockConnection(t) // must not be closed
	require.NoError(t, manager.Register(ctx, connection, boardId, userId))

	clients, exists := sessionRequestClients(manager, boardId)
	require.True(t, exists)
	assert.Equal(t, connection, clients[userId])
}

func TestSessionRequestConnectionManager_HangingCloseDoesNotDelayClosingOtherUsers(t *testing.T) {
	ctx := t.Context()
	manager, _ := newSessionRequestManagerForRevocation(t)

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
