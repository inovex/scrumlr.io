package events

import (
	"context"
	"errors"
	"sync"
	"time"

	"uuid"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"scrumlr.io/server/eventfilter"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/websocket"
)

// ClientQueueSize is the number of events that can be pending for a single connection
// before it is considered too slow and gets aborted.
const ClientQueueSize = 256

// ClientWriteTimeout is the maximum time a single event may take to be written to a connection.
const ClientWriteTimeout = time.Second * 10

var (
	errClientQueueFull = errors.New("client event queue is full")
	errClientWrite     = errors.New("failed to write event to client")
	errClientFilter    = errors.New("failed to filter event for client")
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
	clients       map[websocket.Connection]*boardClient
	cancel        context.CancelFunc
}

// boardClient is a single connection to a board. Events are queued and written by a
// dedicated goroutine, so a slow or stalled connection cannot delay other connections.
type boardClient struct {
	boardId    uuid.UUID
	userId     uuid.UUID
	connection websocket.Connection
	queue      chan *realtime.BoardEvent
	ctx        context.Context
	cancel     context.CancelCauseFunc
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
			clients:       make(map[websocket.Connection]*boardClient),
			cancel:        cancel,
		}

		manager.subscriptions[boardId] = subscription

		go manager.listen(subCtx, subscription)
	}

	clientCtx, cancel := context.WithCancelCause(context.Background())
	client := &boardClient{
		boardId:    boardId,
		userId:     userId,
		connection: connection,
		queue:      make(chan *realtime.BoardEvent, ClientQueueSize),
		ctx:        clientCtx,
		cancel:     cancel,
	}

	subscription.mux.Lock()
	subscription.clients[connection] = client
	subscription.mux.Unlock()

	go client.write()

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

	client, exists := subscription.clients[connection]
	if exists {
		client.cancel(nil)
		delete(subscription.clients, connection)
	}

	if len(subscription.clients) == 0 {
		subscription.cancel()
		delete(manager.subscriptions, boardId)
		return false
	}

	for _, connectedClient := range subscription.clients {
		if connectedClient.userId == userId {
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
	subscription.mux.RLock()
	clients := make([]*boardClient, 0, len(subscription.clients))
	for _, client := range subscription.clients {
		clients = append(clients, client)
	}
	subscription.mux.RUnlock()

	// data required to filter the event is loaded once and not for every client
	filter := manager.filter.Prepare(ctx, event, subscription.boardId)

	for _, client := range clients {
		if client.ctx.Err() != nil {
			continue
		}

		filteredEvent := filter(client.userId)
		if filteredEvent == nil {
			// the event could not be filtered for this client. It must neither receive the
			// unfiltered event nor silently miss it, so it has to load the board again.
			client.cancel(errClientFilter)
			continue
		}

		client.enqueue(filteredEvent)
	}
}

// enqueue never blocks. A client that does not keep up with the events of its board is
// aborted, so it reconnects and loads the current state of the board again.
func (client *boardClient) enqueue(event *realtime.BoardEvent) {
	select {
	case client.queue <- event:
	default:
		client.cancel(errClientQueueFull)
	}
}

func (client *boardClient) write() {
	for {
		// pending events are discarded once the client is unregistered or aborted
		if client.ctx.Err() != nil {
			if cause := context.Cause(client.ctx); !errors.Is(cause, context.Canceled) {
				client.abort(cause)
			}
			return
		}

		select {
		case <-client.ctx.Done():
		case event := <-client.queue:
			writeCtx, cancel := context.WithTimeout(client.ctx, ClientWriteTimeout)
			err := client.connection.WriteJSON(writeCtx, event)
			cancel()

			// a write that fails because the client was unregistered is not an error
			if err != nil && client.ctx.Err() == nil {
				client.cancel(errors.Join(errClientWrite, err))
			}
		}
	}
}

// abort closes the connection without unregistering it. The closed connection ends the read
// loop of the socket, which unregisters the client.
func (client *boardClient) abort(cause error) {
	log := logger.Get()

	reason := "write failed"
	switch {
	case errors.Is(cause, errClientQueueFull):
		reason = "queue full"
	case errors.Is(cause, errClientFilter):
		reason = "filter failed"
	}

	log.Warnw("aborting board websocket, client has to resync", "board", client.boardId, "user", client.userId, "reason", reason, "err", cause)
	websocketAbortedCounter.Add(context.Background(), 1, metric.WithAttributes(
		attribute.String("scrumlr.events.websocket.aborted.reason", reason),
	))

	err := client.connection.Abort(reason)
	if err != nil {
		log.Debugw("failed to abort board websocket", "board", client.boardId, "user", client.userId, "err", err)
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
