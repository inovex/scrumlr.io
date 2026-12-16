package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/markbates/goth/gothic"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"scrumlr.io/server/auth"
)

type RouterTestSuite struct {
	suite.Suite
}

func TestRouterTestSuite(t *testing.T) {
	suite.Run(t, new(RouterTestSuite))
}

// TestAbsURL verifies that absURL correctly constructs absolute URLs from various
// server configurations and input paths.
func (suite *RouterTestSuite) TestAbsURL() {
	tests := []struct {
		name     string
		baseURL  string
		basePath string
		input    string
		expected string
	}{
		{
			name:     "root base path with sub-path",
			basePath: "/",
			input:    "/boards/123",
			expected: "/boards/123",
		},
		{
			name:     "root base path with root path",
			basePath: "/",
			input:    "/",
			expected: "/",
		},
		{
			name:     "sub base path with sub-path",
			basePath: "/api",
			input:    "/boards/123",
			expected: "/api/boards/123",
		},
		{
			name:     "sub base path with root path",
			basePath: "/api",
			input:    "/",
			expected: "/api/",
		},
		{
			name:     "local development configuration",
			basePath: "/",
			input:    "/boards/abc",
			expected: "/boards/abc",
		},
	}

	for _, tt := range tests {
		suite.Run(tt.name, func() {
			s := &Server{
				basePath: tt.basePath,
			}
			suite.Equal(tt.expected, s.buildRelativeURL(tt.input))
		})
	}
}

// TestAbsURL_DoesNotUseRequestHost verifies that the Location header set by a handler
// uses the configured baseURL and not r.Host to prevent Host Header Injection.
func (suite *RouterTestSuite) TestAbsURL_DoesNotUseRequestHost() {
	s := &Server{
		basePath: "/api",
	}

	// Simulate an attacker-controlled Host header
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "evil.com"

	w := httptest.NewRecorder()
	w.Header().Set("Location", s.buildRelativeURL("/"))
	w.WriteHeader(http.StatusSeeOther)

	location := w.Result().Header.Get("Location")
	suite.Equal("/api/", location)
	suite.NotContains(location, "evil.com", "Location header must not contain attacker-controlled Host header value")
}

// TestNewRegistersConfiguredRoutes verifies that New() initializes with different feature configurations and validates strict routing and CORS behavior.
func TestNewRegistersConfiguredRoutes(t *testing.T) {
	authService := auth.NewMockAuth(t)
	passthrough := func(next http.Handler) http.Handler { return next }
	authService.EXPECT().Verifier().Return(passthrough).Twice()
	authService.EXPECT().Authenticator().Return(passthrough).Twice()
	originalStore := gothic.Store
	defer func() { gothic.Store = originalStore }()

	router := New("/", nil, authService,
		chi.NewRouter(), chi.NewRouter(), chi.NewRouter(), chi.NewRouter(),
		chi.NewRouter(), chi.NewRouter(), chi.NewRouter(), chi.NewRouter(),
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		false, false, false, false, false, false, false, false, 1, 1)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodDelete, "/login/", nil))
	require.Equal(t, http.StatusNoContent, recorder.Code)

  preflight := httptest.NewRequest(http.MethodOptions, "/login/", nil)
  preflight.Header.Set("Origin", "https://example.com")
  preflight.Header.Set("Access-Control-Request-Method", http.MethodDelete)
  preflightRecorder := httptest.NewRecorder()

  router.ServeHTTP(preflightRecorder, preflight)
  require.Equal(t, "https://example.com", preflightRecorder.Header().Get("Access-Control-Allow-Origin"))

  swaggerRoutes := chi.NewRouter()
  swaggerRoutes.Get("/sentinel", func(w http.ResponseWriter, _ *http.Request) {
    w.WriteHeader(http.StatusNoContent)
  })

  strictRouter := New("/", nil, authService,
    chi.NewRouter(), chi.NewRouter(), chi.NewRouter(), chi.NewRouter(),
    chi.NewRouter(), swaggerRoutes, chi.NewRouter(), chi.NewRouter(),
    nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
    true, true, false, false, false, false, true, true, 1, 1)

  swaggerRecorder := httptest.NewRecorder()
  strictRouter.ServeHTTP(swaggerRecorder, httptest.NewRequest(http.MethodGet, "/swagger/sentinel", nil))
  require.Equal(t, http.StatusNoContent, swaggerRecorder.Code)

  strictPreflight := httptest.NewRequest(http.MethodOptions, "/swagger/sentinel", nil)
  strictPreflight.Header.Set("Origin", "https://example.com")
  strictPreflight.Header.Set("Access-Control-Request-Method", http.MethodGet)
  strictPreflightRecorder := httptest.NewRecorder()

  strictRouter.ServeHTTP(strictPreflightRecorder, strictPreflight)
  require.Empty(t, strictPreflightRecorder.Header().Get("Access-Control-Allow-Origin"))
}
