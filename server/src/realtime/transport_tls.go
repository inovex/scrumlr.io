package realtime

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"

	"github.com/nats-io/nats.go"
)

// redisTLSConfig returns the TLS configuration for the connection to Redis, or nil if TLS is not enabled.
// The certificate of the server is verified against the host of the address, using the CA from the CA file
// if one is set and the system trust store otherwise.
func redisTLSConfig(server RedisServer) (*tls.Config, error) {
	if !server.TLS {
		if server.CAFile != "" {
			return nil, errors.New("redis-ca-file is set, but redis-tls is not enabled")
		}
		return nil, nil
	}

	config := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: hostOf(server.Addr),
	}

	if server.CAFile != "" {
		pem, err := os.ReadFile(server.CAFile)
		if err != nil {
			return nil, fmt.Errorf("unable to read redis-ca-file %q: %w", server.CAFile, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("redis-ca-file %q contains no PEM encoded certificate", server.CAFile)
		}
		config.RootCAs = pool
	}

	return config, nil
}

// hostOf returns the host of an address with or without port.
func hostOf(addr string) string {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return host
}

// natsTLSOptions returns the options to trust the CA from the CA file for the connection to NATS.
// A configured CA enforces TLS, even for nats:// URLs.
func natsTLSOptions(caFile string) []nats.Option {
	if caFile == "" {
		return nil
	}
	return []nats.Option{nats.RootCAs(caFile)}
}

// ignoredTransportTLSOptions returns the names of the TLS options that are set but have no effect, because the
// other message broker is used: Redis is used whenever a Redis address is set, NATS otherwise.
func ignoredTransportTLSOptions(redisAddress string, redisTLS bool, redisCAFile, natsCAFile string) []string {
	var ignored []string
	if redisAddress != "" {
		if natsCAFile != "" {
			ignored = append(ignored, "nats-ca-file")
		}
		return ignored
	}
	if redisTLS {
		ignored = append(ignored, "redis-tls")
	}
	if redisCAFile != "" {
		ignored = append(ignored, "redis-ca-file")
	}
	return ignored
}
