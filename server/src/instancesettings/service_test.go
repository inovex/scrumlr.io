package instancesettings

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/timeprovider"
)

// fakeStore simulates the settings table behind the database mock.
type fakeStore struct {
	mu             sync.Mutex
	values         map[Key]json.RawMessage
	getAllCalls    int
	getAllErr      error
	upsertErr      error
	upserts        []map[Key]json.RawMessage
	insertIfAbsent []map[Key]json.RawMessage
}

func (s *fakeStore) setGetAllError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getAllErr = err
}

func (s *fakeStore) set(key Key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[key] = json.RawMessage(value)
}

func (s *fakeStore) loads() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.getAllCalls
}

func newStoreDatabase(t *testing.T, stored map[Key]string) (*MockSettingsDatabase, *fakeStore) {
	store := &fakeStore{values: map[Key]json.RawMessage{}}
	for key, value := range stored {
		store.values[key] = json.RawMessage(value)
	}

	db := NewMockSettingsDatabase(t)
	db.EXPECT().GetAll(mock.Anything).RunAndReturn(func(context.Context) (map[Key]json.RawMessage, error) {
		store.mu.Lock()
		defer store.mu.Unlock()
		store.getAllCalls++
		if store.getAllErr != nil {
			return nil, store.getAllErr
		}
		values := make(map[Key]json.RawMessage, len(store.values))
		for key, value := range store.values {
			values[key] = value
		}
		return values, nil
	}).Maybe()
	db.EXPECT().Upsert(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, values map[Key]json.RawMessage) error {
		store.mu.Lock()
		defer store.mu.Unlock()
		if store.upsertErr != nil {
			return store.upsertErr
		}
		store.upserts = append(store.upserts, values)
		for key, value := range values {
			store.values[key] = value
		}
		return nil
	}).Maybe()
	db.EXPECT().InsertIfAbsent(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, values map[Key]json.RawMessage) error {
		store.mu.Lock()
		defer store.mu.Unlock()
		store.insertIfAbsent = append(store.insertIfAbsent, values)
		for key, value := range values {
			if _, exists := store.values[key]; !exists {
				store.values[key] = value
			}
		}
		return nil
	}).Maybe()

	return db, store
}

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestClock(t *testing.T) (*timeprovider.MockTimeProvider, *testClock) {
	clock := &testClock{now: time.Date(2026, time.December, 4, 10, 0, 0, 0, time.UTC)}
	provider := timeprovider.NewMockTimeProvider(t)
	provider.EXPECT().Now().RunAndReturn(func() time.Time {
		clock.mu.Lock()
		defer clock.mu.Unlock()
		return clock.now
	}).Maybe()
	return provider, clock
}

func loginChecker(t *testing.T, hasProvider bool) *MockLoginMethodChecker {
	checker := NewMockLoginMethodChecker(t)
	checker.EXPECT().HasActiveLoginProvider(mock.Anything).Return(hasProvider).Maybe()
	return checker
}

func rawPatch(values map[string]string) map[string]json.RawMessage {
	patch := make(map[string]json.RawMessage, len(values))
	for key, value := range values {
		patch[key] = json.RawMessage(value)
	}
	return patch
}

func requireSettingsError(t *testing.T, err error, code ErrorCode) {
	t.Helper()
	var settingsErr *SettingsError
	require.ErrorAs(t, err, &settingsErr)
	assert.Equal(t, code, settingsErr.Code)
}

// --- Current ---

func TestCurrent_WithoutStoredValuesReturnsDefaults(t *testing.T) {
	db, _ := newStoreDatabase(t, nil)
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	assert.Equal(t, Defaults(), service.Current(context.Background()))
}

func TestCurrent_StoredValuesOverrideOnlyTheirKeys(t *testing.T) {
	db, _ := newStoreDatabase(t, map[Key]string{
		KeyAnonymousJoinEnabled:     `false`,
		KeyBoardDefaultAccessPolicy: `"BY_INVITE"`,
		KeyAllowedAccessPolicies:    `["BY_INVITE"]`,
	})
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	expected := Defaults()
	expected.AnonymousJoinEnabled = false
	expected.BoardDefaultAccessPolicy = AccessPolicyByInvite
	expected.AllowedAccessPolicies = []string{AccessPolicyByInvite}
	assert.Equal(t, expected, service.Current(context.Background()))
}

func TestCurrent_IgnoresUnknownKeysAndMalformedStoredValues(t *testing.T) {
	db, _ := newStoreDatabase(t, map[Key]string{
		"someRemovedSetting":             `true`,
		KeyAnonymousLoginEnabled:         `"not a bool"`,
		KeyAnonymousHistoryEnabled:       `true`,
		KeyBoardDefaultShowAuthors:       `null`,
		KeyBoardDefaultAccessPolicy:      `"EVERYONE"`,
		KeyBoardDefaultAllowStacking:     `{`,
		KeyAnonymousJoinEnabled:          `false`,
		KeyAllowedAccessPolicies:         `"PUBLIC"`,
		KeyBoardDefaultShowNoteReactions: `false`,
	})
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	expected := Defaults()
	expected.AnonymousHistoryEnabled = true
	expected.AnonymousJoinEnabled = false
	expected.BoardDefaultShowNoteReactions = false
	assert.Equal(t, expected, service.Current(context.Background()))
}

func TestCurrent_DatabaseErrorBeforeFirstLoadReturnsDefaults(t *testing.T) {
	db, store := newStoreDatabase(t, nil)
	store.setGetAllError(errors.New("connection refused"))
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	assert.Equal(t, Defaults(), service.Current(context.Background()))
}

func TestCurrent_ServesCachedValuesWithinTTL(t *testing.T) {
	db, store := newStoreDatabase(t, map[Key]string{KeyAnonymousHistoryEnabled: `true`})
	clock, now := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	assert.True(t, service.Current(context.Background()).AnonymousHistoryEnabled)

	store.set(KeyAnonymousHistoryEnabled, `false`)
	now.advance(CacheTTL - time.Millisecond)

	assert.True(t, service.Current(context.Background()).AnonymousHistoryEnabled, "value changed by another replica must not be visible within the TTL")
	assert.Equal(t, 1, store.loads())
}

func TestCurrent_ReloadsAfterTTLExpired(t *testing.T) {
	db, store := newStoreDatabase(t, map[Key]string{KeyAnonymousHistoryEnabled: `true`})
	clock, now := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	assert.True(t, service.Current(context.Background()).AnonymousHistoryEnabled)

	store.set(KeyAnonymousHistoryEnabled, `false`)
	now.advance(CacheTTL)

	assert.False(t, service.Current(context.Background()).AnonymousHistoryEnabled)
	assert.Equal(t, 2, store.loads())
}

func TestCurrent_DatabaseErrorAfterTTLReturnsLastLoadedValues(t *testing.T) {
	db, store := newStoreDatabase(t, map[Key]string{
		KeyAnonymousLoginEnabled:           `false`,
		KeyAnonymousCustomTemplatesEnabled: `true`,
	})
	clock, now := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))
	loaded := service.Current(context.Background())

	store.setGetAllError(errors.New("connection refused"))
	now.advance(CacheTTL + time.Second)

	current := service.Current(context.Background())
	assert.Equal(t, loaded, current)
	assert.False(t, current.AnonymousLoginEnabled, "must not fall back to defaults when a valid value was loaded before")
	assert.Equal(t, 2, store.loads(), "must try to reload after the TTL")
}

func TestCurrent_ModifyingReturnedPoliciesDoesNotChangeCachedValue(t *testing.T) {
	db, _ := newStoreDatabase(t, nil)
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	first := service.Current(context.Background())
	first.AllowedAccessPolicies[0] = "MUTATED"

	assert.Equal(t, Defaults().AllowedAccessPolicies, service.Current(context.Background()).AllowedAccessPolicies)
}

// --- Seed ---

func TestSeed_InsertsOnlyKeysWithoutStoredValue(t *testing.T) {
	db, store := newStoreDatabase(t, map[Key]string{KeyAnonymousLoginEnabled: `true`})
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	err := service.Seed(context.Background(), map[Key]any{
		KeyAnonymousLoginEnabled:         false,
		KeyAnonymousBoardCreationEnabled: false,
	})

	require.NoError(t, err)
	require.Len(t, store.insertIfAbsent, 1)
	inserted := store.insertIfAbsent[0]
	assert.Len(t, inserted, 1)
	assert.JSONEq(t, `false`, string(inserted[KeyAnonymousBoardCreationEnabled]))
	assert.JSONEq(t, `true`, string(store.values[KeyAnonymousLoginEnabled]), "stored value must be kept")
	assert.Empty(t, store.upserts, "seeding must never overwrite")
}

func TestSeed_WritesNothingWhenAllKeysAreStored(t *testing.T) {
	db, store := newStoreDatabase(t, map[Key]string{
		KeyAnonymousLoginEnabled:         `false`,
		KeyAnonymousBoardCreationEnabled: `true`,
	})
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	err := service.Seed(context.Background(), map[Key]any{
		KeyAnonymousLoginEnabled:         true,
		KeyAnonymousBoardCreationEnabled: false,
	})

	require.NoError(t, err)
	for _, inserted := range store.insertIfAbsent {
		assert.Empty(t, inserted)
	}
	assert.JSONEq(t, `false`, string(store.values[KeyAnonymousLoginEnabled]))
	assert.JSONEq(t, `true`, string(store.values[KeyAnonymousBoardCreationEnabled]))
}

func TestSeed_SeededValuesBecomeEffective(t *testing.T) {
	db, _ := newStoreDatabase(t, nil)
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	require.NoError(t, service.Seed(context.Background(), InitialFromFlags(LegacyFlags{DisableAnonymousLogin: true, AllowAnonymousBoardCreation: true})))

	assert.False(t, service.Current(context.Background()).AnonymousLoginEnabled)
}

func TestSeed_RejectsUnknownKeyOrWrongType(t *testing.T) {
	tests := []struct {
		name    string
		initial map[Key]any
	}{
		{"unknown key", map[Key]any{"anonymousEverythingEnabled": true}},
		{"wrong type", map[Key]any{KeyAnonymousLoginEnabled: "yes"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, store := newStoreDatabase(t, nil)
			clock, _ := newTestClock(t)
			service := NewService(db, clock, loginChecker(t, false))

			err := service.Seed(context.Background(), tt.initial)

			requireSettingsError(t, err, CodeInvalidSetting)
			assert.Empty(t, store.values)
		})
	}
}

func TestSeed_DatabaseReadErrorIsReturned(t *testing.T) {
	db, store := newStoreDatabase(t, nil)
	store.setGetAllError(errors.New("connection refused"))
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	err := service.Seed(context.Background(), map[Key]any{KeyAnonymousLoginEnabled: true})

	assert.Error(t, err)
}

func TestDivergingInitialValues_ReportsOnlyExplicitValuesThatDifferFromStoredOnes(t *testing.T) {
	db, _ := newStoreDatabase(t, map[Key]string{
		KeyAnonymousLoginEnabled:           `false`,
		KeyAnonymousBoardCreationEnabled:   `true`,
		KeyAnonymousCustomTemplatesEnabled: `true`,
	})
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	diverging, err := service.DivergingInitialValues(context.Background(), map[Key]any{
		KeyAnonymousLoginEnabled:           true,  // differs
		KeyAnonymousBoardCreationEnabled:   true,  // equal
		KeyAnonymousCustomTemplatesEnabled: false, // differs
		KeyAnonymousHistoryEnabled:         true,  // no stored value
	})

	require.NoError(t, err)
	assert.Equal(t, []Key{KeyAnonymousCustomTemplatesEnabled, KeyAnonymousLoginEnabled}, diverging)
}

// --- Update ---

func TestUpdate_WritesOnlyPatchedKeysAndReturnsResultingState(t *testing.T) {
	db, store := newStoreDatabase(t, map[Key]string{KeyAnonymousHistoryEnabled: `true`})
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	result, err := service.Update(context.Background(), rawPatch(map[string]string{
		"anonymousJoinEnabled":    `false`,
		"boardDefaultShowAuthors": `false`,
	}), uuid.New())

	require.NoError(t, err)
	require.Len(t, store.upserts, 1, "all patched keys must be written in one atomic call")
	written := store.upserts[0]
	assert.Len(t, written, 2)
	assert.JSONEq(t, `false`, string(written[KeyAnonymousJoinEnabled]))
	assert.JSONEq(t, `false`, string(written[KeyBoardDefaultShowAuthors]))

	expected := Defaults()
	expected.AnonymousHistoryEnabled = true
	expected.AnonymousJoinEnabled = false
	expected.BoardDefaultShowAuthors = false
	assert.Equal(t, expected, result)
}

func TestUpdate_InvalidatesCacheImmediately(t *testing.T) {
	db, _ := newStoreDatabase(t, nil)
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))
	require.False(t, service.Current(context.Background()).AnonymousHistoryEnabled)

	_, err := service.Update(context.Background(), rawPatch(map[string]string{"anonymousHistoryEnabled": `true`}), uuid.New())

	require.NoError(t, err)
	assert.True(t, service.Current(context.Background()).AnonymousHistoryEnabled, "own write must be visible without waiting for the TTL")
}

func TestUpdate_ValidatesAgainstStoredStateNotStaleCache(t *testing.T) {
	db, store := newStoreDatabase(t, nil)
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))
	service.Current(context.Background()) // caches the defaults

	// another replica restricted the allowed policies in the meantime
	store.set(KeyAllowedAccessPolicies, `["BY_INVITE"]`)
	store.set(KeyBoardDefaultAccessPolicy, `"BY_INVITE"`)

	_, err := service.Update(context.Background(), rawPatch(map[string]string{"boardDefaultAccessPolicy": `"PUBLIC"`}), uuid.New())

	requireSettingsError(t, err, CodeDefaultPolicyNotAllowed)
	assert.Empty(t, store.upserts)
}

func TestUpdate_InvalidPatchIsRejectedAndNothingIsWritten(t *testing.T) {
	tests := []struct {
		name  string
		patch map[string]string
	}{
		{"unknown key", map[string]string{"anonymousEverythingEnabled": `true`}},
		{"unknown key next to a valid key", map[string]string{"anonymousJoinEnabled": `false`, "unknownKey": `true`}},
		{"string for a bool setting", map[string]string{"anonymousJoinEnabled": `"false"`}},
		{"number for a bool setting", map[string]string{"anonymousJoinEnabled": `0`}},
		{"null value", map[string]string{"anonymousHistoryEnabled": `null`}},
		{"null next to a valid key", map[string]string{"anonymousJoinEnabled": `false`, "boardDefaultShowAuthors": `null`}},
		{"unknown access policy as default", map[string]string{"boardDefaultAccessPolicy": `"EVERYONE"`}},
		{"lower case access policy as default", map[string]string{"boardDefaultAccessPolicy": `"public"`}},
		{"bool for the default access policy", map[string]string{"boardDefaultAccessPolicy": `true`}},
		{"unknown access policy in allowed list", map[string]string{"allowedAccessPolicies": `["PUBLIC","EVERYONE"]`}},
		{"string instead of allowed list", map[string]string{"allowedAccessPolicies": `"PUBLIC"`}},
		{"null inside allowed list", map[string]string{"allowedAccessPolicies": `["PUBLIC",null]`}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, store := newStoreDatabase(t, nil)
			clock, _ := newTestClock(t)
			service := NewService(db, clock, loginChecker(t, true))

			_, err := service.Update(context.Background(), rawPatch(tt.patch), uuid.New())

			requireSettingsError(t, err, CodeInvalidSetting)
			assert.Empty(t, store.upserts)
			assert.Empty(t, store.values)
		})
	}
}

func TestUpdate_RuleViolationsAreRejectedAndNothingIsWritten(t *testing.T) {
	tests := []struct {
		name        string
		stored      map[Key]string
		hasProvider bool
		patch       map[string]string
		code        ErrorCode
	}{
		{
			name:        "disabling anonymous login without an active login provider",
			patch:       map[string]string{"anonymousLoginEnabled": `false`},
			hasProvider: false,
			code:        CodeNoLoginMethod,
		},
		{
			name:  "default policy that is not allowed",
			patch: map[string]string{"boardDefaultAccessPolicy": `"BY_INVITE"`, "allowedAccessPolicies": `["PUBLIC"]`},
			code:  CodeDefaultPolicyNotAllowed,
		},
		{
			name:   "default policy not in the stored allowed list",
			stored: map[Key]string{KeyAllowedAccessPolicies: `["PUBLIC","BY_PASSPHRASE"]`},
			patch:  map[string]string{"boardDefaultAccessPolicy": `"BY_INVITE"`},
			code:   CodeDefaultPolicyNotAllowed,
		},
		{
			name:   "allowed list that excludes the stored default policy",
			stored: map[Key]string{KeyBoardDefaultAccessPolicy: `"BY_INVITE"`, KeyAllowedAccessPolicies: `["BY_INVITE"]`},
			patch:  map[string]string{"allowedAccessPolicies": `["PUBLIC"]`},
			code:   CodeDefaultPolicyNotAllowed,
		},
		{
			name:  "empty allowed list",
			patch: map[string]string{"allowedAccessPolicies": `[]`},
			code:  CodeNoAllowedPolicy,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, store := newStoreDatabase(t, tt.stored)
			clock, _ := newTestClock(t)
			service := NewService(db, clock, loginChecker(t, tt.hasProvider))

			_, err := service.Update(context.Background(), rawPatch(tt.patch), uuid.New())

			requireSettingsError(t, err, tt.code)
			assert.Empty(t, store.upserts)
		})
	}
}

func TestUpdate_DisablingAnonymousLoginIsAllowedWithActiveLoginProvider(t *testing.T) {
	db, store := newStoreDatabase(t, nil)
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, true))

	result, err := service.Update(context.Background(), rawPatch(map[string]string{"anonymousLoginEnabled": `false`}), uuid.New())

	require.NoError(t, err)
	assert.False(t, result.AnonymousLoginEnabled)
	assert.Len(t, store.upserts, 1)
}

func TestUpdate_DisablingAnonymousLoginWithoutLoginCheckerIsRejected(t *testing.T) {
	db, store := newStoreDatabase(t, nil)
	clock, _ := newTestClock(t)
	service := NewService(db, clock, nil)

	_, err := service.Update(context.Background(), rawPatch(map[string]string{"anonymousLoginEnabled": `false`}), uuid.New())

	requireSettingsError(t, err, CodeNoLoginMethod)
	assert.Empty(t, store.upserts)
}

func TestUpdate_ConsistentChangeOfDefaultAndAllowedPoliciesInOnePatchSucceeds(t *testing.T) {
	db, store := newStoreDatabase(t, map[Key]string{
		KeyBoardDefaultAccessPolicy: `"BY_INVITE"`,
		KeyAllowedAccessPolicies:    `["BY_INVITE"]`,
	})
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	result, err := service.Update(context.Background(), rawPatch(map[string]string{
		"boardDefaultAccessPolicy": `"PUBLIC"`,
		"allowedAccessPolicies":    `["PUBLIC"]`,
	}), uuid.New())

	require.NoError(t, err)
	assert.Equal(t, AccessPolicyPublic, result.BoardDefaultAccessPolicy)
	assert.Equal(t, []string{AccessPolicyPublic}, result.AllowedAccessPolicies)
	require.Len(t, store.upserts, 1)
	assert.Len(t, store.upserts[0], 2)
}

func TestUpdate_DatabaseWriteErrorIsReturnedAndEffectiveSettingsStayUnchanged(t *testing.T) {
	db, store := newStoreDatabase(t, nil)
	store.upsertErr = errors.New("connection refused")
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))
	before := service.Current(context.Background())

	_, err := service.Update(context.Background(), rawPatch(map[string]string{"anonymousHistoryEnabled": `true`}), uuid.New())

	require.Error(t, err)
	var settingsErr *SettingsError
	assert.False(t, errors.As(err, &settingsErr), "a storage failure is not a validation error")
	assert.Equal(t, before, service.Current(context.Background()))
}

func TestUpdate_DatabaseReadErrorIsReturnedAndNothingIsWritten(t *testing.T) {
	db, store := newStoreDatabase(t, nil)
	store.setGetAllError(errors.New("connection refused"))
	clock, _ := newTestClock(t)
	service := NewService(db, clock, loginChecker(t, false))

	_, err := service.Update(context.Background(), rawPatch(map[string]string{"anonymousHistoryEnabled": `true`}), uuid.New())

	require.Error(t, err)
	assert.Empty(t, store.upserts)
}
