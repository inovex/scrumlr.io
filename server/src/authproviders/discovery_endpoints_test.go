package authproviders

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/markbates/goth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
)

// endpointFields are the endpoints of a discovery document that receive secrets or tokens.
var endpointFields = []string{"authorization_endpoint", "token_endpoint", "userinfo_endpoint", "jwks_uri", "end_session_endpoint"}

// newDiscoveryServerWithEndpoint serves a valid discovery document whose field is replaced by the value.
func newDiscoveryServerWithEndpoint(t *testing.T, field, value string) string {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		document := discoveryDocument(server.URL)
		document[field] = value
		_ = json.NewEncoder(w).Encode(document)
	}))
	t.Cleanup(server.Close)
	return server.URL + "/.well-known/openid-configuration"
}

func TestDiscoverer_RejectsPlainHTTPEndpointsOfRemoteHosts(t *testing.T) {
	for _, field := range endpointFields {
		t.Run(field, func(t *testing.T) {
			discoveryURL := newDiscoveryServerWithEndpoint(t, field, "http://sso.example.invalid/"+field)

			_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), discoveryURL)

			require.Error(t, err, "the client secret or tokens could be sent in plain text")
			assert.Contains(t, err.Error(), field, "the message must name the endpoint")
		})
	}
}

func TestDiscoverer_RejectsRelativeAndNonHTTPSEndpoints(t *testing.T) {
	for _, value := range []string{"/token", "ftp://sso.example.invalid/token", "not a url"} {
		discoveryURL := newDiscoveryServerWithEndpoint(t, "token_endpoint", value)

		_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), discoveryURL)

		assert.Error(t, err, "%q", value)
	}
}

func TestDiscoverer_AcceptsHTTPSEndpointsAndMissingOptionalEndpoints(t *testing.T) {
	for _, field := range []string{"userinfo_endpoint", "jwks_uri", "end_session_endpoint"} {
		t.Run(field, func(t *testing.T) {
			discoveryURL := newDiscoveryServerWithEndpoint(t, field, "")

			_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), discoveryURL)

			assert.NoError(t, err)
		})
	}
	discoveryURL := newDiscoveryServerWithEndpoint(t, "token_endpoint", "https://sso.example.invalid/token")
	_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), discoveryURL)
	assert.NoError(t, err)
}

func TestCreate_PlainHTTPTokenEndpointIsDiscoveryFailed(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{})
	actor := f.users.admin(common.Google)
	discoveryURL := newDiscoveryServerWithEndpoint(t, "token_endpoint", "http://sso.example.invalid/token")

	_, err := f.service.Create(t.Context(), actor, validCreateRequest("company-sso", discoveryURL))

	requireProviderError(t, err, http.StatusUnprocessableEntity, CodeDiscoveryFailed)
	assert.Zero(t, f.db.creates())
}

func TestTest_PlainHTTPTokenEndpointIsReported(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{})
	discoveryURL := newDiscoveryServerWithEndpoint(t, "token_endpoint", "http://sso.example.invalid/token")

	result := f.service.Test(t.Context(), discoveryURL)

	assert.False(t, result.OK)
	assert.Contains(t, result.Error, "token_endpoint")
}

func TestRegistry_DefaultBuildWithPlainHTTPTokenEndpointSetsErrorStatus(t *testing.T) {
	discoveryURL := newDiscoveryServerWithEndpoint(t, "token_endpoint", "http://sso.example.invalid/token")
	db := newFakeDatabase()
	registry := NewRegistry(RegistryConfig{Database: db, Cipher: newTestCipher(t, 1), RedirectURIBase: testRedirectURIBase, Egress: allowLocalNetwork})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme-plain", discoveryURL, true)

	require.NoError(t, registry.Reconcile(t.Context()))

	require.Eventually(t, func() bool {
		p, _ := registry.Get("acme-plain")
		return p.Status == StatusError
	}, eventually, tick)
	provider, _ := registry.Get("acme-plain")
	assert.Contains(t, provider.StatusMessage, "token_endpoint")
	_, usable := registry.Resolve("acme-plain")
	assert.False(t, usable)
	_, err := goth.GetProvider("acme-plain")
	assert.Error(t, err, "the client secret must never be handed to a provider with a plain http token endpoint")
}
