package info

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/common"
	"scrumlr.io/server/feedback"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/timeprovider"
)

func authWithProviders(t *testing.T, configured ...common.AccountType) *auth.MockAuth {
	t.Helper()
	mockAuth := auth.NewMockAuth(t)
	mockAuth.EXPECT().Exists(mock.Anything).RunAndReturn(func(accountType common.AccountType) bool {
		for _, c := range configured {
			if c == accountType {
				return true
			}
		}
		return false
	}).Maybe()
	return mockAuth
}

func newGovernanceInfoService(t *testing.T, mockAuth auth.Auth, settings instancesettings.Reader) InfoService {
	t.Helper()
	mockFeedback := feedback.NewMockFeedbackService(t)
	mockFeedback.EXPECT().Enabled().Return(false).Maybe()
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockClock.EXPECT().Now().Return(time.Date(2026, time.December, 4, 10, 0, 0, 0, time.UTC)).Maybe()
	return NewInfoService(mockAuth, mockFeedback, mockClock, settings)
}

func TestGetInfo_WithDefaultSettingsMatchesTodaysBehaviour(t *testing.T) {
	service := newGovernanceInfoService(t, authWithProviders(t), newStaticSettings(instancesettings.Defaults()))

	info := service.Get(t.Context())

	assert.False(t, info.AnonymousLoginDisabled)
	assert.True(t, info.AllowAnonymousBoardCreation)
	assert.False(t, info.AllowAnonymousCustomTemplates)
	assert.False(t, info.AllowAnonymousHistory)
	assert.True(t, info.AllowAnonymousJoin)
	assert.Equal(t, BoardDefaults{AccessPolicy: "PUBLIC", ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true}, info.BoardDefaults)
	assert.Equal(t, []string{"PUBLIC", "BY_INVITE", "BY_PASSPHRASE"}, info.AllowedAccessPolicies)
}

func TestGetInfo_ReflectsChangedSettings(t *testing.T) {
	settings := instancesettings.Defaults()
	settings.AnonymousLoginEnabled = false
	settings.AnonymousBoardCreationEnabled = false
	settings.AnonymousCustomTemplatesEnabled = true
	settings.AnonymousHistoryEnabled = true
	settings.AnonymousJoinEnabled = false
	settings.BoardDefaultAccessPolicy = instancesettings.AccessPolicyByInvite
	settings.BoardDefaultShowAuthors = false
	settings.BoardDefaultShowNotesOfOtherUsers = false
	settings.BoardDefaultShowNoteReactions = true
	settings.BoardDefaultAllowStacking = false
	settings.AllowedAccessPolicies = []string{instancesettings.AccessPolicyByInvite}
	service := newGovernanceInfoService(t, authWithProviders(t, common.Google), newStaticSettings(settings))

	info := service.Get(t.Context())

	assert.True(t, info.AnonymousLoginDisabled)
	assert.False(t, info.AllowAnonymousBoardCreation)
	assert.True(t, info.AllowAnonymousCustomTemplates)
	assert.True(t, info.AllowAnonymousHistory)
	assert.False(t, info.AllowAnonymousJoin)
	assert.Equal(t, BoardDefaults{AccessPolicy: "BY_INVITE", ShowAuthors: false, ShowNotesOfOtherUsers: false, ShowNoteReactions: true, AllowStacking: false}, info.BoardDefaults)
	assert.Equal(t, []string{"BY_INVITE"}, info.AllowedAccessPolicies)
}

func TestGetInfo_ReadsCurrentSettingsOnEveryCall(t *testing.T) {
	settings := newStaticSettings(instancesettings.Defaults())
	service := newGovernanceInfoService(t, authWithProviders(t), settings)

	assert.True(t, service.Get(t.Context()).AllowAnonymousJoin)

	settings.update(func(e *instancesettings.Effective) { e.AnonymousJoinEnabled = false })

	assert.False(t, service.Get(t.Context()).AllowAnonymousJoin)
}

func TestGetInfo_LoginProvidersUseLowercaseTypeAsID(t *testing.T) {
	service := newGovernanceInfoService(t, authWithProviders(t, common.Google, common.AzureAd, common.TypeOIDC), newStaticSettings(instancesettings.Defaults()))

	info := service.Get(t.Context())

	assert.Equal(t, []LoginProvider{
		{ID: "google", Type: common.Google},
		{ID: "azure_ad", Type: common.AzureAd},
		{ID: "oidc", Type: common.TypeOIDC},
	}, info.LoginProviders)
	assert.Equal(t, []common.AccountType{common.Google, common.AzureAd, common.TypeOIDC}, info.AuthProvider)
}

func TestGetInfo_NoLoginProvidersIsAnEmptyList(t *testing.T) {
	service := newGovernanceInfoService(t, authWithProviders(t), newStaticSettings(instancesettings.Defaults()))

	info := service.Get(t.Context())

	assert.NotNil(t, info.LoginProviders)
	assert.Empty(t, info.LoginProviders)
}

func TestApiGetInfo_ResponseContainsContractFields(t *testing.T) {
	service := newGovernanceInfoService(t, authWithProviders(t, common.GitHub), newStaticSettings(instancesettings.Defaults()))
	api := NewInfoApi(service)

	rr := httptest.NewRecorder()
	api.GetInfo(rr, technical_helper.NewTestRequestBuilder(http.MethodGet, "/info", nil).Request())

	require.Equal(t, http.StatusOK, rr.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))

	assert.Equal(t, true, body["allowAnonymousJoin"])
	assert.Equal(t, map[string]any{
		"accessPolicy":          "PUBLIC",
		"showAuthors":           true,
		"showNotesOfOtherUsers": true,
		"showNoteReactions":     true,
		"allowStacking":         true,
	}, body["boardDefaults"])
	assert.Equal(t, []any{"PUBLIC", "BY_INVITE", "BY_PASSPHRASE"}, body["allowedAccessPolicies"])
	assert.Equal(t, []any{map[string]any{"id": "github", "type": "GITHUB"}}, body["loginProviders"])
	assert.Equal(t, []any{"GITHUB"}, body["authProvider"])
	for _, legacyField := range []string{"anonymousLoginDisabled", "allowAnonymousCustomTemplates", "allowAnonymousBoardCreation", "allowAnonymousHistory", "serverTime", "feedbackEnabled"} {
		assert.Contains(t, body, legacyField)
	}
}

func TestLoginMethodChecker(t *testing.T) {
	tests := []struct {
		name       string
		configured []common.AccountType
		expected   bool
	}{
		{name: "no configured provider", configured: nil, expected: false},
		{name: "one configured provider", configured: []common.AccountType{common.Microsoft}, expected: true},
		{name: "several configured providers", configured: []common.AccountType{common.Google, common.TypeOIDC}, expected: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checker := NewLoginMethodChecker(authWithProviders(t, tt.configured...))

			assert.Equal(t, tt.expected, checker.HasActiveLoginProvider(t.Context()))
		})
	}
}
