package api

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/jwtauth/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/authproviders"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
	"uuid"
)

// usableProviders is a test double for the provider registry: only the providers in the map can be used.
type usableProviders struct {
	mu        sync.Mutex
	providers map[string]authproviders.Provider
}

func newUsableProviders(providers ...authproviders.Provider) *usableProviders {
	u := &usableProviders{providers: map[string]authproviders.Provider{}}
	for _, p := range providers {
		u.providers[p.Slug] = p
	}
	return u
}

func (u *usableProviders) Resolve(slug string) (authproviders.Provider, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	p, ok := u.providers[slug]
	return p, ok
}

func (u *usableProviders) remove(slug string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.providers, slug)
}

// gatedLoginRouter mounts the login gate in front of handlers that answer "begin" and "callback".
func gatedLoginRouter(resolver LoginProviderResolver) chi.Router {
	s := &Server{}
	WithLoginProviders(resolver)(s)
	r := chi.NewRouter()
	r.Route("/login/{provider}", func(r chi.Router) {
		r.Use(s.LoginProviderContext)
		r.Get("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("begin")) })
		r.Get("/callback", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("callback")) })
	})
	return r
}

func serveGet(router http.Handler, path string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
	return rr
}

func TestLoginProviderContext_UsableProviderPasses(t *testing.T) {
	router := gatedLoginRouter(newUsableProviders(authproviders.Provider{Slug: "company-sso", Type: common.TypeOIDC, Enabled: true, Status: authproviders.StatusOK}))

	begin := serveGet(router, "/login/company-sso")
	callback := serveGet(router, "/login/company-sso/callback")

	assert.Equal(t, http.StatusOK, begin.Code)
	assert.Equal(t, "begin", begin.Body.String())
	assert.Equal(t, http.StatusOK, callback.Code)
	assert.Equal(t, "callback", callback.Body.String())
}

func TestLoginProviderContext_UnknownOrDisabledProviderIsNotFound(t *testing.T) {
	// disabled providers and providers with status ERROR are not resolvable, just like unknown ones
	router := gatedLoginRouter(newUsableProviders(authproviders.Provider{Slug: "google", Type: common.Google, Enabled: true, Status: authproviders.StatusOK}))

	for _, path := range []string{"/login/unknown", "/login/unknown/callback", "/login/GOOGLE", "/login/GOOGLE/callback"} {
		rr := serveGet(router, path)

		assert.Equal(t, http.StatusNotFound, rr.Code, path)
		assert.NotContains(t, rr.Body.String(), "begin", path)
		assert.NotContains(t, rr.Body.String(), "callback", path)
	}
}

func TestLoginProviderContext_DisablingTakesEffectWithoutRestart(t *testing.T) {
	providers := newUsableProviders(authproviders.Provider{Slug: "company-sso", Type: common.TypeOIDC, Enabled: true, Status: authproviders.StatusOK})
	router := gatedLoginRouter(providers)
	require.Equal(t, http.StatusOK, serveGet(router, "/login/company-sso").Code)

	providers.remove("company-sso")

	assert.Equal(t, http.StatusNotFound, serveGet(router, "/login/company-sso").Code)
	assert.Equal(t, http.StatusNotFound, serveGet(router, "/login/company-sso/callback").Code,
		"a login that started before disabling must not complete")
}

// --- creating users after the callback ---

func TestCreateExternalUser_CustomOIDCUserIsCreatedForTheProviderID(t *testing.T) {
	mockUsers := users.NewMockUserService(t)
	s := &Server{users: mockUsers}
	provider := authproviders.Provider{ID: uuid.New(), Slug: "company-sso", Type: common.TypeOIDC, Source: authproviders.SourceDatabase}
	created := &users.User{ID: uuid.New(), Name: "Stan", AccountType: common.TypeOIDC}
	mockUsers.EXPECT().CreateOIDCUser(mock.Anything, provider.ID, "subject-1", "Stan", "https://avatar").Return(created, nil)

	user, err := s.createExternalUser(t.Context(), provider, &auth.UserInformation{Provider: common.TypeOIDC, Ident: "subject-1", Name: "Stan", AvatarURL: "https://avatar"})

	require.NoError(t, err)
	assert.Equal(t, created, user)
}

func TestCreateExternalUser_DeploymentOIDCUserIsCreatedForTheFixedProviderID(t *testing.T) {
	mockUsers := users.NewMockUserService(t)
	s := &Server{users: mockUsers}
	provider := authproviders.Provider{ID: authproviders.DeploymentOIDCProviderID, Slug: "oidc", Type: common.TypeOIDC, Source: authproviders.SourceDeployment}
	created := &users.User{ID: uuid.New(), Name: "Stan", AccountType: common.TypeOIDC}
	mockUsers.EXPECT().CreateOIDCUser(mock.Anything, users.DeploymentOIDCProviderID, "subject-1", "Stan", "").Return(created, nil)

	user, err := s.createExternalUser(t.Context(), provider, &auth.UserInformation{Provider: common.TypeOIDC, Ident: "subject-1", Name: "Stan"})

	require.NoError(t, err)
	assert.Equal(t, created, user)
}

func TestCreateExternalUser_OtherProvidersAreCreatedByAccountType(t *testing.T) {
	for _, accountType := range []common.AccountType{common.Google, common.GitHub, common.Microsoft, common.AzureAd, common.Apple} {
		t.Run(string(accountType), func(t *testing.T) {
			mockUsers := users.NewMockUserService(t)
			s := &Server{users: mockUsers}
			provider := authproviders.Provider{Slug: "provider", Type: accountType, Source: authproviders.SourceDeployment}
			created := &users.User{ID: uuid.New(), Name: "Stan", AccountType: accountType}
			mockUsers.EXPECT().Create(mock.Anything, "ident-1", "Stan", "", accountType).Return(created, nil)

			user, err := s.createExternalUser(t.Context(), provider, &auth.UserInformation{Provider: accountType, Ident: "ident-1", Name: "Stan"})

			require.NoError(t, err)
			assert.Equal(t, created, user)
		})
	}
}

// --- routing ---

// anyMethodRouter answers every method and path with "<text> <method> <request path>".
func anyMethodRouter(text string) chi.Router {
	r := chi.NewRouter()
	r.HandleFunc("/*", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(text + " " + r.Method + " " + r.URL.Path))
	})
	return r
}

// newProviderRouterFixture is the complete api router with a login provider registry and provider admin routes.
func newProviderRouterFixture(t *testing.T, providers LoginProviderResolver) *routerFixture {
	t.Helper()
	f := &routerFixture{
		t:        t,
		jwt:      jwtauth.New("HS256", []byte("router-test-secret"), nil),
		settings: settingsWith(func(e *instancesettings.Effective) {}),
		userDB:   users.NewMockUserDatabase(t),
		boards:   boards.NewMockBoardService(t),
		auth:     auth.NewMockAuth(t),
	}
	f.auth.EXPECT().Verifier().Return(jwtauth.Verifier(f.jwt)).Maybe()
	f.auth.EXPECT().Authenticator().Return(jwtauth.Authenticator(f.jwt)).Maybe()

	f.router = New(
		"/",
		nil,
		f.auth,

		markerRouter("health"),
		markerRouter("feedback"),
		markerRouter("info"),
		markerRouter("users"),
		markerRouter("sessions"),
		markerRouter("swagger"),
		markerRouter("templates"),
		markerRouter("column-templates"),
		markerRouter("recommended-templates"),
		markerRouter("admin-settings"),
		markerRouter("admin-templates"),

		f.boards,
		nil,
		nil,
		users.NewUserService(f.userDB, nil, nil, nil),
		nil,
		nil,
		nil,
		nil,
		nil,
		nil,

		f.settings,

		false,
		true,
		false,
		false,
		100,
		100,

		WithLoginProviders(providers),
		WithAdminProviderRoutes(anyMethodRouter("admin-providers")),
	)
	return f
}

func TestRouter_LoginWithUnknownOrDisabledProviderIsNotFound(t *testing.T) {
	f := newProviderRouterFixture(t, newUsableProviders(authproviders.Provider{Slug: "google", Type: common.Google, Enabled: true, Status: authproviders.StatusOK}))

	for _, path := range []string{"/login/company-sso", "/login/company-sso/callback", "/login/oidc", "/login/oidc/callback"} {
		rr := f.serve(http.MethodGet, path, "")

		assert.Equal(t, http.StatusNotFound, rr.Code, path)
	}
}

func TestRouter_AnonymousLoginIsNotGatedByTheProviderRegistry(t *testing.T) {
	f := newProviderRouterFixture(t, newUsableProviders())

	rr := f.serve(http.MethodPost, "/login/anonymous", "")

	assert.NotEqual(t, http.StatusNotFound, rr.Code)
}

func TestRouter_AdminProviderRoutesAreMountedForAdmins(t *testing.T) {
	requests := []struct {
		method string
		path   string
	}{
		{method: http.MethodGet, path: "/admin/providers"},
		{method: http.MethodPost, path: "/admin/providers"},
		{method: http.MethodPost, path: "/admin/providers/test"},
		{method: http.MethodPut, path: "/admin/providers/google/enabled"},
		{method: http.MethodDelete, path: "/admin/providers/company-sso"},
	}
	for _, req := range requests {
		t.Run(req.method+" "+req.path, func(t *testing.T) {
			f := newProviderRouterFixture(t, newUsableProviders())
			_, adminToken := f.signedIn(common.Google, users.InstanceRoleAdmin)
			_, userToken := f.signedIn(common.Google, users.InstanceRoleUser)

			asAdmin := f.serve(req.method, req.path, adminToken)
			asUser := f.serve(req.method, req.path, userToken)

			assert.Equal(t, http.StatusOK, asAdmin.Code)
			assert.Equal(t, "admin-providers "+req.method+" "+req.path, asAdmin.Body.String())
			assert.Equal(t, http.StatusForbidden, asUser.Code)
		})
	}
}
