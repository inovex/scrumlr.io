package authproviders

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDiscoverer_ReturnsIssuerAndEndpoints(t *testing.T) {
	server, discoveryURL := newDiscoveryServer(t)

	discovery, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), discoveryURL)

	require.NoError(t, err)
	assert.Equal(t, Discovery{
		Issuer:                server.URL,
		AuthorizationEndpoint: server.URL + "/authorize",
		TokenEndpoint:         server.URL + "/token",
	}, discovery)
}

func TestDiscoverer_AllowsPlainHTTPForLocalhost(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	localhostURL := strings.Replace(discoveryURL, "127.0.0.1", "localhost", 1)

	_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), localhostURL)

	assert.NoError(t, err)
}

func TestDiscoverer_NonSuccessStatusFails(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusInternalServerError} {
		discoveryURL := newFailingDiscoveryServer(t, status)

		_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), discoveryURL)

		assert.Error(t, err, "status %d", status)
	}
}

func TestDiscoverer_InvalidJSONFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>login</html>"))
	}))
	t.Cleanup(server.Close)

	_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), server.URL)

	assert.Error(t, err)
}

func TestDiscoverer_DocumentWithoutRequiredFieldFails(t *testing.T) {
	for _, missing := range []string{"issuer", "authorization_endpoint", "token_endpoint"} {
		t.Run(missing, func(t *testing.T) {
			var server *httptest.Server
			server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				document := discoveryDocument(server.URL)
				delete(document, missing)
				_ = json.NewEncoder(w).Encode(document)
			}))
			t.Cleanup(server.Close)

			_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), server.URL)

			assert.Error(t, err)
		})
	}
}

func TestDiscoverer_RejectsNonHTTPSURLsWithoutRequest(t *testing.T) {
	for _, discoveryURL := range []string{
		"",
		"not a url",
		"http://sso.example.invalid/.well-known/openid-configuration",
		"ftp://sso.example.invalid/.well-known/openid-configuration",
		"file:///etc/passwd",
		"//sso.example.invalid/.well-known/openid-configuration",
	} {
		_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), discoveryURL)

		assert.Error(t, err, "%q", discoveryURL)
	}
}

func TestDiscoverer_DoesNotFollowRedirects(t *testing.T) {
	var redirected atomic.Bool
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			redirected.Store(true)
			_ = json.NewEncoder(w).Encode(discoveryDocument(server.URL))
			return
		}
		http.Redirect(w, r, "/target", http.StatusFound)
	}))
	t.Cleanup(server.Close)

	_, err := NewDiscoverer(allowLocalNetwork).Discover(t.Context(), server.URL+"/start")

	assert.Error(t, err)
	assert.False(t, redirected.Load(), "a redirect could lead to an internal address")
}

func TestDiscoverer_TimesOut(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(3 * time.Second):
		}
	}))
	t.Cleanup(server.Close)
	discoverer := &Discoverer{Timeout: 50 * time.Millisecond, MaxBytes: DefaultDiscoveryMaxBytes, Egress: allowLocalNetwork}

	start := time.Now()
	_, err := discoverer.Discover(t.Context(), server.URL)

	assert.Error(t, err)
	assert.Less(t, time.Since(start), time.Second)
}

func TestDiscoverer_RejectsDocumentsAboveTheSizeLimit(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		document := discoveryDocument(server.URL)
		document["padding"] = strings.Repeat("x", 4096)
		_ = json.NewEncoder(w).Encode(document)
	}))
	t.Cleanup(server.Close)
	discoverer := &Discoverer{Timeout: DefaultDiscoveryTimeout, MaxBytes: 1024, Egress: allowLocalNetwork}

	_, err := discoverer.Discover(t.Context(), server.URL)

	assert.Error(t, err, "an otherwise valid document above the limit must be rejected")
}

func TestDiscoverer_AcceptsDocumentsBelowTheSizeLimit(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	discoverer := &Discoverer{Timeout: DefaultDiscoveryTimeout, MaxBytes: 1024, Egress: allowLocalNetwork}

	_, err := discoverer.Discover(t.Context(), discoveryURL)

	assert.NoError(t, err)
}
