package events

import (
	"context"
	"errors"
	"sync"

	"uuid"

	"scrumlr.io/server/eventfilter"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/websocket"
)

type boardConnectionManager struct {
	mux sync.RWMutex

	realtime *realtime.Broker
	clock    timeprovider.TimeProvider
	filter   eventfilter.EventFilter

	subscriptions map[uuid.UUID]*BoardSubscription
}

type BoardSubscription struct {
	mux           sync.RWMutex
	boardId       uuid.UUID
	eventsChannel chan *realtime.BoardEvent
	clients       map[websocket.Connection]uuid.UUID
	cancel        context.CancelFunc
}

func NewBoardConnectionManager(rt *realtime.Broker, clock timeprovider.TimeProvider, filter eventfilter.EventFilter) BoardConnectionManager {
	manager := new(boardConnectionManager)
	manager.realtime = rt
	manager.clock = clock
	manager.filter = filter
	manager.subscriptions = make(map[uuid.UUID]*BoardSubscription)

	return manager
}

func (manager *boardConnectionManager) Register(ctx context.Context, connection websocket.Connection, boardId, userId uuid.UUID) error {
	ctx, span := tracer.Start(ctx, "scrumlr.events.board_connection_manager.register")
	defer span.End()
	log := logger.FromContext(ctx)

	manager.mux.Lock()
	defer manager.mux.Unlock()

	subscription, exists := manager.subscriptions[boardId]
	if !exists {
		subCtx, cancel := context.WithCancel(context.Background())
		channel, err := manager.getBoardChannel(ctx, subCtx, boardId)
		if err != nil {
			log.Warnw("failed to get board channel", "boardId", boardId, "err", err)
			cancel()
			return err
		}

		subscription = &BoardSubscription{
			boardId:       boardId,
			eventsChannel: channel,
			clients:       make(map[websocket.Connection]uuid.UUID),
			cancel:        cancel,
		}

		manager.subscriptions[boardId] = subscription

		go manager.listen(subCtx, subscription)
	}

	subscription.mux.Lock()
	subscription.clients[connection] = userId
	subscription.mux.Unlock()

	return nil
}

// Unregister removes the given connection from the board. It reports whether the user still has
// other connections to the board, e.g. another browser tab or a connection that was reestablished
// before the old one was closed.
func (manager *boardConnectionManager) Unregister(ctx context.Context, connection websocket.Connection, boardId, userId uuid.UUID) bool {
	ctx, span := tracer.Start(ctx, "scrumlr.events.board_connection_manager.unregister")
	defer span.End()
	log := logger.FromContext(ctx)

	manager.mux.Lock()
	defer manager.mux.Unlock()

	subscription, exists := manager.subscriptions[boardId]
	if !exists {
		log.Debugw("subscriptions for board does not exists", "boardId", boardId)
		return false
	}

	subscription.mux.Lock()
	defer subscription.mux.Unlock()

	delete(subscription.clients, connection)
	if len(subscription.clients) == 0 {
		subscription.cancel()
		delete(manager.subscriptions, boardId)
		return false
	}

	for _, connectedUserId := range subscription.clients {
		if connectedUserId == userId {
			return true
		}
	}

	return false
}

func (manager *boardConnectionManager) listen(ctx context.Context, subscription *BoardSubscription) {
	for {
		select {
		case <-ctx.Done():
			return
		case event, ok := <-subscription.eventsChannel:
			if !ok {
				return
			}
			manager.broadcast(ctx, subscription, event)
		}
	}
}

func (manager *boardConnectionManager) broadcast(ctx context.Context, subscription *BoardSubscription, event *realtime.BoardEvent) {
	log := logger.FromContext(ctx)

	subscription.mux.RLock()
	clients := make(map[websocket.Connection]uuid.UUID, len(subscription.clients))
	for connection, userId := range subscription.clients {
		clients[connection] = userId
	}
	subscription.mux.RUnlock()

	for connection, userId := range clients {
		filteredEvent := manager.filter.Filter(ctx, event, subscription.boardId, userId)

		err := connection.WriteJSON(ctx, filteredEvent)
		if err != nil {
			log.Warnw("failed to send event to client", "event", filteredEvent, "err", err)
		}
	}
}

func (manager *boardConnectionManager) getBoardChannel(reqCtx context.Context, subCtx context.Context, boardId uuid.UUID) (chan *realtime.BoardEvent, error) {
	log := logger.FromContext(reqCtx)

	for i := range MaxRetries {
		channel, err := manager.realtime.GetBoardChannel(subCtx, boardId)
		if err == nil {
			return channel, err
		}

		log.Warnw("failed to subscribe to board channel", "board", boardId, "attempt", i, "err", err)

		// context aware sleep. If the user aborted the session, we are not stuck until
		// the retries are done and can also abort the function.
		timer := manager.clock.NewTimer(SleepBetweenRetries)
		select {
		case <-reqCtx.Done():
			timer.Stop()
			return nil, reqCtx.Err()
		case <-subCtx.Done():
			timer.Stop()
			return nil, subCtx.Err()
		case <-timer.C:
		}
	}

	return nil, errors.New("failed to subscribe to board channel")
}
