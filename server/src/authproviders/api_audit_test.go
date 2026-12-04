package authproviders

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
)

// newAuditedAPIFixture serves the provider router with an audit writer.
func newAuditedAPIFixture(t *testing.T, opts fixtureOptions, actorType common.AccountType, writer auditlog.Writer) *apiFixture {
	t.Helper()
	f := newAPIFixture(t, opts, actorType)
	f.router = NewRouter(NewAPI(f.service, WithAuditWriter(writer)))
	return f
}

// recordProviderWrites collects every entry written to the mock writer.
func recordProviderWrites(writer *auditlog.MockWriter, err error) *[]auditlog.Entry {
	var entries []auditlog.Entry
	writer.EXPECT().Write(mock.Anything, mock.Anything).
		Run(func(_ context.Context, entry auditlog.Entry) { entries = append(entries, entry) }).
		Return(uuid.New(), err)
	return &entries
}

func requireSingleEntry(t *testing.T, entries []auditlog.Entry) auditlog.Entry {
	t.Helper()
	require.Len(t, entries, 1)
	return entries[0]
}

func (f *apiFixture) requireAdminActor(t *testing.T, entry auditlog.Entry) {
	t.Helper()
	assert.Equal(t, auditlog.ActorTypeAdmin, entry.Actor.Type)
	require.NotNil(t, entry.Actor.ID)
	assert.Equal(t, f.actor, *entry.Actor.ID)
}

func TestAPI_CreateProviderIsRecordedWithSlugAndTypeOnly(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	writer := auditlog.NewMockWriter(t)
	entries := recordProviderWrites(writer, nil)
	f := newAuditedAPIFixture(t, fixtureOptions{}, common.Google, writer)

	rr := f.serve(t, http.MethodPost, "/", createBody("company-sso", discoveryURL))

	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	entry := requireSingleEntry(t, *entries)
	assert.Equal(t, auditlog.ActionProviderCreated, entry.Action)
	f.requireAdminActor(t, entry)
	stored, ok := f.db.get("company-sso")
	require.True(t, ok)
	require.NotNil(t, entry.Target)
	assert.Equal(t, auditlog.TargetTypeProvider, entry.Target.Type)
	assert.Equal(t, stored.ID.String(), entry.Target.ID, "custom providers are identified by their UUID")
	assert.Equal(t, auditlog.ProviderDetails{Slug: "company-sso", Type: "OIDC"}, entry.Details)
}

func TestAPI_ProviderAuditEntriesNeverContainSecretsOrClientIds(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	writer := auditlog.NewMockWriter(t)
	entries := recordProviderWrites(writer, nil)
	f := newAuditedAPIFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true}, common.Google, writer)

	require.Equal(t, http.StatusCreated, f.serve(t, http.MethodPost, "/", createBody("company-sso", discoveryURL)).Code)
	require.Equal(t, http.StatusOK, f.serve(t, http.MethodPut, "/company-sso/enabled", `{"enabled": true}`).Code)
	require.Equal(t, http.StatusOK, f.serve(t, http.MethodPut, "/company-sso/enabled", `{"enabled": false}`).Code)
	require.Equal(t, http.StatusNoContent, f.serve(t, http.MethodDelete, "/company-sso", "").Code)

	require.Len(t, *entries, 4)
	for _, entry := range *entries {
		serialized, err := json.Marshal(entry.Details)
		require.NoError(t, err)
		for _, forbidden := range []string{apiSecret, "scrumlr", "clientId", "clientSecret", discoveryURL, "Company SSO"} {
			assert.NotContains(t, string(serialized), forbidden, "%s details", entry.Action)
		}
	}
}

func TestAPI_DeleteProviderIsRecordedWithItsId(t *testing.T) {
	writer := auditlog.NewMockWriter(t)
	entries := recordProviderWrites(writer, nil)
	f := newAuditedAPIFixture(t, fixtureOptions{anonymousLoginOn: true}, common.Google, writer)
	stored := storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)

	rr := f.serve(t, http.MethodDelete, "/company-sso", "")

	require.Equal(t, http.StatusNoContent, rr.Code, rr.Body.String())
	entry := requireSingleEntry(t, *entries)
	assert.Equal(t, auditlog.ActionProviderDeleted, entry.Action)
	f.requireAdminActor(t, entry)
	require.NotNil(t, entry.Target)
	assert.Equal(t, auditlog.TargetTypeProvider, entry.Target.Type)
	assert.Equal(t, stored.ID.String(), entry.Target.ID)
	assert.Equal(t, auditlog.ProviderDetails{Slug: "company-sso", Type: "OIDC"}, entry.Details)
}

func TestAPI_EnablingCustomProviderIsRecordedWithItsId(t *testing.T) {
	writer := auditlog.NewMockWriter(t)
	entries := recordProviderWrites(writer, nil)
	f := newAuditedAPIFixture(t, fixtureOptions{anonymousLoginOn: true}, common.Google, writer)
	stored := storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", false)
	f.reconcile(t)

	rr := f.serve(t, http.MethodPut, "/company-sso/enabled", `{"enabled": true}`)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	entry := requireSingleEntry(t, *entries)
	assert.Equal(t, auditlog.ActionProviderEnabled, entry.Action)
	f.requireAdminActor(t, entry)
	require.NotNil(t, entry.Target)
	assert.Equal(t, auditlog.TargetTypeProvider, entry.Target.Type)
	assert.Equal(t, stored.ID.String(), entry.Target.ID)
	assert.Equal(t, auditlog.ProviderToggleDetails{Slug: "company-sso"}, entry.Details)
}

func TestAPI_DisablingDeploymentProviderIsRecordedWithItsSlug(t *testing.T) {
	writer := auditlog.NewMockWriter(t)
	entries := recordProviderWrites(writer, nil)
	f := newAuditedAPIFixture(t, fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true}, common.GitHub, writer)

	rr := f.serve(t, http.MethodPut, "/google/enabled", `{"enabled": false}`)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	entry := requireSingleEntry(t, *entries)
	assert.Equal(t, auditlog.ActionProviderDisabled, entry.Action)
	f.requireAdminActor(t, entry)
	require.NotNil(t, entry.Target)
	assert.Equal(t, auditlog.TargetTypeProvider, entry.Target.Type)
	assert.Equal(t, "google", entry.Target.ID, "providers of the deployment have no UUID")
	assert.Equal(t, auditlog.ProviderToggleDetails{Slug: "google"}, entry.Details)
}

func TestAPI_RejectedProviderChangesAreNotRecorded(t *testing.T) {
	tests := []struct {
		name      string
		opts      fixtureOptions
		actorType common.AccountType
		method    string
		path      string
		body      func(t *testing.T) string
		status    int
	}{
		{name: "create with failing discovery", opts: fixtureOptions{}, actorType: common.Google, method: http.MethodPost, path: "/",
			body: func(t *testing.T) string {
				return createBody("company-sso", newFailingDiscoveryServer(t, http.StatusNotFound))
			},
			status: http.StatusUnprocessableEntity},
		{name: "create with reserved id", opts: fixtureOptions{}, actorType: common.Google, method: http.MethodPost, path: "/",
			body: func(t *testing.T) string { return createBody("google", "https://sso.example.com") }, status: http.StatusConflict},
		{name: "disable the last login method", opts: fixtureOptions{deployment: deployment(common.Google)}, actorType: common.Microsoft,
			method: http.MethodPut, path: "/google/enabled", body: func(*testing.T) string { return `{"enabled": false}` }, status: http.StatusUnprocessableEntity},
		{name: "disable own provider", opts: fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true}, actorType: common.Google,
			method: http.MethodPut, path: "/google/enabled", body: func(*testing.T) string { return `{"enabled": false}` }, status: http.StatusUnprocessableEntity},
		{name: "delete deployment provider", opts: fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true}, actorType: common.GitHub,
			method: http.MethodDelete, path: "/google", body: func(*testing.T) string { return "" }, status: http.StatusConflict},
		{name: "delete unknown provider", opts: fixtureOptions{anonymousLoginOn: true}, actorType: common.Google,
			method: http.MethodDelete, path: "/unknown", body: func(*testing.T) string { return "" }, status: http.StatusNotFound},
		{name: "test a discovery url", opts: fixtureOptions{anonymousLoginOn: true}, actorType: common.Google,
			method: http.MethodPost, path: "/test", body: func(t *testing.T) string {
				_, discoveryURL := newDiscoveryServer(t)
				return `{"discoveryUrl": "` + discoveryURL + `"}`
			}, status: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// the writer mock has no expectations: recording anything fails the test
			writer := auditlog.NewMockWriter(t)
			f := newAuditedAPIFixture(t, tt.opts, tt.actorType, writer)

			rr := f.serve(t, tt.method, tt.path, tt.body(t))

			assert.Equal(t, tt.status, rr.Code, rr.Body.String())
		})
	}
}

func TestAPI_ProviderChangeSucceedsWhenRecordingFails(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	writer := auditlog.NewMockWriter(t)
	entries := recordProviderWrites(writer, errors.New("connection lost"))
	f := newAuditedAPIFixture(t, fixtureOptions{}, common.Google, writer)

	rr := f.serve(t, http.MethodPost, "/", createBody("company-sso", discoveryURL))

	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	_, stored := f.db.get("company-sso")
	assert.True(t, stored)
	assert.Len(t, *entries, 1)
}
