package authproviders

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/markbates/goth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/common"
)

const eventually = 2 * time.Second
const tick = 5 * time.Millisecond

func registryWith(t *testing.T, db *fakeDatabase, cipherFill byte, deploymentProviders []DeploymentProvider, builder *recordingBuilder) *Registry {
	t.Helper()
	return NewRegistry(RegistryConfig{
		Deployment:      deploymentProviders,
		Database:        db,
		Cipher:          newTestCipher(t, cipherFill),
		RedirectURIBase: testRedirectURIBase,
		Build:           builder.build,
		Use:             (&recordingUse{}).use,
	})
}

func slugs(providers []Provider) []string {
	result := make([]string, 0, len(providers))
	for _, p := range providers {
		result = append(result, p.Slug)
	}
	return result
}

// --- deployment providers ---

func TestRegistry_ListsDeploymentProvidersInDisplayOrder(t *testing.T) {
	registry := registryWith(t, newFakeDatabase(), 1, deployment(common.TypeOIDC, common.Google, common.AzureAd), &recordingBuilder{})

	providers := registry.List()

	assert.Equal(t, []string{"google", "azure_ad", "oidc"}, slugs(providers))
	for _, p := range providers {
		assert.Equal(t, SourceDeployment, p.Source, p.Slug)
		assert.True(t, p.Enabled, "deployment providers are enabled without a stored state: %s", p.Slug)
		assert.Equal(t, StatusOK, p.Status, p.Slug)
		assert.Nil(t, p.DisplayName, p.Slug)
		assert.False(t, p.HasClientSecret, p.Slug)
	}
}

func TestRegistry_DeploymentProvidersAreUsableBeforeTheFirstReconcile(t *testing.T) {
	registry := registryWith(t, newFakeDatabase(), 1, deployment(common.Google), &recordingBuilder{})

	provider, ok := registry.Resolve("google")

	require.True(t, ok)
	assert.Equal(t, common.Google, provider.Type)
}

func TestRegistry_DeploymentOIDCProviderHasTheFixedID(t *testing.T) {
	registry := registryWith(t, newFakeDatabase(), 1, deployment(common.TypeOIDC, common.Google), &recordingBuilder{})

	oidc, ok := registry.Get("oidc")
	require.True(t, ok)
	assert.Equal(t, DeploymentOIDCProviderID, oidc.ID)
	assert.Equal(t, common.TypeOIDC, oidc.Type)

	byID, ok := registry.GetByID(DeploymentOIDCProviderID)
	require.True(t, ok)
	assert.Equal(t, "oidc", byID.Slug)
}

func TestRegistry_DeploymentProviderWithSetupErrorIsShownButNotUsable(t *testing.T) {
	registry := registryWith(t, newFakeDatabase(), 1,
		[]DeploymentProvider{{Type: common.TypeOIDC, Err: errors.New("discovery failed: 500")}}, &recordingBuilder{})

	provider, ok := registry.Get("oidc")
	require.True(t, ok)
	assert.True(t, provider.Enabled)
	assert.Equal(t, StatusError, provider.Status)
	assert.NotEmpty(t, provider.StatusMessage)

	_, usable := registry.Resolve("oidc")
	assert.False(t, usable)
}

func TestRegistry_StoredStateDisablesDeploymentProvider(t *testing.T) {
	db := newFakeDatabase()
	require.NoError(t, db.SetDeploymentEnabled(t.Context(), "google", false))
	registry := registryWith(t, db, 1, deployment(common.Google, common.GitHub), &recordingBuilder{})

	require.NoError(t, registry.Reconcile(t.Context()))

	google, ok := registry.Get("google")
	require.True(t, ok)
	assert.False(t, google.Enabled)
	_, usable := registry.Resolve("google")
	assert.False(t, usable)
	_, usable = registry.Resolve("github")
	assert.True(t, usable)
}

func TestRegistry_StoredStateOfUnconfiguredDeploymentProviderIsIgnored(t *testing.T) {
	db := newFakeDatabase()
	require.NoError(t, db.SetDeploymentEnabled(t.Context(), "github", true))
	registry := registryWith(t, db, 1, deployment(common.Google), &recordingBuilder{})

	require.NoError(t, registry.Reconcile(t.Context()))

	_, ok := registry.Get("github")
	assert.False(t, ok, "a stored state must not make an unconfigured provider appear")
	assert.Equal(t, []string{"google"}, slugs(registry.List()))
}

func TestRegistry_UnknownProviderIsNotResolvable(t *testing.T) {
	registry := registryWith(t, newFakeDatabase(), 1, deployment(common.Google), &recordingBuilder{})

	_, ok := registry.Resolve("unknown")
	assert.False(t, ok)
	_, ok = registry.Get("unknown")
	assert.False(t, ok)
	_, ok = registry.GetByID(uuid.New())
	assert.False(t, ok)
}

// --- custom providers ---

func TestRegistry_ReconcileAddsCustomProviderOnceDiscoverySucceeded(t *testing.T) {
	db := newFakeDatabase()
	builder := &recordingBuilder{}
	registry := registryWith(t, db, 1, deployment(common.Google), builder)
	stored := storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)

	require.NoError(t, registry.Reconcile(t.Context()))

	require.Eventually(t, func() bool { _, ok := registry.Resolve("acme"); return ok }, eventually, tick)
	provider, _ := registry.Get("acme")
	assert.Equal(t, stored.ID, provider.ID)
	assert.Equal(t, common.TypeOIDC, provider.Type)
	assert.Equal(t, SourceDatabase, provider.Source)
	require.NotNil(t, provider.DisplayName)
	assert.Equal(t, "Provider acme", *provider.DisplayName)
	assert.Equal(t, stored.DiscoveryURL, provider.DiscoveryURL)
	assert.Equal(t, "client-acme", provider.ClientID)
	assert.True(t, provider.HasClientSecret)
	assert.True(t, provider.Enabled)
	assert.Equal(t, StatusOK, provider.Status)

	byID, ok := registry.GetByID(stored.ID)
	require.True(t, ok)
	assert.Equal(t, "acme", byID.Slug)
}

func TestRegistry_CustomProviderIsBuiltWithDecryptedSecretAndCallbackURL(t *testing.T) {
	db := newFakeDatabase()
	builder := &recordingBuilder{}
	registry := registryWith(t, db, 1, nil, builder)
	stored := storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)

	require.NoError(t, registry.Reconcile(t.Context()))

	require.Eventually(t, func() bool { return len(builder.calls()) == 1 }, eventually, tick)
	config := builder.calls()[0]
	assert.Equal(t, "acme", config.Slug)
	assert.Equal(t, "client-acme", config.ClientID)
	assert.Equal(t, "secret-of-acme", config.ClientSecret)
	assert.Equal(t, testRedirectURIBase+"acme/callback", config.RedirectURI)
	assert.Equal(t, stored.DiscoveryURL, config.DiscoveryURL)
	assert.Equal(t, []string{"openid", "profile"}, config.Scopes)
}

func TestRegistry_CustomProvidersFollowDeploymentProvidersInCreationOrder(t *testing.T) {
	db := newFakeDatabase()
	cipher := newTestCipher(t, 1)
	storedCustomProvider(t, db, cipher, "zeta", "https://zeta.example/.well-known/openid-configuration", true)
	storedCustomProvider(t, db, cipher, "alpha", "https://alpha.example/.well-known/openid-configuration", true)
	registry := registryWith(t, db, 1, deployment(common.GitHub), &recordingBuilder{})

	require.NoError(t, registry.Reconcile(t.Context()))

	assert.Equal(t, []string{"github", "zeta", "alpha"}, slugs(registry.List()))
}

func TestRegistry_ReconcileDoesNotWaitForDiscovery(t *testing.T) {
	db := newFakeDatabase()
	release := make(chan struct{})
	builder := &recordingBuilder{result: func(OIDCConfig) error { <-release; return nil }}
	registry := registryWith(t, db, 1, deployment(common.Google), builder)
	storedCustomProvider(t, db, newTestCipher(t, 1), "slow", "https://slow.example/.well-known/openid-configuration", true)

	done := make(chan error, 1)
	go func() { done <- registry.Reconcile(t.Context()) }()

	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(time.Second):
		close(release)
		t.Fatal("Reconcile blocked on a slow identity provider")
	}

	// readers are not blocked either, and the provider cannot be used before its discovery finished
	readers := make(chan struct{})
	go func() {
		registry.List()
		registry.Get("slow")
		registry.Resolve("google")
		registry.HasActiveLoginProvider(t.Context())
		close(readers)
	}()
	select {
	case <-readers:
	case <-time.After(time.Second):
		close(release)
		t.Fatal("readers blocked on a slow identity provider")
	}
	_, usable := registry.Resolve("slow")
	assert.False(t, usable, "a provider must not be usable before its discovery finished")
	_, listed := registry.Get("slow")
	assert.True(t, listed, "a provider with pending discovery is listed")

	close(release)
	assert.Eventually(t, func() bool { _, ok := registry.Resolve("slow"); return ok }, eventually, tick)
}

func TestRegistry_DiscoveryFailureSetsErrorStatus(t *testing.T) {
	db := newFakeDatabase()
	builder := &recordingBuilder{result: func(OIDCConfig) error { return errors.New("discovery returned 500") }}
	registry := registryWith(t, db, 1, nil, builder)
	storedCustomProvider(t, db, newTestCipher(t, 1), "broken", "https://broken.example/.well-known/openid-configuration", true)

	require.NoError(t, registry.Reconcile(t.Context()))

	require.Eventually(t, func() bool {
		p, _ := registry.Get("broken")
		return p.Status == StatusError
	}, eventually, tick)
	provider, _ := registry.Get("broken")
	assert.NotEmpty(t, provider.StatusMessage)
	assert.True(t, provider.Enabled)
	_, usable := registry.Resolve("broken")
	assert.False(t, usable)
}

func TestRegistry_DefaultBuildRegistersProviderInGothUnderItsSlug(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	db := newFakeDatabase()
	registry := NewRegistry(RegistryConfig{Database: db, Cipher: newTestCipher(t, 1), RedirectURIBase: testRedirectURIBase, Egress: allowLocalNetwork})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme-goth", discoveryURL, true)

	require.NoError(t, registry.Reconcile(t.Context()))

	require.Eventually(t, func() bool { _, ok := registry.Resolve("acme-goth"); return ok }, eventually, tick)
	provider, err := goth.GetProvider("acme-goth")
	require.NoError(t, err, "goth must know the provider by the slug used in /login/{slug}")
	assert.Equal(t, "acme-goth", provider.Name())
}

func TestRegistry_DefaultBuildFailingDiscoverySetsErrorStatus(t *testing.T) {
	discoveryURL := newFailingDiscoveryServer(t, 500)
	db := newFakeDatabase()
	registry := NewRegistry(RegistryConfig{Database: db, Cipher: newTestCipher(t, 1), RedirectURIBase: testRedirectURIBase, Egress: allowLocalNetwork})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme-down", discoveryURL, true)

	require.NotPanics(t, func() { require.NoError(t, registry.Reconcile(t.Context())) })

	require.Eventually(t, func() bool {
		p, _ := registry.Get("acme-down")
		return p.Status == StatusError
	}, eventually, tick)
	_, err := goth.GetProvider("acme-down")
	assert.Error(t, err, "a provider with failed discovery must not be registered")
}

func TestRegistry_ProvidersAreNeverRemovedFromGoth(t *testing.T) {
	_, discoveryURL := newDiscoveryServer(t)
	goth.UseProviders(&fakeGothProvider{name: "registered-before"})
	db := newFakeDatabase()
	registry := NewRegistry(RegistryConfig{Database: db, Cipher: newTestCipher(t, 1), RedirectURIBase: testRedirectURIBase, Egress: allowLocalNetwork})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme-keep", discoveryURL, true)

	require.NoError(t, registry.Reconcile(t.Context()))
	require.Eventually(t, func() bool { _, ok := registry.Resolve("acme-keep"); return ok }, eventually, tick)
	require.NoError(t, db.DeleteProvider(t.Context(), "acme-keep"))
	require.NoError(t, registry.Reconcile(t.Context()))

	_, err := goth.GetProvider("registered-before")
	assert.NoError(t, err, "other goth providers must stay registered (no ClearProviders)")
	_, usable := registry.Resolve("acme-keep")
	assert.False(t, usable, "the registry blocks a deleted provider even if goth still knows it")
}

func TestRegistry_UnchangedProviderIsNotDiscoveredAgain(t *testing.T) {
	db := newFakeDatabase()
	builder := &recordingBuilder{}
	registry := registryWith(t, db, 1, nil, builder)
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)

	for range 3 {
		require.NoError(t, registry.Reconcile(t.Context()))
		require.Eventually(t, func() bool { _, ok := registry.Resolve("acme"); return ok }, eventually, tick)
	}

	assert.Len(t, builder.calls(), 1, "an unchanged provider must not trigger a discovery on every reconcile")
}

func TestRegistry_DisabledCustomProviderIsListedButNotResolvable(t *testing.T) {
	db := newFakeDatabase()
	registry := registryWith(t, db, 1, nil, &recordingBuilder{})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", false)

	require.NoError(t, registry.Reconcile(t.Context()))

	provider, ok := registry.Get("acme")
	require.True(t, ok)
	assert.False(t, provider.Enabled)
	_, usable := registry.Resolve("acme")
	assert.False(t, usable)
}

func TestRegistry_DisablingOnAnotherReplicaTakesEffectWithTheNextReconcile(t *testing.T) {
	db := newFakeDatabase()
	registry := registryWith(t, db, 1, nil, &recordingBuilder{})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)
	require.NoError(t, registry.Reconcile(t.Context()))
	require.Eventually(t, func() bool { _, ok := registry.Resolve("acme"); return ok }, eventually, tick)

	_, err := db.SetProviderEnabled(t.Context(), "acme", false)
	require.NoError(t, err)
	require.NoError(t, registry.Reconcile(t.Context()))

	_, usable := registry.Resolve("acme")
	assert.False(t, usable, "disabling must take effect as soon as Reconcile returns")
}

func TestRegistry_DeletedProviderDisappearsWithTheNextReconcile(t *testing.T) {
	db := newFakeDatabase()
	registry := registryWith(t, db, 1, deployment(common.Google), &recordingBuilder{})
	stored := storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)
	require.NoError(t, registry.Reconcile(t.Context()))
	require.Eventually(t, func() bool { _, ok := registry.Resolve("acme"); return ok }, eventually, tick)

	// another replica deletes the provider; the newest updated_at in the table does not change
	require.NoError(t, db.DeleteProvider(t.Context(), "acme"))
	require.NoError(t, registry.Reconcile(t.Context()))

	_, usable := registry.Resolve("acme")
	assert.False(t, usable)
	_, ok := registry.Get("acme")
	assert.False(t, ok)
	_, ok = registry.GetByID(stored.ID)
	assert.False(t, ok)
	assert.Equal(t, []string{"google"}, slugs(registry.List()))
}

func TestRegistry_RecreatedSlugIsANewProvider(t *testing.T) {
	db := newFakeDatabase()
	registry := registryWith(t, db, 1, nil, &recordingBuilder{})
	old := storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://old.example/.well-known/openid-configuration", true)
	require.NoError(t, registry.Reconcile(t.Context()))
	require.Eventually(t, func() bool { _, ok := registry.Resolve("acme"); return ok }, eventually, tick)

	require.NoError(t, db.DeleteProvider(t.Context(), "acme"))
	recreated := storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://new.example/.well-known/openid-configuration", true)
	require.NoError(t, registry.Reconcile(t.Context()))

	require.Eventually(t, func() bool {
		p, ok := registry.Resolve("acme")
		return ok && p.ID == recreated.ID
	}, eventually, tick)
	provider, _ := registry.Get("acme")
	assert.Equal(t, recreated.DiscoveryURL, provider.DiscoveryURL)
	_, ok := registry.GetByID(old.ID)
	assert.False(t, ok, "users of the old provider must not map to the new one")
}

func TestRegistry_SecretThatCannotBeDecryptedSetsErrorStatus(t *testing.T) {
	db := newFakeDatabase()
	builder := &recordingBuilder{}
	registry := registryWith(t, db, 1, nil, builder)
	// encrypted with another key, e.g. after the key was changed
	storedCustomProvider(t, db, newTestCipher(t, 2), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)

	require.NoError(t, registry.Reconcile(t.Context()))

	require.Eventually(t, func() bool {
		p, _ := registry.Get("acme")
		return p.Status == StatusError
	}, eventually, tick)
	provider, _ := registry.Get("acme")
	assert.NotEmpty(t, provider.StatusMessage)
	assert.NotContains(t, provider.StatusMessage, "secret-of-acme")
	assert.Empty(t, builder.calls(), "a provider without a usable secret must not be built")
}

func TestRegistry_WithoutCipherCustomProvidersAreNotUsable(t *testing.T) {
	db := newFakeDatabase()
	builder := &recordingBuilder{}
	registry := NewRegistry(RegistryConfig{Database: db, RedirectURIBase: testRedirectURIBase, Build: builder.build, Use: (&recordingUse{}).use})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)

	require.NoError(t, registry.Reconcile(t.Context()))

	require.Eventually(t, func() bool {
		p, _ := registry.Get("acme")
		return p.Status == StatusError
	}, eventually, tick)
	_, usable := registry.Resolve("acme")
	assert.False(t, usable)
	assert.Empty(t, builder.calls())
}

func TestRegistry_StoreOutageKeepsLastKnownState(t *testing.T) {
	db := newFakeDatabase()
	registry := registryWith(t, db, 1, deployment(common.Google), &recordingBuilder{})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)
	require.NoError(t, registry.Reconcile(t.Context()))
	require.Eventually(t, func() bool { _, ok := registry.Resolve("acme"); return ok }, eventually, tick)

	db.setListErr(errors.New("database unavailable"))

	assert.Error(t, registry.Reconcile(t.Context()))
	_, usable := registry.Resolve("acme")
	assert.True(t, usable, "a database outage must not disable all custom providers")
	_, usable = registry.Resolve("google")
	assert.True(t, usable)
}

func TestRegistry_RunReconcilesPeriodicallyUntilCancelled(t *testing.T) {
	db := newFakeDatabase()
	registry := registryWith(t, db, 1, nil, &recordingBuilder{})
	storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)

	ctx, cancel := context.WithCancel(t.Context())
	stopped := make(chan struct{})
	go func() {
		registry.Run(ctx, 10*time.Millisecond)
		close(stopped)
	}()

	require.Eventually(t, func() bool { _, ok := registry.Resolve("acme"); return ok }, eventually, tick, "Run must reconcile on its own")

	require.NoError(t, db.DeleteProvider(t.Context(), "acme"))
	require.Eventually(t, func() bool { _, ok := registry.Get("acme"); return !ok }, eventually, tick, "a deletion on another replica must take effect after one interval")

	cancel()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after the context was cancelled")
	}
}

func TestRegistry_ConcurrentReadsAndReconciles(t *testing.T) {
	db := newFakeDatabase()
	cipher := newTestCipher(t, 1)
	registry := registryWith(t, db, 1, deployment(common.Google, common.TypeOIDC), &recordingBuilder{})
	stored := storedCustomProvider(t, db, cipher, "acme", "https://sso.acme.example/.well-known/openid-configuration", true)

	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup

	// writers: toggle providers and reconcile, as admins and the periodic reconcile would
	wg.Go(func() {
		enabled := false
		for ctx.Err() == nil {
			_, _ = db.SetProviderEnabled(t.Context(), "acme", enabled)
			_ = db.SetDeploymentEnabled(t.Context(), "google", enabled)
			_ = registry.Reconcile(t.Context())
			enabled = !enabled
		}
	})
	tempID := uuid.New()
	temp := DatabaseProvider{
		ID: tempID, Slug: "temp", DisplayName: "Temp", DiscoveryURL: "https://temp.example/.well-known/openid-configuration",
		ClientID: "client-temp", ClientSecretEnc: encryptSecret(t, cipher, tempID, "secret-of-temp"), Scopes: DefaultScopes, Enabled: true,
	}
	wg.Go(func() {
		for ctx.Err() == nil {
			db.put(temp)
			_ = registry.Reconcile(t.Context())
			_ = db.DeleteProvider(t.Context(), "temp")
			_ = registry.Reconcile(t.Context())
		}
	})

	// readers: the login gate, /info and the admin overview
	for range 8 {
		wg.Go(func() {
			for ctx.Err() == nil {
				for _, p := range registry.List() {
					_ = p.Slug
				}
				registry.Resolve("acme")
				registry.Get("google")
				registry.GetByID(stored.ID)
				registry.HasActiveLoginProvider(t.Context())
			}
		})
	}

	wg.Wait()
	_, ok := registry.Get("acme")
	assert.True(t, ok)
}

// --- login method checker ---

func TestRegistry_HasActiveLoginProvider(t *testing.T) {
	tests := []struct {
		name     string
		prepare  func(t *testing.T, db *fakeDatabase)
		deployed []DeploymentProvider
		builder  *recordingBuilder
		expected bool
	}{
		{name: "no provider configured", deployed: nil, expected: false},
		{name: "enabled deployment provider", deployed: deployment(common.Google), expected: true},
		{
			name:     "deployment provider disabled",
			deployed: deployment(common.Google),
			prepare: func(t *testing.T, db *fakeDatabase) {
				require.NoError(t, db.SetDeploymentEnabled(t.Context(), "google", false))
			},
			expected: false,
		},
		{
			name:     "enabled deployment provider whose setup failed does not count",
			deployed: []DeploymentProvider{{Type: common.TypeOIDC, Err: errors.New("discovery failed")}},
			expected: false,
		},
		{
			name: "enabled custom provider",
			prepare: func(t *testing.T, db *fakeDatabase) {
				storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)
			},
			expected: true,
		},
		{
			name: "enabled custom provider with failed discovery does not count",
			prepare: func(t *testing.T, db *fakeDatabase) {
				storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", true)
			},
			builder:  &recordingBuilder{result: func(OIDCConfig) error { return errors.New("unreachable") }},
			expected: false,
		},
		{
			name: "disabled custom provider",
			prepare: func(t *testing.T, db *fakeDatabase) {
				storedCustomProvider(t, db, newTestCipher(t, 1), "acme", "https://sso.acme.example/.well-known/openid-configuration", false)
			},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db := newFakeDatabase()
			if tt.prepare != nil {
				tt.prepare(t, db)
			}
			builder := tt.builder
			if builder == nil {
				builder = &recordingBuilder{}
			}
			registry := registryWith(t, db, 1, tt.deployed, builder)
			require.NoError(t, registry.Reconcile(t.Context()))
			waitUntilSetUp(t, registry)

			assert.Equal(t, tt.expected, registry.HasActiveLoginProvider(t.Context()))
		})
	}
}

// --- deployment providers from the auth configuration ---

func TestDeploymentProvidersFrom_ListsConfiguredProvidersWithSetupErrors(t *testing.T) {
	setupErr := errors.New("discovery failed")
	configured := map[common.AccountType]error{common.Google: nil, common.TypeOIDC: setupErr, common.Apple: nil}
	mockAuth := auth.NewMockAuth(t)
	mockAuth.EXPECT().Exists(mock.Anything).RunAndReturn(func(accountType common.AccountType) bool {
		_, ok := configured[accountType]
		return ok
	}).Maybe()
	mockAuth.EXPECT().ProviderError(mock.Anything).RunAndReturn(func(accountType common.AccountType) error {
		return configured[accountType]
	}).Maybe()

	providers := DeploymentProvidersFrom(mockAuth)

	assert.Equal(t, []DeploymentProvider{
		{Type: common.Google},
		{Type: common.Apple},
		{Type: common.TypeOIDC, Err: setupErr},
	}, providers)
}

// waitUntilSetUp waits until the setup of every enabled custom provider has finished, successfully or not.
func waitUntilSetUp(t *testing.T, registry *Registry) {
	t.Helper()
	require.Eventually(t, func() bool {
		for _, p := range registry.List() {
			if p.Source != SourceDatabase || !p.Enabled {
				continue
			}
			if _, usable := registry.Resolve(p.Slug); !usable && p.Status != StatusError {
				return false
			}
		}
		return true
	}, eventually, tick)
}

func TestRegistry_ProviderWhoseSetupIsRunningIsNoActiveLoginProvider(t *testing.T) {
	db := newFakeDatabase()
	release := make(chan struct{})
	builder := &recordingBuilder{result: func(OIDCConfig) error { <-release; return nil }}
	registry := registryWith(t, db, 1, nil, builder)
	storedCustomProvider(t, db, newTestCipher(t, 1), "slow", "https://slow.example/.well-known/openid-configuration", true)
	require.NoError(t, registry.Reconcile(t.Context()))

	assert.False(t, registry.HasActiveLoginProvider(t.Context()), "nobody can sign in with a provider that is not set up yet")

	close(release)
	assert.Eventually(t, func() bool { return registry.HasActiveLoginProvider(t.Context()) }, eventually, tick)
}
