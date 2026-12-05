package realtime

import (
	"context"
	"errors"

	"github.com/urfave/cli/v3"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/trace"
	"scrumlr.io/server/logger"
)

var tracer trace.Tracer = otel.Tracer("scrumlr.io/server/realtime")

// Client can publish data to an external queue and receive events from
// that external queue
type Client interface {
	// Publish an event to the queue
	Publish(ctx context.Context, subject string, event any) error

	// SubscribeToBoardSessionEvents subscribes to the given topic and return a channel
	// with the received BoardSessionRequestEventType
	SubscribeToBoardSessionEvents(ctx context.Context, subject string) (chan *BoardSessionRequestEventType, error)

	// SubscribeToBoardEvents subscribes to the given topic and return a channel
	// with the received BoardEvent
	SubscribeToBoardEvents(ctx context.Context, subject string) (chan *BoardEvent, error)

	// SubscribePattern subscribes to all subjects matching the pattern, in which "*" stands for one subject token
	// (e.g. "user.*.revoked"), and returns a channel with the raw JSON payloads. The channel is closed when the
	// context is done.
	SubscribePattern(ctx context.Context, pattern string) (chan []byte, error)
}

// The Broker enables a user to broadcast and receive events
type Broker struct {
	Con Client
}

func InitializeRealtime(ctx context.Context, cli *cli.Command) (*Broker, error) {
	log := logger.FromContext(ctx)

	var broker *Broker

	// the cache uses the same broker selection, so the warning covers both
	ignored := ignoredTransportTLSOptions(cli.String("redis-address"), cli.Bool("redis-tls"), cli.String("redis-ca-file"), cli.String("nats-ca-file"))
	for _, option := range ignored {
		log.Warnf("%s is set but has no effect, because the other message broker is used (redis is used whenever redis-address is set)", option)
	}

	if cli.String("redis-address") != "" {
		redis := RedisServer{
			Addr:     cli.String("redis-address"),
			Username: cli.String("redis-username"),
			Password: cli.String("redis-password"),
			TLS:      cli.Bool("redis-tls"),
			CAFile:   cli.String("redis-ca-file"),
		}

		log.Infof("Connecting to redis at %v as message broker", redis.Addr)

		broker, err := NewRedis(redis)
		return broker, err
	}

	if cli.String("nats") != "" {
		address := cli.String("nats")

		log.Infof("Connecting to nats at %v as message broker", address)

		broker, err := NewNats(address, natsTLSOptions(cli.String("nats-ca-file"))...)
		return broker, err
	}

	return broker, errors.New("no valid message broker configuration found")
}
