package events

import (
	"context"
	"errors"
	"testing"
	"time"

	"uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/eventfilter"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/websocket"
)

func TestBoardConnectionManagerRegister(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	userId := uuid.New()

	event := realtime.BoardEvent{
		Type: realtime.BoardEventBoardTimerUpdated,
		Data: boardId,
	}

	delivered := make(chan struct{}, 1)

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { delivered <- struct{}{} }).
		Return(nil)

	boardChannel := make(chan *realtime.BoardEvent)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(boardChannel, nil)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Prepare(mock.Anything, &event, boardId).
		Return(func(uuid.UUID) *realtime.BoardEvent { return &event })

	manager := NewBoardConnectionManager(broker, clock, filter)

	err := manager.Register(ctx, connection, boardId, userId)

	assert.NoError(t, err)

	boardChannel <- &event
	<-delivered
	close(boardChannel)
}

func TestBoardConnectionManagerRegisterMultipleClients(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	firstUserId := uuid.New()
	secondUserId := uuid.New()

	event := realtime.BoardEvent{
		Type: realtime.BoardEventBoardTimerUpdated,
		Data: boardId,
	}

	delivered := make(chan struct{}, 2)

	firstUserConnection := websocket.NewMockConnection(t)
	firstUserConnection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { delivered <- struct{}{} }).
		Return(nil)
	secondUserConnection := websocket.NewMockConnection(t)
	secondUserConnection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { delivered <- struct{}{} }).
		Return(nil)

	boardChannel := make(chan *realtime.BoardEvent)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(boardChannel, nil)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Prepare(mock.Anything, &event, boardId).
		Return(func(uuid.UUID) *realtime.BoardEvent { return &event }).
		Once()

	manager := NewBoardConnectionManager(broker, clock, filter)

	err := manager.Register(ctx, firstUserConnection, boardId, firstUserId)
	assert.NoError(t, err)

	err = manager.Register(ctx, secondUserConnection, boardId, secondUserId)
	assert.NoError(t, err)

	boardChannel <- &event
	<-delivered
	<-delivered
	close(boardChannel)
}

func TestBoardConnectionManagerRegisterFailedToGetBoardChannel(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	userId := uuid.New()

	connection := websocket.NewMockConnection(t)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(nil, errors.New("failed to subscribe to board channel")).
		Times(10)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)
	clock.EXPECT().NewTimer(SleepBetweenRetries).
		RunAndReturn(func(duration time.Duration) *time.Timer {
			return time.NewTimer(time.Millisecond)
		}).Times(10)

	filter := eventfilter.NewMockEventFilter(t)

	manager := NewBoardConnectionManager(broker, clock, filter)

	err := manager.Register(ctx, connection, boardId, userId)

	assert.Error(t, err)
	assert.Equal(t, errors.New("failed to subscribe to board channel"), err)
}

func TestBoardConnectionManagerUnregister(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	userId := uuid.New()

	connection := websocket.NewMockConnection(t)

	boardChannel := make(chan *realtime.BoardEvent)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(boardChannel, nil)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)

	filter := eventfilter.NewMockEventFilter(t)

	manager := NewBoardConnectionManager(broker, clock, filter)

	err := manager.Register(ctx, connection, boardId, userId)
	assert.NoError(t, err)

	stillConnected := manager.Unregister(ctx, connection, boardId, userId)
	assert.False(t, stillConnected)

	mgr := manager.(*boardConnectionManager)
	mgr.mux.RLock()
	_, exists := mgr.subscriptions[boardId]
	mgr.mux.RUnlock()

	assert.False(t, exists)
}

func TestBoardConnectionManagerUnregisterPartialClients(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	firstUserId := uuid.New()
	secondUserId := uuid.New()

	firstUserConnection := websocket.NewMockConnection(t)
	secondUserConnection := websocket.NewMockConnection(t)

	boardChannel := make(chan *realtime.BoardEvent)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(boardChannel, nil)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)

	filter := eventfilter.NewMockEventFilter(t)

	manager := NewBoardConnectionManager(broker, clock, filter)

	err := manager.Register(ctx, firstUserConnection, boardId, firstUserId)
	assert.NoError(t, err)

	err = manager.Register(ctx, secondUserConnection, boardId, secondUserId)
	assert.NoError(t, err)

	stillConnected := manager.Unregister(ctx, firstUserConnection, boardId, firstUserId)
	assert.False(t, stillConnected)

	mgr := manager.(*boardConnectionManager)
	mgr.mux.RLock()
	subscription, exists := mgr.subscriptions[boardId]
	mgr.mux.RUnlock()

	assert.True(t, exists)

	subscription.mux.RLock()
	assert.Len(t, subscription.clients, 1)
	subscription.mux.RUnlock()
}

func TestBoardConnectionManagerUnregisterNonExistingSubscription(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	userId := uuid.New()

	mockBroker := realtime.NewMockClient(t)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)

	filter := eventfilter.NewMockEventFilter(t)

	manager := NewBoardConnectionManager(broker, clock, filter)

	assert.NotPanics(t, func() {
		assert.False(t, manager.Unregister(ctx, websocket.NewMockConnection(t), boardId, userId))
	})
}

func TestBoardConnectionManagerGetBoardChannel(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()

	boardChannel := make(chan *realtime.BoardEvent)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(boardChannel, nil)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)

	filter := eventfilter.NewMockEventFilter(t)

	manager := NewBoardConnectionManager(broker, clock, filter)
	mgr := manager.(*boardConnectionManager)

	channel, err := mgr.getBoardChannel(ctx, ctx, boardId)

	assert.NoError(t, err)
	assert.Equal(t, boardChannel, channel)
}

func TestBoardConnectionManagerGetBoardChannelWithRetry(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()

	boardChannel := make(chan *realtime.BoardEvent)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(nil, errors.New("failed to subscribe to board channel")).
		Times(3)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(boardChannel, nil).
		Once()
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)
	clock.EXPECT().NewTimer(SleepBetweenRetries).
		RunAndReturn(func(duration time.Duration) *time.Timer {
			return time.NewTimer(time.Millisecond)
		}).Times(3)

	filter := eventfilter.NewMockEventFilter(t)

	manager := NewBoardConnectionManager(broker, clock, filter)
	mgr := manager.(*boardConnectionManager)

	channel, err := mgr.getBoardChannel(ctx, ctx, boardId)

	assert.NoError(t, err)
	assert.Equal(t, boardChannel, channel)
}

func TestBoardConnectionManagerGetBoardChannelFail(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(nil, errors.New("failed to subscribe to board channel")).
		Times(10)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)
	clock.EXPECT().NewTimer(SleepBetweenRetries).
		RunAndReturn(func(duration time.Duration) *time.Timer {
			return time.NewTimer(time.Millisecond)
		}).Times(10)

	filter := eventfilter.NewMockEventFilter(t)

	manager := NewBoardConnectionManager(broker, clock, filter)
	mgr := manager.(*boardConnectionManager)

	channel, err := mgr.getBoardChannel(ctx, ctx, boardId)

	assert.Error(t, err)
	assert.Equal(t, errors.New("failed to subscribe to board channel"), err)
	assert.Nil(t, channel)
}

func TestBoardConnectionManagerGetBoardChannelCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	boardId := uuid.New()

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(nil, errors.New("failed to subscribe to board channel")).
		Once()
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)
	clock.EXPECT().NewTimer(SleepBetweenRetries).
		RunAndReturn(func(duration time.Duration) *time.Timer {
			return time.NewTimer(time.Millisecond)
		}).Once()

	filter := eventfilter.NewMockEventFilter(t)

	manager := NewBoardConnectionManager(broker, clock, filter)
	mgr := manager.(*boardConnectionManager)

	channel, err := mgr.getBoardChannel(ctx, ctx, boardId)

	assert.Error(t, err)
	assert.Equal(t, context.Canceled, err)
	assert.Nil(t, channel)
}

func TestBoardConnectionManagerMultipleConnectionsOfSameUser(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	userId := uuid.New()

	event := realtime.BoardEvent{
		Type: realtime.BoardEventBoardTimerUpdated,
		Data: boardId,
	}

	delivered := make(chan struct{}, 2)

	firstConnection := websocket.NewMockConnection(t)
	firstConnection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { delivered <- struct{}{} }).
		Return(nil).
		Once()
	secondConnection := websocket.NewMockConnection(t)
	secondConnection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { delivered <- struct{}{} }).
		Return(nil).
		Twice()

	boardChannel := make(chan *realtime.BoardEvent)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(boardChannel, nil)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	clock := timeprovider.NewMockTimeProvider(t)

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Prepare(mock.Anything, &event, boardId).
		Return(func(uuid.UUID) *realtime.BoardEvent { return &event })

	manager := NewBoardConnectionManager(broker, clock, filter)

	assert.NoError(t, manager.Register(ctx, firstConnection, boardId, userId))
	assert.NoError(t, manager.Register(ctx, secondConnection, boardId, userId))

	// both connections of the user receive the event
	boardChannel <- &event
	<-delivered
	<-delivered

	// closing the first connection must not affect the second one
	assert.True(t, manager.Unregister(ctx, firstConnection, boardId, userId))

	boardChannel <- &event
	<-delivered

	assert.False(t, manager.Unregister(ctx, secondConnection, boardId, userId))
}

func newTestBoardSubscription(t *testing.T, filter eventfilter.EventFilter) (BoardConnectionManager, chan *realtime.BoardEvent) {
	boardChannel := make(chan *realtime.BoardEvent)

	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().SubscribeToBoardEvents(mock.Anything, mock.Anything).
		Return(boardChannel, nil)
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	return NewBoardConnectionManager(broker, timeprovider.NewMockTimeProvider(t), filter), boardChannel
}

func TestBoardConnectionManagerStalledClientDoesNotBlockOtherClients(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	stalledUserId := uuid.New()
	healthyUserId := uuid.New()

	event := realtime.BoardEvent{
		Type: realtime.BoardEventBoardTimerUpdated,
		Data: boardId,
	}

	const events = 5
	release := make(chan struct{})
	delivered := make(chan struct{}, events)

	stalledConnection := websocket.NewMockConnection(t)
	stalledConnection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { <-release }).
		Return(nil).
		Maybe()
	healthyConnection := websocket.NewMockConnection(t)
	healthyConnection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { delivered <- struct{}{} }).
		Return(nil).
		Times(events)

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Prepare(mock.Anything, &event, boardId).
		Return(func(uuid.UUID) *realtime.BoardEvent { return &event })

	manager, boardChannel := newTestBoardSubscription(t, filter)

	assert.NoError(t, manager.Register(ctx, stalledConnection, boardId, stalledUserId))
	assert.NoError(t, manager.Register(ctx, healthyConnection, boardId, healthyUserId))

	// the stalled connection never finishes its first write,
	// the healthy connection still receives every event
	for range events {
		boardChannel <- &event
	}
	for range events {
		<-delivered
	}

	close(release)
	manager.Unregister(ctx, stalledConnection, boardId, stalledUserId)
	manager.Unregister(ctx, healthyConnection, boardId, healthyUserId)
}

func TestBoardConnectionManagerAbortsClientWithFullQueue(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	userId := uuid.New()

	event := realtime.BoardEvent{
		Type: realtime.BoardEventBoardTimerUpdated,
		Data: boardId,
	}

	release := make(chan struct{})
	aborted := make(chan struct{})

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { <-release }).
		Return(nil).
		Maybe()
	connection.EXPECT().Abort("queue full").
		Run(func(reason string) { close(aborted) }).
		Return(nil).
		Once()

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Prepare(mock.Anything, &event, boardId).
		Return(func(uuid.UUID) *realtime.BoardEvent { return &event })

	manager, boardChannel := newTestBoardSubscription(t, filter)

	assert.NoError(t, manager.Register(ctx, connection, boardId, userId))

	// one event is stuck in the write, the queue holds ClientQueueSize events
	// and the next one does not fit anymore
	for range ClientQueueSize + 2 {
		boardChannel <- &event
	}
	// the manager keeps consuming events of the board
	boardChannel <- &event

	close(release)
	<-aborted

	manager.Unregister(ctx, connection, boardId, userId)
}

func TestBoardConnectionManagerAbortsClientOnWriteError(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	userId := uuid.New()

	event := realtime.BoardEvent{
		Type: realtime.BoardEventBoardTimerUpdated,
		Data: boardId,
	}

	aborted := make(chan struct{})

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().WriteJSON(mock.Anything, &event).
		Return(context.DeadlineExceeded).
		Once()
	connection.EXPECT().Abort("write failed").
		Run(func(reason string) { close(aborted) }).
		Return(nil).
		Once()

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Prepare(mock.Anything, &event, boardId).
		Return(func(uuid.UUID) *realtime.BoardEvent { return &event })

	manager, boardChannel := newTestBoardSubscription(t, filter)

	assert.NoError(t, manager.Register(ctx, connection, boardId, userId))

	boardChannel <- &event
	<-aborted

	manager.Unregister(ctx, connection, boardId, userId)
}

func TestBoardConnectionManagerWritesWithTimeout(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	userId := uuid.New()

	event := realtime.BoardEvent{
		Type: realtime.BoardEventBoardTimerUpdated,
		Data: boardId,
	}

	deadlines := make(chan bool, 1)

	connection := websocket.NewMockConnection(t)
	connection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) {
			_, hasDeadline := ctx.Deadline()
			deadlines <- hasDeadline
		}).
		Return(nil).
		Once()

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Prepare(mock.Anything, &event, boardId).
		Return(func(uuid.UUID) *realtime.BoardEvent { return &event })

	manager, boardChannel := newTestBoardSubscription(t, filter)

	assert.NoError(t, manager.Register(ctx, connection, boardId, userId))

	boardChannel <- &event
	assert.True(t, <-deadlines)

	manager.Unregister(ctx, connection, boardId, userId)
}

func TestBoardConnectionManagerAbortsClientOnFilterError(t *testing.T) {
	ctx := t.Context()

	boardId := uuid.New()
	failingUserId := uuid.New()
	healthyUserId := uuid.New()

	event := realtime.BoardEvent{
		Type: realtime.BoardEventNotesUpdated,
		Data: boardId,
	}

	aborted := make(chan struct{})
	delivered := make(chan struct{}, 1)

	// the client never receives a null message
	failingConnection := websocket.NewMockConnection(t)
	failingConnection.EXPECT().Abort("filter failed").
		Run(func(reason string) { close(aborted) }).
		Return(nil).
		Once()
	healthyConnection := websocket.NewMockConnection(t)
	healthyConnection.EXPECT().WriteJSON(mock.Anything, &event).
		Run(func(ctx context.Context, data any) { delivered <- struct{}{} }).
		Return(nil).
		Once()

	filter := eventfilter.NewMockEventFilter(t)
	filter.EXPECT().Prepare(mock.Anything, &event, boardId).
		Return(func(userId uuid.UUID) *realtime.BoardEvent {
			if userId == failingUserId {
				return nil
			}
			return &event
		})

	manager, boardChannel := newTestBoardSubscription(t, filter)

	assert.NoError(t, manager.Register(ctx, failingConnection, boardId, failingUserId))
	assert.NoError(t, manager.Register(ctx, healthyConnection, boardId, healthyUserId))

	boardChannel <- &event
	<-aborted
	<-delivered

	manager.Unregister(ctx, failingConnection, boardId, failingUserId)
	manager.Unregister(ctx, healthyConnection, boardId, healthyUserId)
}
