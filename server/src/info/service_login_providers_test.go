package info

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/authproviders"
	"scrumlr.io/server/common"
	"scrumlr.io/server/feedback"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/timeprovider"
)

// providerList is a test double for the provider registry whose providers can change between calls.
type providerList struct {
	mu        sync.Mutex
	providers []authproviders.Provider
}

func (l *providerList) List() []authproviders.Provider {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]authproviders.Provider(nil), l.providers...)
}

func (l *providerList) set(providers ...authproviders.Provider) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.providers = providers
}

func deploymentProvider(accountType common.AccountType, enabled bool, status authproviders.Status) authproviders.Provider {
	return authproviders.Provider{
		Slug: ProviderID(accountType), Type: accountType, Source: authproviders.SourceDeployment, Enabled: enabled, Status: status,
	}
}

func customProvider(slug, displayName string, enabled bool, status authproviders.Status) authproviders.Provider {
	return authproviders.Provider{
		ID: uuid.New(), Slug: slug, Type: common.TypeOIDC, DisplayName: &displayName, Source: authproviders.SourceDatabase,
		Enabled: enabled, Status: status, DiscoveryURL: "https://" + slug + ".example/.well-known/openid-configuration",
		ClientID: "client", HasClientSecret: true,
	}
}

func newProviderInfoService(t *testing.T, list *providerList) InfoService {
	t.Helper()
	mockFeedback := feedback.NewMockFeedbackService(t)
	mockFeedback.EXPECT().Enabled().Return(false).Maybe()
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockClock.EXPECT().Now().Return(time.Date(2026, time.December, 4, 10, 0, 0, 0, time.UTC)).Maybe()
	return NewInfoService(authWithProviders(t), mockFeedback, mockClock, newStaticSettings(instancesettings.Defaults()), WithLoginProviders(list))
}

func TestGetInfo_LoginProvidersContainOnlyEnabledProvidersWithStatusOK(t *testing.T) {
	list := &providerList{}
	list.set(
		deploymentProvider(common.Google, true, authproviders.StatusOK),
		deploymentProvider(common.GitHub, false, authproviders.StatusOK),
		deploymentProvider(common.TypeOIDC, true, authproviders.StatusError),
		customProvider("company-sso", "Company SSO", true, authproviders.StatusOK),
		customProvider("partner-sso", "Partner SSO", false, authproviders.StatusOK),
		customProvider("broken-sso", "Broken SSO", true, authproviders.StatusError),
	)
	service := newProviderInfoService(t, list)

	info := service.Get(t.Context())

	companySSO := "Company SSO"
	assert.Equal(t, []LoginProvider{
		{ID: "google", Type: common.Google},
		{ID: "company-sso", Type: common.TypeOIDC, DisplayName: &companySSO},
	}, info.LoginProviders)
}

func TestGetInfo_AuthProviderContainsOnlyEnabledDeploymentTypes(t *testing.T) {
	list := &providerList{}
	list.set(
		deploymentProvider(common.Google, true, authproviders.StatusOK),
		deploymentProvider(common.GitHub, false, authproviders.StatusOK),
		deploymentProvider(common.AzureAd, true, authproviders.StatusOK),
		customProvider("company-sso", "Company SSO", true, authproviders.StatusOK),
	)
	service := newProviderInfoService(t, list)

	info := service.Get(t.Context())

	assert.Equal(t, []common.AccountType{common.Google, common.AzureAd}, info.AuthProvider,
		"custom providers are not listed in the legacy field, they are only reachable through loginProviders")
}

func TestGetInfo_LoginProvidersFollowRegistryChanges(t *testing.T) {
	list := &providerList{}
	list.set(customProvider("company-sso", "Company SSO", true, authproviders.StatusOK))
	service := newProviderInfoService(t, list)
	require.Len(t, service.Get(t.Context()).LoginProviders, 1)

	list.set(customProvider("company-sso", "Company SSO", false, authproviders.StatusOK))

	assert.Empty(t, service.Get(t.Context()).LoginProviders)
}

func TestGetInfo_NoUsableProviderGivesEmptyLists(t *testing.T) {
	list := &providerList{}
	list.set(deploymentProvider(common.Google, false, authproviders.StatusOK))
	service := newProviderInfoService(t, list)

	info := service.Get(t.Context())

	assert.NotNil(t, info.LoginProviders)
	assert.Empty(t, info.LoginProviders)
	assert.NotNil(t, info.AuthProvider)
	assert.Empty(t, info.AuthProvider)
}

func TestApiGetInfo_LoginProvidersJSON(t *testing.T) {
	list := &providerList{}
	list.set(
		deploymentProvider(common.Google, true, authproviders.StatusOK),
		customProvider("company-sso", "Company SSO", true, authproviders.StatusOK),
	)
	api := NewInfoApi(newProviderInfoService(t, list))

	rr := httptest.NewRecorder()
	api.GetInfo(rr, technical_helper.NewTestRequestBuilder(http.MethodGet, "/info", nil).Request())

	require.Equal(t, http.StatusOK, rr.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	assert.Equal(t, []any{
		map[string]any{"id": "google", "type": "GOOGLE"},
		map[string]any{"id": "company-sso", "type": "OIDC", "displayName": "Company SSO"},
	}, body["loginProviders"])
	assert.Equal(t, []any{"GOOGLE"}, body["authProvider"])
	assert.NotContains(t, rr.Body.String(), "discovery", "/info is public and lists no provider details")
	assert.NotContains(t, rr.Body.String(), "client")
}
