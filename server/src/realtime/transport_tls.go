package realtime

import (
	"crypto/tls"

	"github.com/nats-io/nats.go"
)

func redisTLSConfig(server RedisServer) (*tls.Config, error) {
	panic("not implemented")
}

func natsTLSOptions(caFile string) []nats.Option {
	panic("not implemented")
}
