package authproviders

import (
	"context"
	"time"
)

const (
	// DefaultDiscoveryTimeout limits a discovery request.
	DefaultDiscoveryTimeout = 5 * time.Second
	// DefaultDiscoveryMaxBytes limits the size of a discovery document.
	DefaultDiscoveryMaxBytes int64 = 1 << 20
)

// Discovery is the part of an OpenID Connect discovery document scrumlr needs.
type Discovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
}

// DiscoveryClient fetches OpenID Connect discovery documents.
type DiscoveryClient interface {
	Discover(ctx context.Context, discoveryURL string) (Discovery, error)
}

// Discoverer fetches discovery documents defensively: only https (plain http only for loopback hosts),
// no redirects, a timeout and a size limit. The document must contain issuer, authorization and token endpoint.
type Discoverer struct {
	Timeout  time.Duration
	MaxBytes int64
}

// NewDiscoverer returns a Discoverer with the default timeout and size limit.
func NewDiscoverer() *Discoverer {
	return &Discoverer{Timeout: DefaultDiscoveryTimeout, MaxBytes: DefaultDiscoveryMaxBytes}
}

// Discover fetches and validates the discovery document at the url.
func (d *Discoverer) Discover(ctx context.Context, discoveryURL string) (Discovery, error) {
	panic("not implemented")
}
