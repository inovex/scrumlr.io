package instancesettings

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAllKeys_MatchContractOrder(t *testing.T) {
	assert.Equal(t, []Key{
		"anonymousLoginEnabled",
		"anonymousBoardCreationEnabled",
		"anonymousJoinEnabled",
		"anonymousCustomTemplatesEnabled",
		"anonymousHistoryEnabled",
		"boardDefaultAccessPolicy",
		"boardDefaultShowAuthors",
		"boardDefaultShowNotesOfOtherUsers",
		"boardDefaultShowNoteReactions",
		"boardDefaultAllowStacking",
		"allowedAccessPolicies",
	}, AllKeys())
}

func TestDefaults_MatchBehaviourOfUnconfiguredInstance(t *testing.T) {
	assert.Equal(t, Effective{
		AnonymousLoginEnabled:             true,
		AnonymousBoardCreationEnabled:     true,
		AnonymousJoinEnabled:              true,
		AnonymousCustomTemplatesEnabled:   false,
		AnonymousHistoryEnabled:           false,
		BoardDefaultAccessPolicy:          AccessPolicyPublic,
		BoardDefaultShowAuthors:           true,
		BoardDefaultShowNotesOfOtherUsers: true,
		BoardDefaultShowNoteReactions:     true,
		BoardDefaultAllowStacking:         true,
		AllowedAccessPolicies:             []string{AccessPolicyPublic, AccessPolicyByInvite, AccessPolicyByPassphrase},
	}, Defaults())
}

func TestDefaults_ReturnFreshPolicySliceOnEveryCall(t *testing.T) {
	first := Defaults()
	first.AllowedAccessPolicies[0] = "MUTATED"

	assert.Equal(t, AccessPolicyPublic, Defaults().AllowedAccessPolicies[0])
}

func TestEffective_JSONContainsExactlyAllKeys(t *testing.T) {
	raw, err := json.Marshal(Defaults())
	require.NoError(t, err)

	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &fields))

	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	expected := make([]string, 0)
	for _, key := range AllKeys() {
		expected = append(expected, string(key))
	}
	assert.ElementsMatch(t, expected, keys)
}

func TestInitialFromFlags_MapsLegacyFlagsIncludingInvertedAnonymousLogin(t *testing.T) {
	tests := []struct {
		name     string
		flags    LegacyFlags
		expected map[Key]any
	}{
		{
			name:  "flag defaults result in the built-in defaults",
			flags: LegacyFlags{DisableAnonymousLogin: false, AllowAnonymousBoardCreation: true, AllowAnonymousCustomTemplates: false, AllowAnonymousHistory: false},
			expected: map[Key]any{
				KeyAnonymousLoginEnabled:           true,
				KeyAnonymousBoardCreationEnabled:   true,
				KeyAnonymousCustomTemplatesEnabled: false,
				KeyAnonymousHistoryEnabled:         false,
			},
		},
		{
			name:  "disabled anonymous login turns anonymous login off",
			flags: LegacyFlags{DisableAnonymousLogin: true, AllowAnonymousBoardCreation: true},
			expected: map[Key]any{
				KeyAnonymousLoginEnabled:           false,
				KeyAnonymousBoardCreationEnabled:   true,
				KeyAnonymousCustomTemplatesEnabled: false,
				KeyAnonymousHistoryEnabled:         false,
			},
		},
		{
			name:  "allow flags are taken over unchanged",
			flags: LegacyFlags{DisableAnonymousLogin: false, AllowAnonymousBoardCreation: false, AllowAnonymousCustomTemplates: true, AllowAnonymousHistory: true},
			expected: map[Key]any{
				KeyAnonymousLoginEnabled:           true,
				KeyAnonymousBoardCreationEnabled:   false,
				KeyAnonymousCustomTemplatesEnabled: true,
				KeyAnonymousHistoryEnabled:         true,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, InitialFromFlags(tt.flags))
		})
	}
}

func TestLegacyFlagKeys_CoverExactlyTheKeysInitialisedFromFlags(t *testing.T) {
	initial := InitialFromFlags(LegacyFlags{})

	mapped := make([]Key, 0, len(LegacyFlagKeys))
	for _, key := range LegacyFlagKeys {
		mapped = append(mapped, key)
	}
	initialKeys := make([]Key, 0, len(initial))
	for key := range initial {
		initialKeys = append(initialKeys, key)
	}
	assert.ElementsMatch(t, initialKeys, mapped)
	assert.Equal(t, KeyAnonymousLoginEnabled, LegacyFlagKeys["disable-anonymous-login"])
}

func TestSettingsError_MapsCodeToHTTPStatus(t *testing.T) {
	tests := []struct {
		code   ErrorCode
		status int
	}{
		{CodeInvalidSetting, http.StatusBadRequest},
		{CodeNoLoginMethod, http.StatusUnprocessableEntity},
		{CodeDefaultPolicyNotAllowed, http.StatusUnprocessableEntity},
		{CodeNoAllowedPolicy, http.StatusUnprocessableEntity},
	}

	for _, tt := range tests {
		t.Run(string(tt.code), func(t *testing.T) {
			err := &SettingsError{Code: tt.code, Message: "rejected"}

			assert.Equal(t, tt.status, err.HTTPStatus())
			assert.NotEmpty(t, err.Error())
		})
	}
}
