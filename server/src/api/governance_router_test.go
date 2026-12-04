package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/jwtauth/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
	"uuid"
)

// routerFixture is a complete api router with real authentication middlewares, stub sub-routers and a user database.
type routerFixture struct {
	t        *testing.T
	router   chi.Router
	jwt      *jwtauth.JWTAuth
	settings *staticSettings
	userDB   *users.MockUserDatabase
	boards   *boards.MockBoardService
	auth     *auth.MockAuth
}

// markerRouter answers every GET on "/" with the given text, every other path with "<text>:<path>".
func markerRouter(text string) chi.Router {
	r := chi.NewRouter()
	r.Get("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(text)) })
	r.Get("/*", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(text + ":" + r.URL.Path)) })
	return r
}

func newRouterFixture(t *testing.T, change func(e *instancesettings.Effective)) *routerFixture {
	t.Helper()
	f := &routerFixture{
		t:        t,
		jwt:      jwtauth.New("HS256", []byte("router-test-secret"), nil),
		settings: settingsWith(change),
		userDB:   users.NewMockUserDatabase(t),
		boards:   boards.NewMockBoardService(t),
		auth:     auth.NewMockAuth(t),
	}
	f.auth.EXPECT().Verifier().Return(jwtauth.Verifier(f.jwt)).Maybe()
	f.auth.EXPECT().Authenticator().Return(jwtauth.Authenticator(f.jwt)).Maybe()

	// board templates: the user facing template router, which interprets every sub path as a template id
	templateRoutes := chi.NewRouter()
	templateRoutes.Get("/", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("own-templates")) })
	templateRoutes.Get("/{id}", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("template:" + chi.URLParam(r, "id")))
	})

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
		templateRoutes,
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
	)
	return f
}

// signedIn registers a user in the user database and returns its bearer token.
func (f *routerFixture) signedIn(accountType common.AccountType, role users.InstanceRole) (uuid.UUID, string) {
	f.t.Helper()
	userID := uuid.New()
	f.userDB.EXPECT().GetUser(mock.Anything, userID).
		Return(users.DatabaseUser{ID: userID, Name: "Someone", AccountType: accountType, InstanceRole: role}, nil).Maybe()

	_, token, err := f.jwt.Encode(map[string]any{"id": userID.String()})
	require.NoError(f.t, err)
	return userID, token
}

func (f *routerFixture) serve(method, path, token string) *httptest.ResponseRecorder {
	f.t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "BEARER "+token)
	}
	rr := httptest.NewRecorder()
	f.router.ServeHTTP(rr, req)
	return rr
}

func TestRouter_RecommendedTemplatesAvailableForAnonymousWhenCustomTemplatesDisabled(t *testing.T) {
	f := newRouterFixture(t, func(e *instancesettings.Effective) { e.AnonymousCustomTemplatesEnabled = false })
	_, token := f.signedIn(common.Anonymous, users.InstanceRoleUser)

	rr := f.serve(http.MethodGet, "/templates/recommended", token)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "recommended-templates", rr.Body.String(), "recommended must not be interpreted as a template id")
}

func TestRouter_RecommendedTemplatesRequireSignIn(t *testing.T) {
	f := newRouterFixture(t, func(e *instancesettings.Effective) {})

	rr := f.serve(http.MethodGet, "/templates/recommended", "")

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
}

func TestRouter_CustomTemplatesStayForbiddenForAnonymousWhenDisabled(t *testing.T) {
	f := newRouterFixture(t, func(e *instancesettings.Effective) { e.AnonymousCustomTemplatesEnabled = false })
	_, token := f.signedIn(common.Anonymous, users.InstanceRoleUser)

	for _, path := range []string{"/templates", "/templates/" + uuid.New().String()} {
		rr := f.serve(http.MethodGet, path, token)
		assert.Equal(t, http.StatusForbidden, rr.Code, path)
	}
}

func TestRouter_TemplateIDRoutesStillReachable(t *testing.T) {
	f := newRouterFixture(t, func(e *instancesettings.Effective) {})
	_, token := f.signedIn(common.Google, users.InstanceRoleUser)
	templateID := uuid.New().String()

	rr := f.serve(http.MethodGet, "/templates/"+templateID, token)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.Equal(t, "template:"+templateID, rr.Body.String())
}

func TestRouter_AdminRoutesRequireInstanceAdmin(t *testing.T) {
	paths := map[string]string{
		"/admin/settings":  "admin-settings",
		"/admin/templates": "admin-templates",
		"/admin/providers": "",
	}

	callers := []struct {
		name           string
		signedIn       bool
		accountType    common.AccountType
		role           users.InstanceRole
		expectedStatus int
	}{
		{name: "not signed in", signedIn: false, expectedStatus: http.StatusUnauthorized},
		{name: "anonymous user", signedIn: true, accountType: common.Anonymous, role: users.InstanceRoleUser, expectedStatus: http.StatusForbidden},
		{name: "user", signedIn: true, accountType: common.Google, role: users.InstanceRoleUser, expectedStatus: http.StatusForbidden},
		{name: "admin", signedIn: true, accountType: common.Google, role: users.InstanceRoleAdmin, expectedStatus: http.StatusOK},
	}

	for path, marker := range paths {
		for _, caller := range callers {
			t.Run(caller.name+" "+path, func(t *testing.T) {
				f := newRouterFixture(t, func(e *instancesettings.Effective) {})
				f.auth.EXPECT().Exists(mock.Anything).Return(false).Maybe()
				token := ""
				if caller.signedIn {
					_, token = f.signedIn(caller.accountType, caller.role)
				}

				rr := f.serve(http.MethodGet, path, token)

				assert.Equal(t, caller.expectedStatus, rr.Code)
				if caller.expectedStatus == http.StatusOK && marker != "" {
					assert.Equal(t, marker, rr.Body.String())
				}
				if caller.expectedStatus != http.StatusOK && marker != "" {
					assert.NotEqual(t, marker, rr.Body.String())
				}
			})
		}
	}
}

func TestRouter_BoardHistoryForbiddenForAnonymousWhenDisabled(t *testing.T) {
	f := newRouterFixture(t, func(e *instancesettings.Effective) { e.AnonymousHistoryEnabled = false })
	_, token := f.signedIn(common.Anonymous, users.InstanceRoleUser)

	// the board service has no expectations: the boards must not be loaded
	rr := f.serve(http.MethodGet, "/boards", token)

	assert.Equal(t, http.StatusForbidden, rr.Code)
	assert.Equal(t, "ANONYMOUS_HISTORY_DISABLED", decodeBody(t, rr)["code"])
}

func TestRouter_BoardHistoryAvailableForSignedInUserWhenAnonymousHistoryDisabled(t *testing.T) {
	f := newRouterFixture(t, func(e *instancesettings.Effective) { e.AnonymousHistoryEnabled = false })
	userID, token := f.signedIn(common.Google, users.InstanceRoleUser)
	f.boards.EXPECT().GetBoards(mock.Anything, userID).Return([]uuid.UUID{}, nil)
	f.boards.EXPECT().BoardOverview(mock.Anything, mock.Anything, userID).Return([]*boards.BoardOverview{}, nil).Maybe()

	rr := f.serve(http.MethodGet, "/boards", token)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestRouter_AnonymousLoginFollowsCurrentSetting(t *testing.T) {
	f := newRouterFixture(t, func(e *instancesettings.Effective) { e.AnonymousLoginEnabled = false })

	rr := f.serve(http.MethodPost, "/login/anonymous", "")

	assert.Equal(t, http.StatusForbidden, rr.Code)
}

// --- GET /admin/providers ---

type adminProvidersResponse struct {
	CustomProvidersAvailable bool             `json:"customProvidersAvailable"`
	Providers                []map[string]any `json:"providers"`
}

func TestGetAdminProviders_ListsConfiguredDeploymentProviders(t *testing.T) {
	userID := uuid.New()
	mockAuth := auth.NewMockAuth(t)
	configured := map[common.AccountType]bool{common.Google: true, common.AzureAd: true, common.TypeOIDC: true}
	mockAuth.EXPECT().Exists(mock.Anything).RunAndReturn(func(accountType common.AccountType) bool {
		return configured[accountType]
	}).Maybe()
	mockUsers := users.NewMockUserService(t)
	mockUsers.EXPECT().Get(mock.Anything, userID).Return(&users.User{ID: userID, AccountType: common.AzureAd, InstanceRole: users.InstanceRoleAdmin}, nil).Maybe()
	server := &Server{auth: mockAuth, users: mockUsers, settings: newStaticSettings(instancesettings.Defaults())}

	req := httptest.NewRequest(http.MethodGet, "/admin/providers", nil)
	req = req.WithContext(context.WithValue(req.Context(), identifiers.UserIdentifier, userID))
	rr := httptest.NewRecorder()
	server.getAdminProviders(rr, req)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	var response adminProvidersResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &response))

	assert.False(t, response.CustomProvidersAvailable)
	expected := []map[string]any{
		{"id": "google", "type": "GOOGLE", "displayName": nil, "source": "DEPLOYMENT", "enabled": true, "status": "OK", "current": false},
		{"id": "azure_ad", "type": "AZURE_AD", "displayName": nil, "source": "DEPLOYMENT", "enabled": true, "status": "OK", "current": true},
		{"id": "oidc", "type": "OIDC", "displayName": nil, "source": "DEPLOYMENT", "enabled": true, "status": "OK", "current": false},
	}
	assert.Equal(t, expected, response.Providers)
	assert.NotContains(t, rr.Body.String(), "clientSecret")
}

func TestGetAdminProviders_NoConfiguredProvidersReturnsEmptyList(t *testing.T) {
	userID := uuid.New()
	mockAuth := auth.NewMockAuth(t)
	mockAuth.EXPECT().Exists(mock.Anything).Return(false).Maybe()
	mockUsers := users.NewMockUserService(t)
	mockUsers.EXPECT().Get(mock.Anything, userID).Return(&users.User{ID: userID, AccountType: common.Google, InstanceRole: users.InstanceRoleAdmin}, nil).Maybe()
	server := &Server{auth: mockAuth, users: mockUsers, settings: newStaticSettings(instancesettings.Defaults())}

	req := httptest.NewRequest(http.MethodGet, "/admin/providers", nil)
	req = req.WithContext(context.WithValue(req.Context(), identifiers.UserIdentifier, userID))
	rr := httptest.NewRecorder()
	server.getAdminProviders(rr, req)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	body := decodeBody(t, rr)
	assert.Equal(t, []any{}, body["providers"], "providers must be an empty list, not null")
}

func TestGetAdminProviders_ContainsConfiguredRedirectURIBase(t *testing.T) {
	userID := uuid.New()
	mockAuth := auth.NewMockAuth(t)
	mockAuth.EXPECT().Exists(mock.Anything).Return(false).Maybe()
	mockUsers := users.NewMockUserService(t)
	mockUsers.EXPECT().Get(mock.Anything, userID).Return(&users.User{ID: userID, AccountType: common.Google, InstanceRole: users.InstanceRoleAdmin}, nil)
	server := &Server{auth: mockAuth, users: mockUsers, settings: newStaticSettings(instancesettings.Defaults())}
	WithLoginRedirectURIBase("https://scrumlr.example.com/api/login/")(server)

	req := httptest.NewRequest(http.MethodGet, "/admin/providers", nil)
	req = req.WithContext(context.WithValue(req.Context(), identifiers.UserIdentifier, userID))
	rr := httptest.NewRecorder()
	server.getAdminProviders(rr, req)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.Equal(t, "https://scrumlr.example.com/api/login/", decodeBody(t, rr)["redirectUriBase"])
}
