package authproviders

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/markbates/goth/providers/openidConnect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsPublicAddress(t *testing.T) {
	notPublic := []string{
		"127.0.0.1", "::1", // loopback
		"10.1.2.3", "172.16.0.1", "192.168.178.1", "fd00::1", // private
		"169.254.169.254", "fe80::1", // link-local, cloud metadata
		"0.0.0.0", "::", // unspecified
		"224.0.0.1", "ff02::1", // multicast
		"100.64.0.1",               // carrier-grade NAT
		"198.18.0.1",               // benchmarking
		"192.0.2.1", "2001:db8::1", // documentation
		"255.255.255.255",                     // broadcast
		"::ffff:10.0.0.1", "::ffff:127.0.0.1", // IPv4-mapped internal addresses
		"64:ff9b::a00:1", // NAT64 to 10.0.0.1
	}
	for _, address := range notPublic {
		assert.False(t, IsPublicAddress(netip.MustParseAddr(address)), address)
	}

	public := []string{"8.8.8.8", "1.1.1.1", "2001:4860:4860::8888", "::ffff:8.8.8.8"}
	for _, address := range public {
		assert.True(t, IsPublicAddress(netip.MustParseAddr(address)), address)
	}
}

func TestDiscover_RefusesLoopbackServerByDefault(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the server must not be reached")
	}))
	t.Cleanup(server.Close)

	_, err := NewDiscoverer(EgressPolicy{}).Discover(t.Context(), server.URL+"/.well-known/openid-configuration")

	require.ErrorIs(t, err, ErrPrivateAddress)
	assert.Contains(t, err.Error(), AllowPrivateNetworksEnv, "the message must tell how to allow private networks")
}

func TestDiscover_RefusesHostNamesResolvingToLoopback(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the server must not be reached")
	}))
	t.Cleanup(server.Close)
	// https to a host name passes the url validation, the resolved address is checked when connecting
	discoveryURL := strings.Replace(server.URL, "127.0.0.1", "localhost", 1) + "/.well-known/openid-configuration"

	_, err := NewDiscoverer(EgressPolicy{}).Discover(t.Context(), discoveryURL)

	require.ErrorIs(t, err, ErrPrivateAddress)
}

func TestDiscover_AllowsLoopbackServerWithPrivateNetworks(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)

	discovery, err := NewDiscoverer(EgressPolicy{AllowPrivateNetworks: true}).Discover(t.Context(), discoveryURL)

	require.NoError(t, err)
	assert.NotEmpty(t, discovery.Issuer)
}

func TestEgressClient_RefusesPrivateAddressesForEveryRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("the server must not be reached")
	}))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/token", nil)
	require.NoError(t, err)

	_, err = EgressPolicy{}.Client(time.Second, true).Do(request)

	require.ErrorIs(t, err, ErrPrivateAddress)
}

func TestNewOIDCProvider_UsesTheEgressPolicyForTheLogin(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)

	provider, err := NewOIDCProvider(t.Context(), OIDCConfig{
		Slug:         "acme",
		ClientID:     "scrumlr",
		ClientSecret: "secret",
		RedirectURI:  testRedirectURIBase + "acme/callback",
		DiscoveryURL: discoveryURL,
		Scopes:       []string{"openid"},
		Egress:       EgressPolicy{AllowPrivateNetworks: true},
	})
	require.NoError(t, err)

	oidcProvider, ok := provider.(*openidConnect.Provider)
	require.True(t, ok)
	require.NotNil(t, oidcProvider.HTTPClient, "token and user info requests must not use the default client")
	transport, ok := oidcProvider.HTTPClient.Transport.(*http.Transport)
	require.True(t, ok)
	assert.NotNil(t, transport.DialContext, "the dialer must check the addresses")
}

func TestNewOIDCProvider_RefusesPrivateDiscoveryByDefault(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)

	_, err := NewOIDCProvider(t.Context(), OIDCConfig{
		Slug:         "acme",
		DiscoveryURL: discoveryURL,
	})

	require.ErrorIs(t, err, ErrPrivateAddress)
}
