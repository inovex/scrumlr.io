package authproviders

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
)

const apiSecret = "api-test-secret-value"

// apiFixture serves the provider router like it is mounted at /admin/providers, for a signed-in admin.
type apiFixture struct {
	*serviceFixture
	router chi.Router
	actor  uuid.UUID
}

func newAPIFixture(t *testing.T, opts fixtureOptions, actorType common.AccountType) *apiFixture {
	t.Helper()
	f := &apiFixture{serviceFixture: newServiceFixture(t, opts)}
	f.actor = f.users.admin(actorType)
	f.router = NewRouter(NewAPI(f.service))
	return f
}

func (f *apiFixture) serve(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	req = req.WithContext(context.WithValue(req.Context(), identifiers.UserIdentifier, f.actor))
	rr := httptest.NewRecorder()
	f.router.ServeHTTP(rr, req)
	return rr
}

func decodeJSON(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body), rr.Body.String())
	return body
}

func requireErrorBody(t *testing.T, rr *httptest.ResponseRecorder, status int, code ErrorCode) {
	t.Helper()
	require.Equal(t, status, rr.Code, rr.Body.String())
	body := decodeJSON(t, rr)
	assert.Equal(t, string(code), body["code"])
	assert.NotEmpty(t, body["status"])
	assert.NotEmpty(t, body["error"])
}

func createBody(slug, discoveryURL string) string {
	body, _ := json.Marshal(map[string]any{
		"id":           slug,
		"displayName":  "Company SSO",
		"discoveryUrl": discoveryURL,
		"clientId":     "scrumlr",
		"clientSecret": apiSecret,
	})
	return string(body)
}

// --- GET / ---

func TestAPI_GetProvidersMatchesContract(t *testing.T) {
	f := newAPIFixture(t, fixtureOptions{deployment: deployment(common.Google)}, common.Google)
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", false)
	f.reconcile(t)

	rr := f.serve(t, http.MethodGet, "/", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	body := decodeJSON(t, rr)
	assert.Equal(t, true, body["customProvidersAvailable"])
	assert.Equal(t, testRedirectURIBase, body["redirectUriBase"])
	providers, ok := body["providers"].([]any)
	require.True(t, ok)
	require.Len(t, providers, 2)
	assert.Equal(t, map[string]any{
		"id": "google", "type": "GOOGLE", "displayName": nil, "source": "DEPLOYMENT", "enabled": true, "status": "OK", "current": true,
	}, providers[0])
	custom := providers[1].(map[string]any)
	assert.Equal(t, "company-sso", custom["id"])
	assert.Equal(t, "OIDC", custom["type"])
	assert.Equal(t, "Provider company-sso", custom["displayName"])
	assert.Equal(t, "DATABASE", custom["source"])
	assert.Equal(t, false, custom["enabled"])
	assert.Equal(t, false, custom["current"])
	assert.Equal(t, "https://sso.example.com/.well-known/openid-configuration", custom["discoveryUrl"])
	assert.Equal(t, "client-company-sso", custom["clientId"])
	assert.Equal(t, true, custom["hasClientSecret"])
	assert.NotContains(t, custom, "clientSecret")
}

func TestAPI_GetProvidersWithoutProvidersIsAnEmptyList(t *testing.T) {
	f := newAPIFixture(t, fixtureOptions{noCipher: true}, common.Google)

	rr := f.serve(t, http.MethodGet, "/", "")

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	body := decodeJSON(t, rr)
	assert.Equal(t, []any{}, body["providers"])
	assert.Equal(t, false, body["customProvidersAvailable"])
}

// --- PUT /{id}/enabled ---

func TestAPI_SetEnabledRespondsWithProvider(t *testing.T) {
	f := newAPIFixture(t, fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true}, common.GitHub)

	rr := f.serve(t, http.MethodPut, "/google/enabled", `{"enabled": false}`)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	body := decodeJSON(t, rr)
	assert.Equal(t, "google", body["id"])
	assert.Equal(t, false, body["enabled"])
}

func TestAPI_SetEnabledErrors(t *testing.T) {
	tests := []struct {
		name      string
		opts      fixtureOptions
		actorType common.AccountType
		path      string
		body      string
		status    int
		code      ErrorCode
	}{
		{name: "unknown provider", opts: fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true}, actorType: common.Google,
			path: "/unknown/enabled", body: `{"enabled": false}`, status: http.StatusNotFound},
		{name: "malformed body", opts: fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true}, actorType: common.Google,
			path: "/google/enabled", body: `{"enabled":`, status: http.StatusBadRequest},
		{name: "missing enabled", opts: fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true}, actorType: common.Google,
			path: "/google/enabled", body: `{}`, status: http.StatusBadRequest},
		{name: "last login method", opts: fixtureOptions{deployment: deployment(common.Google)}, actorType: common.Microsoft,
			path: "/google/enabled", body: `{"enabled": false}`, status: http.StatusUnprocessableEntity, code: CodeNoLoginMethod},
		{name: "own provider", opts: fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true}, actorType: common.Google,
			path: "/google/enabled", body: `{"enabled": false}`, status: http.StatusUnprocessableEntity, code: CodeSelfLockout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAPIFixture(t, tt.opts, tt.actorType)

			rr := f.serve(t, http.MethodPut, tt.path, tt.body)

			require.Equal(t, tt.status, rr.Code, rr.Body.String())
			if tt.code != "" {
				requireErrorBody(t, rr, tt.status, tt.code)
			}
		})
	}
}

// --- POST / ---

func TestAPI_CreateProviderRespondsCreated(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	f := newAPIFixture(t, fixtureOptions{}, common.Google)

	rr := f.serve(t, http.MethodPost, "/", createBody("company-sso", discoveryURL))

	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	body := decodeJSON(t, rr)
	assert.Equal(t, "company-sso", body["id"])
	assert.Equal(t, "OIDC", body["type"])
	assert.Equal(t, "Company SSO", body["displayName"])
	assert.Equal(t, "DATABASE", body["source"])
	assert.Equal(t, false, body["enabled"])
	assert.Equal(t, true, body["hasClientSecret"])
	_, stored := f.db.get("company-sso")
	assert.True(t, stored)
}

func TestAPI_CreateProviderErrors(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	failingURL := newFailingDiscoveryServer(t, http.StatusInternalServerError)
	tests := []struct {
		name   string
		opts   fixtureOptions
		body   string
		status int
		code   ErrorCode
	}{
		{name: "malformed body", body: `{"id":`, status: http.StatusBadRequest},
		{name: "invalid id", body: createBody("Company SSO", discoveryURL), status: http.StatusBadRequest, code: CodeProviderIDInvalid},
		{name: "reserved id", body: createBody("oidc", discoveryURL), status: http.StatusConflict, code: CodeProviderIDReserved},
		{name: "taken id", body: createBody("taken", discoveryURL), status: http.StatusConflict, code: CodeProviderIDTaken},
		{name: "failed discovery", body: createBody("company-sso", failingURL), status: http.StatusUnprocessableEntity, code: CodeDiscoveryFailed},
		{name: "no encryption key", opts: fixtureOptions{noCipher: true}, body: createBody("company-sso", discoveryURL), status: http.StatusConflict, code: CodeCustomProvidersUnavailable},
		{name: "no callback host", opts: fixtureOptions{noRedirectBase: true}, body: createBody("company-sso", discoveryURL), status: http.StatusConflict, code: CodeCustomProvidersUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAPIFixture(t, tt.opts, common.Google)
			if f.cipher != nil {
				storedCustomProvider(t, f.db, f.cipher, "taken", "https://taken.example/.well-known/openid-configuration", false)
				f.reconcile(t)
			}

			rr := f.serve(t, http.MethodPost, "/", tt.body)

			require.Equal(t, tt.status, rr.Code, rr.Body.String())
			if tt.code != "" {
				requireErrorBody(t, rr, tt.status, tt.code)
			}
		})
	}
}

// --- DELETE /{id} ---

func TestAPI_DeleteProviderRespondsNoContent(t *testing.T) {
	f := newAPIFixture(t, fixtureOptions{anonymousLoginOn: true}, common.Google)
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)

	rr := f.serve(t, http.MethodDelete, "/company-sso", "")

	assert.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())
	_, stored := f.db.get("company-sso")
	assert.False(t, stored)
}

func TestAPI_DeleteProviderErrors(t *testing.T) {
	tests := []struct {
		name      string
		opts      fixtureOptions
		actorType common.AccountType
		ownCustom bool
		path      string
		status    int
		code      ErrorCode
	}{
		{name: "unknown provider", opts: fixtureOptions{anonymousLoginOn: true}, actorType: common.Google, path: "/unknown", status: http.StatusNotFound},
		{name: "deployment provider", opts: fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true}, actorType: common.GitHub,
			path: "/google", status: http.StatusConflict, code: CodeManagedByDeployment},
		{name: "last login method", opts: fixtureOptions{}, actorType: common.Microsoft, path: "/company-sso", status: http.StatusUnprocessableEntity, code: CodeNoLoginMethod},
		{name: "own provider", opts: fixtureOptions{anonymousLoginOn: true}, ownCustom: true, path: "/company-sso", status: http.StatusUnprocessableEntity, code: CodeSelfLockout},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newAPIFixture(t, tt.opts, tt.actorType)
			stored := storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
			f.reconcile(t)
			if tt.ownCustom {
				f.actor = f.users.oidcAdmin(stored.ID)
			}

			rr := f.serve(t, http.MethodDelete, tt.path, "")

			require.Equal(t, tt.status, rr.Code, rr.Body.String())
			if tt.code != "" {
				requireErrorBody(t, rr, tt.status, tt.code)
			}
		})
	}
}

// --- POST /test ---

func TestAPI_TestProvider(t *testing.T) {
	server, discoveryURL := newDiscoveryServer(t)
	failingURL := newFailingDiscoveryServer(t, http.StatusInternalServerError)
	f := newAPIFixture(t, fixtureOptions{}, common.Google)

	ok := f.serve(t, http.MethodPost, "/test", `{"discoveryUrl": "`+discoveryURL+`"}`)
	require.Equal(t, http.StatusOK, ok.Code, ok.Body.String())
	assert.Equal(t, map[string]any{"ok": true, "issuer": server.URL}, decodeJSON(t, ok))

	failed := f.serve(t, http.MethodPost, "/test", `{"discoveryUrl": "`+failingURL+`"}`)
	require.Equal(t, http.StatusOK, failed.Code, failed.Body.String())
	body := decodeJSON(t, failed)
	assert.Equal(t, false, body["ok"])
	assert.NotEmpty(t, body["error"])
	assert.NotContains(t, body, "issuer")
}

func TestAPI_TestProviderRejectsMissingURL(t *testing.T) {
	f := newAPIFixture(t, fixtureOptions{}, common.Google)

	for _, body := range []string{`{}`, `{"discoveryUrl": ""}`, `{"discoveryUrl":`} {
		rr := f.serve(t, http.MethodPost, "/test", body)

		assert.Equal(t, http.StatusBadRequest, rr.Code, body)
	}
}

func TestAPI_RouteNamedTestIsNotADeletableProvider(t *testing.T) {
	f := newAPIFixture(t, fixtureOptions{anonymousLoginOn: true}, common.Google)

	rr := f.serve(t, http.MethodDelete, "/test", "")

	assert.Equal(t, http.StatusNotFound, rr.Code)
}

// --- secrets ---

func TestAPI_ClientSecretNeverLeavesTheServer(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	f := newAPIFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true}, common.Google)

	responses := []*httptest.ResponseRecorder{
		f.serve(t, http.MethodPost, "/", createBody("company-sso", discoveryURL)),
		f.serve(t, http.MethodPost, "/", createBody("company-sso", discoveryURL)),
		f.serve(t, http.MethodPost, "/", createBody("oidc", discoveryURL)),
		f.serve(t, http.MethodGet, "/", ""),
		f.serve(t, http.MethodPut, "/company-sso/enabled", `{"enabled": true}`),
		f.serve(t, http.MethodGet, "/", ""),
		f.serve(t, http.MethodPut, "/company-sso/enabled", `{"enabled": false}`),
		f.serve(t, http.MethodPost, "/test", `{"discoveryUrl": "`+discoveryURL+`"}`),
		f.serve(t, http.MethodDelete, "/company-sso", ""),
		f.serve(t, http.MethodGet, "/", ""),
	}

	stored := f.db.creates()
	require.Positive(t, stored, "the scenario must have stored a provider")
	for i, rr := range responses {
		body := rr.Body.String()
		assert.NotContains(t, body, apiSecret, "response %d", i)
		assert.NotContains(t, body, base64.StdEncoding.EncodeToString([]byte(apiSecret)), "response %d", i)
		assert.NotContains(t, body, "clientSecret\"", "response %d", i)
		assert.NotContains(t, body, "clientSecretEnc", "response %d", i)
	}
}
