package auth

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

func discoveryServer(t *testing.T, status int) *httptest.Server {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{
			"issuer":                 server.URL,
			"authorization_endpoint": server.URL + "/authorize",
			"token_endpoint":         server.URL + "/token",
			"userinfo_endpoint":      server.URL + "/userinfo",
		})
	}))
	t.Cleanup(server.Close)
	return server
}

func oidcConfiguration(discoveryURL string) map[string]AuthProviderConfiguration {
	return map[string]AuthProviderConfiguration{
		string(common.TypeOIDC): {
			ClientId:       "scrumlr",
			ClientSecret:   "deployment-secret",
			RedirectUri:    "https://scrumlr.example.com/login/oidc/callback",
			DiscoveryUri:   discoveryURL,
			UserIdentScope: "openid",
			UserNameScope:  "profile",
		},
	}
}

func TestNewAuthConfiguration_FailedOIDCDiscoveryDoesNotPanic(t *testing.T) {
	server := discoveryServer(t, http.StatusInternalServerError)

	var a Auth
	var err error
	require.NotPanics(t, func() {
		a, err = NewAuthConfiguration(oidcConfiguration(server.URL+"/.well-known/openid-configuration"), "", "", nil, nil)
	})

	require.NoError(t, err, "the server must start even if the identity provider is unreachable")
	require.NotNil(t, a)
}

func TestNewAuthConfiguration_FailedOIDCDiscoveryIsReportedAsProviderError(t *testing.T) {
	server := discoveryServer(t, http.StatusInternalServerError)

	a, err := NewAuthConfiguration(oidcConfiguration(server.URL+"/.well-known/openid-configuration"), "", "", nil, nil)
	require.NoError(t, err)

	assert.True(t, a.Exists(common.TypeOIDC), "the provider stays configured, it is shown with an error")
	assert.Error(t, a.ProviderError(common.TypeOIDC))
}

func TestNewAuthConfiguration_SuccessfulOIDCDiscoveryRegistersProvider(t *testing.T) {
	server := discoveryServer(t, http.StatusOK)

	a, err := NewAuthConfiguration(oidcConfiguration(server.URL+"/.well-known/openid-configuration"), "", "", nil, nil)
	require.NoError(t, err)

	assert.NoError(t, a.ProviderError(common.TypeOIDC))
	provider, err := goth.GetProvider("oidc")
	require.NoError(t, err)
	assert.Equal(t, "oidc", provider.Name())
}

func TestProviderError_IsNilForUnconfiguredAndWorkingProviders(t *testing.T) {
	a, err := NewAuthConfiguration(map[string]AuthProviderConfiguration{
		string(common.Google): {ClientId: "id", ClientSecret: "secret", RedirectUri: "https://scrumlr.example.com/login/google/callback"},
	}, "", "", nil, nil)
	require.NoError(t, err)

	assert.NoError(t, a.ProviderError(common.Google))
	assert.NoError(t, a.ProviderError(common.GitHub))
	assert.NoError(t, a.ProviderError(common.TypeOIDC))
}
