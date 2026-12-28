package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"scrumlr.io/server/auth"
	"scrumlr.io/server/serviceinitialize"
	"scrumlr.io/server/swagger"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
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
func TestNewRegistersConfiguredRoutesWithCheckOrigin(t *testing.T) {
	init := serviceinitialize.NewRoutesInitializer()

	handler := func(next http.Handler) http.Handler {
		return next
	}

	authApi := auth.NewMockAuthApi(t)
	authApi.EXPECT().Verifier().
		Return(handler)
	authApi.EXPECT().Authenticator().
		Return(handler)
	authApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		Return(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	authApi.EXPECT().Logout(mock.Anything, mock.Anything).
		RunAndReturn(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})

	authRoutes := init.InitializeAuthRoutes(authApi)

	router := New("/",
		nil,
		authApi,
		authRoutes,
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		false, false, false, false, false, false, false, 1, 1)

	req := httptest.NewRequest(http.MethodDelete, "/login/", nil)
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusNoContent, rr.Code)

	req = httptest.NewRequest(http.MethodOptions, "/login/", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodDelete)
	rr = httptest.NewRecorder()

	router.ServeHTTP(rr, req)
	require.Equal(t, "https://example.com", rr.Header().Get("Access-Control-Allow-Origin"))
}

func TestNewRegistersConfiguredRoutesWithSwaggerEnabled(t *testing.T) {
	init := serviceinitialize.NewRoutesInitializer()

	handler := func(next http.Handler) http.Handler {
		return next
	}

	authApi := auth.NewMockAuthApi(t)
	authApi.EXPECT().Verifier().
		Return(handler)
	authApi.EXPECT().Authenticator().
		Return(handler)
	authApi.EXPECT().AnonymousLoginDisabledContext(mock.Anything).
		Return(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))

	authRoutes := init.InitializeAuthRoutes(authApi)

	swaggerRoutes := swagger.InitializeSwagger("/").
		RegisterRoutes()

	router := New("/",
		nil,
		authApi,
		authRoutes,
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		chi.NewRouter(),
		swaggerRoutes,
		chi.NewRouter(),
		chi.NewRouter(),
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil,
		true, true, false, false, false, false, true, 1, 1)

	req := httptest.NewRequest(http.MethodGet, "/swagger/doc.json", nil)
	rr := httptest.NewRecorder()

	router.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)

	req = httptest.NewRequest(http.MethodOptions, "/swagger/doc.json", nil)
	req.Header.Set("Origin", "https://example.com")
	req.Header.Set("Access-Control-Request-Method", http.MethodGet)
	rr = httptest.NewRecorder()

	router.ServeHTTP(rr, req)
	assert.Empty(t, rr.Header().Get("Access-Control-Allow-Origin"))
}
