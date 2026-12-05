package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/extra/redisotel/v9"
	"github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel/attribute"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
)

type redisClient struct {
	con *redis.Client
}

type RedisServer struct {
	Addr     string
	Password string
	Username string
	TLS      bool
	CAFile   string
}

func NewRedis(server RedisServer) (*Broker, error) {
	connection, err := connectRedis(server)
	if err != nil {
		return nil, err
	}
	return &Broker{Con: connection}, nil
}

func connectRedis(server RedisServer) (*redisClient, error) {
	tlsConfig, err := redisTLSConfig(server)
	if err != nil {
		return nil, err
	}

	rdb := redis.NewClient(&redis.Options{
		Addr:      server.Addr,
		Username:  server.Username,
		Password:  server.Password,
		DB:        0, // use default DB
		TLSConfig: tlsConfig,
	})

	err = redisotel.InstrumentTracing(rdb)
	if err != nil {
		return nil, err
	}

	err = redisotel.InstrumentMetrics(rdb)
	if err != nil {
		return nil, err
	}

	return &redisClient{con: rdb}, err
}

func encodeEvent(event any) (string, error) {
	data, err := json.Marshal(event)
	if err != nil {
		return "", fmt.Errorf("failed to marshal event: %w", err)
	}
	return string(data), nil
}

func decodeEvent(data string, into any) error {
	err := json.Unmarshal([]byte(data), into)
	if err != nil {
		return fmt.Errorf("failed to unmarshal event: %w", err)
	}
	return nil
}

func (r *redisClient) Publish(ctx context.Context, subject string, event any) error {
	ctx, span := tracer.Start(ctx, "scrumlr.realtime.redis.publish")
	defer span.End()
	log := logger.FromContext(ctx)

	span.SetAttributes(
		attribute.String("scrumlr.realtime.redis.publish.subject", subject),
	)

	payload, err := encodeEvent(event)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to encode event"))
		log.Errorw("failed to encode event", "err", err)
		return fmt.Errorf("failed to encode event: %w", err)
	}

	_, err = r.con.Publish(ctx, subject, payload).Result()
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to encode event"))
		log.Errorw("failed to encode event", "err", err)
		return fmt.Errorf("failed to publish event: %w", err)
	}

	return nil
}

func (r *redisClient) SubscribeToBoardSessionEvents(ctx context.Context, subject string) (chan *BoardSessionRequestEventType, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.realtime.redis.subscribe.session")
	defer span.End()
	log := logger.FromContext(ctx)

	span.SetAttributes(
		attribute.String("scrumlr.realtime.redis.subscribe.session.subject", subject),
	)

	retChannel := make(chan *BoardSessionRequestEventType)
	pubsub := r.con.Subscribe(ctx, subject)

	event, err := pubsub.Receive(ctx)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to subscribe"))
		log.Errorw("failed to subscribe", "err", err)
		return nil, fmt.Errorf("failed to subscribe: %w", err)
	}

	switch event := event.(type) {
	case *redis.Message:
		var boardEvent BoardSessionRequestEventType
		err := decodeEvent(event.Payload, &boardEvent)
		if err == nil {
			retChannel <- &boardEvent
		}
	default:
		// do nothing
	}

	c := pubsub.Channel(redis.WithChannelHealthCheckInterval(10 * time.Second))

	go func() {
		defer func() {
			_ = pubsub.Close()
			close(retChannel)
		}()

		for {
			select {
			case msg := <-c:
				var event BoardSessionRequestEventType
				err := decodeEvent(msg.Payload, &event)
				if err == nil {
					retChannel <- &event
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	return retChannel, nil
}

func (r *redisClient) SubscribeToBoardEvents(ctx context.Context, subject string) (chan *BoardEvent, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.realtime.redis.subscribe.board")
	defer span.End()
	log := logger.FromContext(ctx)

	span.SetAttributes(
		attribute.String("scrumlr.realtime.redis.subscribe.board.subject", subject),
	)

	retChannel := make(chan *BoardEvent)
	pubsub := r.con.Subscribe(ctx, subject)

	event, err := pubsub.Receive(ctx)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to subscribe"))
		log.Errorw("failed to subscribe", "err", err)
		return nil, fmt.Errorf("failed to subscribe: %w", err)
	}

	switch event := event.(type) {
	case *redis.Message:
		var boardEvent BoardEvent
		err := decodeEvent(event.Payload, &boardEvent)
		if err == nil {
			retChannel <- &boardEvent
		}
	default:
		// do nothing
	}

	c := pubsub.Channel(redis.WithChannelHealthCheckInterval(10 * time.Second))
	go func() {
		defer func() {
			_ = pubsub.Close()
			close(retChannel)
		}()

		for {
			select {
			case msg := <-c:
				var event BoardEvent
				err := decodeEvent(msg.Payload, &event)
				if err == nil {
					retChannel <- &event
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	return retChannel, nil
}

// patternChannelSize is the number of pattern messages go-redis buffers for a slow consumer.
const patternChannelSize = 4096

// SubscribePattern subscribes to all subjects matching the pattern with PSUBSCRIBE. The Redis glob "*" also matches
// dots, so channels are additionally checked to match "*" with exactly one subject token, like NATS.
func (r *redisClient) SubscribePattern(ctx context.Context, pattern string) (chan []byte, error) {
	_, span := tracer.Start(ctx, "scrumlr.realtime.redis.subscribe.pattern")
	defer span.End()
	log := logger.FromContext(ctx)

	span.SetAttributes(
		attribute.String("scrumlr.realtime.redis.subscribe.pattern.pattern", pattern),
	)

	pubsub := r.con.PSubscribe(ctx, pattern)

	// wait for the confirmation, so no message published after the return is missed
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		otel.RecordErrorSpan(span, err, new("failed to subscribe to pattern"))
		log.Errorw("failed to subscribe to pattern", "pattern", pattern, "err", err)
		return nil, fmt.Errorf("failed to subscribe to pattern %s: %w", pattern, err)
	}

	// a larger buffer than the default, so a slow consumer does not make go-redis drop revocations
	messages := pubsub.Channel(
		redis.WithChannelHealthCheckInterval(10*time.Second),
		redis.WithChannelSize(patternChannelSize),
	)
	retChannel := make(chan []byte)
	go func() {
		defer func() {
			_ = pubsub.Close()
			close(retChannel)
		}()

		for {
			select {
			case msg, ok := <-messages:
				if !ok {
					return
				}
				if !subjectMatches(pattern, msg.Channel) {
					continue
				}
				select {
				case retChannel <- []byte(msg.Payload):
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()

	return retChannel, nil
}

// subjectMatches reports whether the dot separated subject matches the pattern, in which "*" stands for one token.
func subjectMatches(pattern, subject string) bool {
	patternTokens := strings.Split(pattern, ".")
	subjectTokens := strings.Split(subject, ".")
	if len(patternTokens) != len(subjectTokens) {
		return false
	}
	for i, token := range patternTokens {
		if token != "*" && token != subjectTokens[i] {
			return false
		}
	}
	return true
}
