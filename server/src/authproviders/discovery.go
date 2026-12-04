package authproviders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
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

// oidcDocument is the discovery document including the optional endpoints the login needs.
type oidcDocument struct {
	Discovery
	UserInfoEndpoint   string `json:"userinfo_endpoint"`
	EndSessionEndpoint string `json:"end_session_endpoint"`
	JWKSURI            string `json:"jwks_uri"`
}

// Discover fetches and validates the discovery document at the url.
func (d *Discoverer) Discover(ctx context.Context, discoveryURL string) (Discovery, error) {
	document, err := d.fetch(ctx, discoveryURL)
	if err != nil {
		return Discovery{}, err
	}
	return document.Discovery, nil
}

func (d *Discoverer) fetch(ctx context.Context, discoveryURL string) (oidcDocument, error) {
	target, err := validateDiscoveryURL(discoveryURL)
	if err != nil {
		return oidcDocument{}, err
	}

	timeout := d.Timeout
	if timeout <= 0 {
		timeout = DefaultDiscoveryTimeout
	}
	maxBytes := d.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultDiscoveryMaxBytes
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return oidcDocument{}, fmt.Errorf("invalid discovery url: %w", err)
	}
	request.Header.Set("Accept", "application/json")

	client := &http.Client{
		Timeout: timeout,
		// a redirect could lead to an internal address, it is reported as a non-success status instead
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	response, err := client.Do(request)
	if err != nil {
		return oidcDocument{}, fmt.Errorf("discovery request failed: %w", err)
	}
	defer response.Body.Close()

	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return oidcDocument{}, fmt.Errorf("discovery returned status %d", response.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(response.Body, maxBytes+1))
	if err != nil {
		return oidcDocument{}, fmt.Errorf("unable to read the discovery document: %w", err)
	}
	if int64(len(body)) > maxBytes {
		return oidcDocument{}, fmt.Errorf("the discovery document is larger than %d bytes", maxBytes)
	}

	var document oidcDocument
	if err := json.Unmarshal(body, &document); err != nil {
		return oidcDocument{}, errors.New("the discovery document is no valid JSON")
	}

	var missing []string
	if strings.TrimSpace(document.Issuer) == "" {
		missing = append(missing, "issuer")
	}
	if strings.TrimSpace(document.AuthorizationEndpoint) == "" {
		missing = append(missing, "authorization_endpoint")
	}
	if strings.TrimSpace(document.TokenEndpoint) == "" {
		missing = append(missing, "token_endpoint")
	}
	if len(missing) > 0 {
		return oidcDocument{}, fmt.Errorf("the discovery document lacks %s", strings.Join(missing, ", "))
	}
	if err := validateEndpoints(document); err != nil {
		return oidcDocument{}, err
	}
	return document, nil
}

// validateEndpoints applies the rule of the discovery url to the endpoints of the document: the client secret and
// the tokens must never be sent in plain text to a remote host.
func validateEndpoints(document oidcDocument) error {
	endpoints := []struct {
		name     string
		value    string
		optional bool
	}{
		{name: "authorization_endpoint", value: document.AuthorizationEndpoint},
		{name: "token_endpoint", value: document.TokenEndpoint},
		{name: "userinfo_endpoint", value: document.UserInfoEndpoint, optional: true},
		{name: "jwks_uri", value: document.JWKSURI, optional: true},
		{name: "end_session_endpoint", value: document.EndSessionEndpoint, optional: true},
	}
	for _, endpoint := range endpoints {
		if endpoint.optional && strings.TrimSpace(endpoint.value) == "" {
			continue
		}
		if _, err := validateEndpointURL(endpoint.value); err != nil {
			return fmt.Errorf("the %s of the discovery document must be an absolute https url", endpoint.name)
		}
	}
	return nil
}

// validateDiscoveryURL allows absolute https urls and plain http urls to loopback hosts.
func validateDiscoveryURL(discoveryURL string) (*url.URL, error) {
	return validateEndpointURL(discoveryURL)
}

// validateEndpointURL allows absolute https urls and plain http urls to loopback hosts.
func validateEndpointURL(discoveryURL string) (*url.URL, error) {
	target, err := url.Parse(strings.TrimSpace(discoveryURL))
	if err != nil || target.Host == "" || target.Hostname() == "" {
		return nil, errors.New("the discovery url must be an absolute https url")
	}
	switch strings.ToLower(target.Scheme) {
	case "https":
		return target, nil
	case "http":
		if isLoopbackHost(target.Hostname()) {
			return target, nil
		}
		return nil, errors.New("the discovery url must use https")
	default:
		return nil, errors.New("the discovery url must be an absolute https url")
	}
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
