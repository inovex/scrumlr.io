package realtime

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/attribute"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
)

type natsClient struct {
	con *nats.Conn
}

// NewNats returns a new NATs backed Broker
func NewNats(url string, options ...nats.Option) (*Broker, error) {
	// Connect to a server
	nc, err := nats.Connect(url, append([]nats.Option{nats.ErrorHandler(logAsyncNatsError)}, options...)...)
	if err != nil {
		return nil, fmt.Errorf("unable to connect to nats server %s: %w", url, err)
	}

	return &Broker{
		Con: &natsClient{con: nc},
	}, nil
}

// logAsyncNatsError logs errors NATS reports asynchronously, e.g. messages dropped for a slow consumer.
func logAsyncNatsError(_ *nats.Conn, subscription *nats.Subscription, err error) {
	if subscription != nil {
		logger.Get().Errorw("nats subscription error", "subject", subscription.Subject, "err", err)
		return
	}
	logger.Get().Errorw("nats error", "err", err)
}

// Publish the given event to the given subject
func (n *natsClient) Publish(ctx context.Context, subject string, event any) error {
	ctx, span := tracer.Start(ctx, "scrumlr.realtime.nats.publish")
	defer span.End()
	log := logger.FromContext(ctx)

	span.SetAttributes(
		attribute.String("scrumlr.realtime.nats.publish.subject", subject),
	)

	data, err := json.Marshal(event)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to marshal event"))
		log.Errorw("unable to marshal event in publish", "subject", subject, "event", event, "err", err)
	}

	return n.con.Publish(subject, data)
}

// SubscribeToBoardSessionEvents subscribes to the given subject
func (n *natsClient) SubscribeToBoardSessionEvents(ctx context.Context, subject string) (chan *BoardSessionRequestEventType, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.realtime.nats.subscribe.session")
	defer span.End()
	log := logger.FromContext(ctx)

	span.SetAttributes(
		attribute.String("scrumlr.realtime.nats.subscribe.session.sbject", subject),
	)

	receiverChan := make(chan *BoardSessionRequestEventType)
	subscription, err := n.con.Subscribe(subject, func(msg *nats.Msg) {
		var event BoardSessionRequestEventType
		if err := json.Unmarshal(msg.Data, &event); err != nil {
			otel.RecordErrorSpan(span, err, new("failed to unmarshal event"))
			log.Errorw("unable to unmarshal board session event in subscribeToBoardSessionEvents", "subject", subject, "err", err)
			return
		}

		receiverChan <- &event
	})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to subcribe to subject"))
		return nil, fmt.Errorf("failed to subscribe to subject %s: %w", subject, err)
	}

	go func() {
		<-ctx.Done()
		_ = subscription.Unsubscribe()
		close(receiverChan)
	}()

	return receiverChan, nil
}

// SubscribeToBoardEvents subscribes to the given subject
func (n *natsClient) SubscribeToBoardEvents(ctx context.Context, subject string) (chan *BoardEvent, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.realtime.nats.subscribe.board")
	defer span.End()
	log := logger.FromContext(ctx)

	span.SetAttributes(
		attribute.String("scrumlr.realtime.nats.subscribe.board.sbject", subject),
	)

	receiverChan := make(chan *BoardEvent)
	subscription, err := n.con.Subscribe(subject, func(msg *nats.Msg) {
		var event BoardEvent
		if err := json.Unmarshal(msg.Data, &event); err != nil {
			otel.RecordErrorSpan(span, err, new("failed to unmarshal event"))
			log.Errorw("unable to unmarshal board event in subscribeToBoardEvents", "subject", subject, "err", err)
			return
		}

		select {
		case receiverChan <- &event:
		case <-ctx.Done():
		}

	})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to subcribe to subject"))
		return nil, fmt.Errorf("failed to subscribe to subject %s: %w", subject, err)
	}

	go func() {
		<-ctx.Done()
		_ = subscription.Unsubscribe()
		close(receiverChan)
	}()

	return receiverChan, nil
}

// Pending limits of pattern subscriptions: NATS buffers this many messages (or bytes) for a slow consumer before it
// drops messages and reports a slow consumer error.
const (
	patternPendingMessages = 65536
	patternPendingBytes    = 64 * 1024 * 1024
)

// SubscribePattern subscribes to all subjects matching the pattern, using the NATS wildcard "*" for one token.
func (n *natsClient) SubscribePattern(ctx context.Context, pattern string) (chan []byte, error) {
	_, span := tracer.Start(ctx, "scrumlr.realtime.nats.subscribe.pattern")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.realtime.nats.subscribe.pattern.pattern", pattern),
	)

	// the handler hands the messages to the forwarding goroutine; it is never closed, so a late handler cannot panic
	messages := make(chan []byte)
	subscription, err := n.con.Subscribe(pattern, func(msg *nats.Msg) {
		select {
		case messages <- msg.Data:
		case <-ctx.Done():
		}
	})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to subcribe to pattern"))
		return nil, fmt.Errorf("failed to subscribe to pattern %s: %w", pattern, err)
	}
	if err := subscription.SetPendingLimits(patternPendingMessages, patternPendingBytes); err != nil {
		_ = subscription.Unsubscribe()
		otel.RecordErrorSpan(span, err, new("failed to set pending limits"))
		return nil, fmt.Errorf("failed to set pending limits of pattern %s: %w", pattern, err)
	}

	// only this goroutine sends to the channel, so it can close it safely
	receiverChan := make(chan []byte)
	go func() {
		defer close(receiverChan)
		defer func() { _ = subscription.Unsubscribe() }()

		for {
			select {
			case <-ctx.Done():
				return
			case data := <-messages:
				select {
				case receiverChan <- data:
				case <-ctx.Done():
					return
				}
			}
		}
	}()

	return receiverChan, nil
}
