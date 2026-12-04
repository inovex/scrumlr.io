package authproviders

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
)

func validCreateRequest(slug, discoveryURL string) CreateRequest {
	return CreateRequest{
		ID:           slug,
		DisplayName:  "Company SSO",
		DiscoveryURL: discoveryURL,
		ClientID:     "scrumlr",
		ClientSecret: "very-secret-value",
	}
}

// --- overview ---

func TestOverview_ListsDeploymentAndCustomProviders(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google, common.TypeOIDC)})
	stored := storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", false)
	f.reconcile(t)
	actor := f.users.admin(common.Google)

	overview, err := f.service.Overview(t.Context(), actor)

	require.NoError(t, err)
	assert.True(t, overview.CustomProvidersAvailable)
	assert.Equal(t, testRedirectURIBase, overview.RedirectURIBase)
	require.Len(t, overview.Providers, 3)

	google := overview.Providers[0]
	assert.Equal(t, AdminProvider{ID: "google", Type: common.Google, Source: SourceDeployment, Enabled: true, Status: StatusOK, Current: true}, google)

	oidc := overview.Providers[1]
	assert.Equal(t, "oidc", oidc.ID)
	assert.False(t, oidc.Current)
	assert.Nil(t, oidc.HasClientSecret, "deployment providers do not expose client details")
	assert.Empty(t, oidc.ClientID)

	custom := overview.Providers[2]
	assert.Equal(t, "company-sso", custom.ID)
	assert.Equal(t, common.TypeOIDC, custom.Type)
	assert.Equal(t, SourceDatabase, custom.Source)
	require.NotNil(t, custom.DisplayName)
	assert.Equal(t, stored.DisplayName, *custom.DisplayName)
	assert.False(t, custom.Enabled)
	assert.Equal(t, stored.DiscoveryURL, custom.DiscoveryURL)
	assert.Equal(t, stored.ClientID, custom.ClientID)
	require.NotNil(t, custom.HasClientSecret)
	assert.True(t, *custom.HasClientSecret)
	assert.False(t, custom.Current)
}

func TestOverview_CurrentOfOIDCAdminFollowsTheProviderID(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.TypeOIDC)})
	stored := storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)

	tests := []struct {
		name       string
		providerID uuid.UUID
		current    string
	}{
		{name: "custom provider", providerID: stored.ID, current: "company-sso"},
		{name: "deployment provider", providerID: DeploymentOIDCProviderID, current: "oidc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actor := f.users.oidcAdmin(tt.providerID)

			overview, err := f.service.Overview(t.Context(), actor)

			require.NoError(t, err)
			for _, p := range overview.Providers {
				assert.Equal(t, p.ID == tt.current, p.Current, p.ID)
			}
		})
	}
}

func TestOverview_CustomProvidersAvailability(t *testing.T) {
	tests := []struct {
		name      string
		opts      fixtureOptions
		available bool
	}{
		{name: "encryption key and callback host", opts: fixtureOptions{}, available: true},
		{name: "no encryption key", opts: fixtureOptions{noCipher: true}, available: false},
		{name: "no callback host", opts: fixtureOptions{noRedirectBase: true}, available: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newServiceFixture(t, tt.opts)
			actor := f.users.admin(common.Google)

			overview, err := f.service.Overview(t.Context(), actor)

			require.NoError(t, err)
			assert.Equal(t, tt.available, overview.CustomProvidersAvailable)
			assert.NotNil(t, overview.Providers, "providers must be an empty list, not null")
		})
	}
}

func TestOverview_ShowsErrorStatusAndMessage(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{})
	f.builder.result = func(OIDCConfig) error { return errors.New("issuer unreachable") }
	storedCustomProvider(t, f.db, f.cipher, "broken", "https://broken.example/.well-known/openid-configuration", true)
	f.reconcile(t)
	require.Eventually(t, func() bool { p, _ := f.registry.Get("broken"); return p.Status == StatusError }, eventually, tick)
	actor := f.users.admin(common.Google)

	overview, err := f.service.Overview(t.Context(), actor)

	require.NoError(t, err)
	broken, ok := adminProviderByID(overview.Providers, "broken")
	require.True(t, ok)
	assert.Equal(t, StatusError, broken.Status)
	assert.NotEmpty(t, broken.StatusMessage)
}

// --- enable / disable ---

func TestSetEnabled_DisablesDeploymentProviderPersistentlyAndImmediately(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true})
	actor := f.users.admin(common.GitHub)

	provider, err := f.service.SetEnabled(t.Context(), actor, "google", false)

	require.NoError(t, err)
	assert.Equal(t, "google", provider.ID)
	assert.False(t, provider.Enabled)
	state, stored := f.db.state("google")
	require.True(t, stored, "the state of deployment providers is stored in the database")
	assert.False(t, state.Enabled)
	_, usable := f.registry.Resolve("google")
	assert.False(t, usable, "the own replica must not wait for the next reconcile")
}

func TestSetEnabled_EnablesCustomProvider(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{anonymousLoginOn: true})
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", false)
	f.reconcile(t)
	actor := f.users.admin(common.Google)

	provider, err := f.service.SetEnabled(t.Context(), actor, "company-sso", true)

	require.NoError(t, err)
	assert.True(t, provider.Enabled)
	stored, _ := f.db.get("company-sso")
	assert.True(t, stored.Enabled)
	assert.Eventually(t, func() bool { _, ok := f.registry.Resolve("company-sso"); return ok }, eventually, tick)
}

func TestSetEnabled_DisablesCustomProviderImmediately(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{anonymousLoginOn: true})
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)
	require.Eventually(t, func() bool { _, ok := f.registry.Resolve("company-sso"); return ok }, eventually, tick)
	actor := f.users.admin(common.Google)

	provider, err := f.service.SetEnabled(t.Context(), actor, "company-sso", false)

	require.NoError(t, err)
	assert.False(t, provider.Enabled)
	stored, _ := f.db.get("company-sso")
	assert.False(t, stored.Enabled)
	_, usable := f.registry.Resolve("company-sso")
	assert.False(t, usable)
}

func TestSetEnabled_UnknownProviderIsNotFound(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true})
	actor := f.users.admin(common.Google)

	_, err := f.service.SetEnabled(t.Context(), actor, "unknown", false)

	assert.ErrorIs(t, err, ErrNotFound)
}

func TestSetEnabled_UnconfiguredDeploymentProviderIsNotFound(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true})
	actor := f.users.admin(common.Google)

	_, err := f.service.SetEnabled(t.Context(), actor, "github", true)

	assert.ErrorIs(t, err, ErrNotFound)
	_, stored := f.db.state("github")
	assert.False(t, stored)
}

func TestSetEnabled_DisablingLastLoginMethodIsRejected(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: false})
	// signed in with a provider that is not configured anymore, so only NO_LOGIN_METHOD applies
	actor := f.users.admin(common.Microsoft)

	_, err := f.service.SetEnabled(t.Context(), actor, "google", false)

	requireProviderError(t, err, http.StatusUnprocessableEntity, CodeNoLoginMethod)
	_, stored := f.db.state("google")
	assert.False(t, stored, "a rejected change must not be stored")
	_, usable := f.registry.Resolve("google")
	assert.True(t, usable)
}

func TestSetEnabled_DisablingIsAllowedWhileAnonymousLoginIsEnabled(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true})
	actor := f.users.admin(common.Microsoft)

	_, err := f.service.SetEnabled(t.Context(), actor, "google", false)

	assert.NoError(t, err)
}

func TestSetEnabled_DisablingIsAllowedWhileAnotherProviderIsEnabled(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: false})
	actor := f.users.admin(common.GitHub)

	_, err := f.service.SetEnabled(t.Context(), actor, "google", false)

	assert.NoError(t, err)
}

func TestSetEnabled_DisablingOwnDeploymentProviderIsSelfLockout(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true})
	actor := f.users.admin(common.Google)

	_, err := f.service.SetEnabled(t.Context(), actor, "google", false)

	requireProviderError(t, err, http.StatusUnprocessableEntity, CodeSelfLockout)
	_, stored := f.db.state("google")
	assert.False(t, stored)
}

func TestSetEnabled_DisablingOwnCustomProviderIsSelfLockout(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true})
	stored := storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)
	actor := f.users.oidcAdmin(stored.ID)

	_, err := f.service.SetEnabled(t.Context(), actor, "company-sso", false)

	requireProviderError(t, err, http.StatusUnprocessableEntity, CodeSelfLockout)
	current, _ := f.db.get("company-sso")
	assert.True(t, current.Enabled)
}

func TestSetEnabled_DisablingAnotherOIDCProviderIsNoSelfLockout(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.TypeOIDC), anonymousLoginOn: true})
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)
	// signed in with the deployment OIDC provider: same account type, other provider
	actor := f.users.oidcAdmin(DeploymentOIDCProviderID)

	_, err := f.service.SetEnabled(t.Context(), actor, "company-sso", false)

	assert.NoError(t, err)
}

func TestSetEnabled_EnablingOwnProviderIsAllowed(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true})
	require.NoError(t, f.db.SetDeploymentEnabled(t.Context(), "google", false))
	f.reconcile(t)
	actor := f.users.admin(common.Google)

	provider, err := f.service.SetEnabled(t.Context(), actor, "google", true)

	require.NoError(t, err)
	assert.True(t, provider.Enabled)
}

func TestSetEnabled_StoreErrorIsNoClientError(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true})
	f.db.writeErr = errors.New("database unavailable")
	actor := f.users.admin(common.GitHub)

	_, err := f.service.SetEnabled(t.Context(), actor, "google", false)

	require.Error(t, err)
	var providerErr *ProviderError
	assert.False(t, errors.As(err, &providerErr), "a database error is no client error")
	_, usable := f.registry.Resolve("google")
	assert.True(t, usable)
}

// --- create ---

func TestCreate_StoresProviderWithEncryptedSecret(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	f := newServiceFixture(t, fixtureOptions{})
	actor := f.users.admin(common.Google)

	created, err := f.service.Create(t.Context(), actor, validCreateRequest("company-sso", discoveryURL))

	require.NoError(t, err)
	stored, ok := f.db.get("company-sso")
	require.True(t, ok)
	assert.NotEqual(t, uuid.UUID{}, stored.ID)
	assert.Equal(t, "Company SSO", stored.DisplayName)
	assert.Equal(t, discoveryURL, stored.DiscoveryURL)
	assert.Equal(t, "scrumlr", stored.ClientID)
	assert.Equal(t, DefaultScopes, stored.Scopes)
	assert.False(t, stored.Enabled, "custom providers are disabled unless requested otherwise")
	assert.NotContains(t, string(stored.ClientSecretEnc), "very-secret-value")
	secret, err := f.cipher.Decrypt(stored.ClientSecretEnc, stored.ID[:])
	require.NoError(t, err, "the secret must be encrypted with the provider id as associated data")
	assert.Equal(t, "very-secret-value", string(secret))

	assert.Equal(t, "company-sso", created.ID)
	assert.Equal(t, common.TypeOIDC, created.Type)
	assert.Equal(t, SourceDatabase, created.Source)
	require.NotNil(t, created.DisplayName)
	assert.Equal(t, "Company SSO", *created.DisplayName)
	assert.Equal(t, discoveryURL, created.DiscoveryURL)
	assert.Equal(t, "scrumlr", created.ClientID)
	require.NotNil(t, created.HasClientSecret)
	assert.True(t, *created.HasClientSecret)
	assert.False(t, created.Current)

	_, known := f.registry.Get("company-sso")
	assert.True(t, known, "the own replica must know the provider right away")
}

func TestCreate_KeepsGivenScopesAndEnabledState(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	f := newServiceFixture(t, fixtureOptions{})
	actor := f.users.admin(common.Google)
	request := validCreateRequest("company-sso", discoveryURL)
	request.Scopes = "openid profile email"
	request.Enabled = true

	created, err := f.service.Create(t.Context(), actor, request)

	require.NoError(t, err)
	assert.True(t, created.Enabled)
	stored, _ := f.db.get("company-sso")
	assert.Equal(t, "openid profile email", stored.Scopes)
	assert.True(t, stored.Enabled)
	assert.Eventually(t, func() bool { _, ok := f.registry.Resolve("company-sso"); return ok }, eventually, tick)
}

func TestCreate_WithoutEncryptionKeyIsUnavailable(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	f := newServiceFixture(t, fixtureOptions{noCipher: true})
	actor := f.users.admin(common.Google)

	_, err := f.service.Create(t.Context(), actor, validCreateRequest("company-sso", discoveryURL))

	requireProviderError(t, err, http.StatusConflict, CodeCustomProvidersUnavailable)
	assert.Zero(t, f.db.creates(), "a secret must never be stored unencrypted")
}

func TestCreate_WithoutCallbackHostIsUnavailable(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	f := newServiceFixture(t, fixtureOptions{noRedirectBase: true})
	actor := f.users.admin(common.Google)

	_, err := f.service.Create(t.Context(), actor, validCreateRequest("company-sso", discoveryURL))

	requireProviderError(t, err, http.StatusConflict, CodeCustomProvidersUnavailable)
	assert.Zero(t, f.db.creates())
}

func TestCreate_InvalidIDIsRejected(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	for _, slug := range []string{"", "a", "A", "Acme", "1acme", "-acme", "acme_sso", "acme sso", "acme/sso", "acme.sso", "äcme", strings.Repeat("a", 33)} {
		t.Run(slug, func(t *testing.T) {
			f := newServiceFixture(t, fixtureOptions{})
			actor := f.users.admin(common.Google)

			_, err := f.service.Create(t.Context(), actor, validCreateRequest(slug, discoveryURL))

			requireProviderError(t, err, http.StatusBadRequest, CodeProviderIDInvalid)
			assert.Zero(t, f.db.creates())
		})
	}
}

func TestCreate_ValidIDsAreAccepted(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	for _, slug := range []string{"ab", "a1", "company-sso", "x-" + strings.Repeat("9", 30)} {
		t.Run(slug, func(t *testing.T) {
			f := newServiceFixture(t, fixtureOptions{})
			actor := f.users.admin(common.Google)

			_, err := f.service.Create(t.Context(), actor, validCreateRequest(slug, discoveryURL))

			assert.NoError(t, err)
		})
	}
}

func TestCreate_ReservedIDIsRejected(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	for _, slug := range ReservedSlugs {
		if slug == "azure_ad" {
			// does not match the id format, it is rejected as invalid
			continue
		}
		t.Run(slug, func(t *testing.T) {
			f := newServiceFixture(t, fixtureOptions{})
			actor := f.users.admin(common.Google)

			_, err := f.service.Create(t.Context(), actor, validCreateRequest(slug, discoveryURL))

			requireProviderError(t, err, http.StatusConflict, CodeProviderIDReserved)
			assert.Zero(t, f.db.creates())
		})
	}
}

func TestCreate_TakenIDIsRejected(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	f := newServiceFixture(t, fixtureOptions{})
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", false)
	f.reconcile(t)
	actor := f.users.admin(common.Google)

	_, err := f.service.Create(t.Context(), actor, validCreateRequest("company-sso", discoveryURL))

	requireProviderError(t, err, http.StatusConflict, CodeProviderIDTaken)
}

func TestCreate_IDTakenOnAnotherReplicaIsRejected(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	f := newServiceFixture(t, fixtureOptions{})
	// stored by another replica, the own registry does not know it yet
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", false)
	actor := f.users.admin(common.Google)

	_, err := f.service.Create(t.Context(), actor, validCreateRequest("company-sso", discoveryURL))

	requireProviderError(t, err, http.StatusConflict, CodeProviderIDTaken)
}

func TestCreate_MissingFieldsAreRejected(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	tests := map[string]func(r *CreateRequest){
		"display name":  func(r *CreateRequest) { r.DisplayName = "  " },
		"discovery url": func(r *CreateRequest) { r.DiscoveryURL = "" },
		"client id":     func(r *CreateRequest) { r.ClientID = "" },
		"client secret": func(r *CreateRequest) { r.ClientSecret = "" },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			f := newServiceFixture(t, fixtureOptions{})
			actor := f.users.admin(common.Google)
			request := validCreateRequest("company-sso", discoveryURL)
			change(&request)

			_, err := f.service.Create(t.Context(), actor, request)

			require.Error(t, err)
			var providerErr *ProviderError
			require.ErrorAs(t, err, &providerErr)
			assert.Equal(t, http.StatusBadRequest, providerErr.HTTPStatus)
			assert.Zero(t, f.db.creates())
		})
	}
}

func TestCreate_FailedDiscoveryIsRejected(t *testing.T) {
	tests := map[string]string{
		"identity provider error":     newFailingDiscoveryServer(t, http.StatusInternalServerError),
		"plain http to a remote host": "http://sso.example.invalid/.well-known/openid-configuration",
	}
	for name, discoveryURL := range tests {
		t.Run(name, func(t *testing.T) {
			f := newServiceFixture(t, fixtureOptions{})
			actor := f.users.admin(common.Google)

			_, err := f.service.Create(t.Context(), actor, validCreateRequest("company-sso", discoveryURL))

			requireProviderError(t, err, http.StatusUnprocessableEntity, CodeDiscoveryFailed)
			assert.Zero(t, f.db.creates())
		})
	}
}

// --- delete ---

func TestDelete_RemovesCustomProviderImmediately(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{anonymousLoginOn: true})
	stored := storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)
	require.Eventually(t, func() bool { _, ok := f.registry.Resolve("company-sso"); return ok }, eventually, tick)
	actor := f.users.admin(common.Google)

	err := f.service.Delete(t.Context(), actor, "company-sso")

	require.NoError(t, err)
	_, ok := f.db.get("company-sso")
	assert.False(t, ok)
	_, ok = f.registry.Get("company-sso")
	assert.False(t, ok)
	_, ok = f.registry.GetByID(stored.ID)
	assert.False(t, ok)
}

func TestDelete_DeploymentProviderIsManagedByDeployment(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google, common.GitHub), anonymousLoginOn: true})
	actor := f.users.admin(common.GitHub)

	err := f.service.Delete(t.Context(), actor, "google")

	requireProviderError(t, err, http.StatusConflict, CodeManagedByDeployment)
	_, usable := f.registry.Resolve("google")
	assert.True(t, usable)
}

func TestDelete_UnknownProviderIsNotFound(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{anonymousLoginOn: true})
	actor := f.users.admin(common.Google)

	err := f.service.Delete(t.Context(), actor, "unknown")

	assert.ErrorIs(t, err, ErrNotFound)
}

func TestDelete_LastLoginMethodIsRejected(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{anonymousLoginOn: false})
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)
	actor := f.users.admin(common.Microsoft)

	err := f.service.Delete(t.Context(), actor, "company-sso")

	requireProviderError(t, err, http.StatusUnprocessableEntity, CodeNoLoginMethod)
	_, ok := f.db.get("company-sso")
	assert.True(t, ok)
}

func TestDelete_OwnProviderIsSelfLockout(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google), anonymousLoginOn: true})
	stored := storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)
	actor := f.users.oidcAdmin(stored.ID)

	err := f.service.Delete(t.Context(), actor, "company-sso")

	requireProviderError(t, err, http.StatusUnprocessableEntity, CodeSelfLockout)
	_, ok := f.db.get("company-sso")
	assert.True(t, ok)
}

// --- test connection ---

func TestTest_ReportsIssuerOfReachableProvider(t *testing.T) {
	server, discoveryURL := newDiscoveryServer(t)
	f := newServiceFixture(t, fixtureOptions{})

	result := f.service.Test(t.Context(), discoveryURL)

	assert.Equal(t, TestResult{OK: true, Issuer: server.URL}, result)
	assert.Zero(t, f.db.creates(), "testing stores nothing")
}

func TestTest_ReportsErrorOfUnreachableProvider(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{})

	result := f.service.Test(t.Context(), newFailingDiscoveryServer(t, http.StatusBadGateway))

	assert.False(t, result.OK)
	assert.NotEmpty(t, result.Error)
	assert.Empty(t, result.Issuer)
}
