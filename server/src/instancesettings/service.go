package instancesettings

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/timeprovider"
)

// Service reads, caches, validates and stores the instance settings.
type Service struct {
	db     SettingsDatabase
	clock  timeprovider.TimeProvider
	logins LoginMethodChecker

	// writeMu serialises read-validate-write cycles of this instance.
	writeMu sync.Mutex

	mu        sync.Mutex
	cached    Effective
	hasCached bool
	fetchedAt time.Time
	fresh     bool
}

// NewService creates the settings service. logins may be nil if no login provider information is available.
func NewService(db SettingsDatabase, clock timeprovider.TimeProvider, logins LoginMethodChecker) *Service {
	return &Service{db: db, clock: clock, logins: logins}
}

// Current returns the effective settings. It never fails: on database errors it returns the last
// successfully loaded values, or the defaults if nothing was loaded yet.
func (s *Service) Current(ctx context.Context) Effective {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock.Now()
	if s.fresh && now.Sub(s.fetchedAt) < CacheTTL {
		return s.cachedCopy()
	}

	stored, err := s.db.GetAll(ctx)
	// Remember the attempt in both cases, so a failing database is not queried on every call.
	s.fetchedAt = now
	s.fresh = true
	if err != nil {
		logger.FromContext(ctx).Errorw("unable to load instance settings, using last known values", "err", err)
		return s.cachedCopy()
	}

	s.cached = effectiveFrom(ctx, stored)
	s.hasCached = true
	return s.cachedCopy()
}

// cachedCopy returns the cached settings (or the defaults) without sharing slices. Requires s.mu.
func (s *Service) cachedCopy() Effective {
	if !s.hasCached {
		return Defaults()
	}
	return s.cached.clone()
}

func (s *Service) store(effective Effective) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cached = effective.clone()
	s.hasCached = true
	s.fetchedAt = s.clock.Now()
	s.fresh = true
}

func (s *Service) invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fresh = false
}

// Update applies a partial patch atomically. Validation runs against the resulting complete state.
func (s *Service) Update(ctx context.Context, patch map[string]json.RawMessage, actor uuid.UUID) (Effective, error) {
	values := make(map[Key]json.RawMessage, len(patch))
	decoded := make(map[Key]any, len(patch))
	for _, name := range sortedKeys(patch) {
		key := Key(name)
		value, err := decodeValue(key, patch[name])
		if err != nil {
			return Effective{}, err
		}
		normalized, err := json.Marshal(value)
		if err != nil {
			return Effective{}, invalidSetting(key, "value cannot be encoded")
		}
		decoded[key] = value
		values[key] = normalized
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	stored, err := s.db.GetAll(ctx)
	if err != nil {
		return Effective{}, fmt.Errorf("unable to load instance settings: %w", err)
	}

	result := effectiveFrom(ctx, stored)
	for key, value := range decoded {
		result.set(key, value)
	}

	if err := s.validateRules(ctx, result); err != nil {
		return Effective{}, err
	}

	if len(values) > 0 {
		if err := s.db.Upsert(ctx, values); err != nil {
			return Effective{}, fmt.Errorf("unable to store instance settings: %w", err)
		}
	}

	s.store(result)
	keys := make([]Key, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	logger.FromContext(ctx).Infow("instance settings changed", "actor", actor, "keys", keys)

	return result.clone(), nil
}

func (s *Service) validateRules(ctx context.Context, e Effective) error {
	if len(e.AllowedAccessPolicies) == 0 {
		return &SettingsError{Code: CodeNoAllowedPolicy, Key: KeyAllowedAccessPolicies, Message: "at least one access policy must be allowed"}
	}
	if !slices.Contains(e.AllowedAccessPolicies, e.BoardDefaultAccessPolicy) {
		return &SettingsError{Code: CodeDefaultPolicyNotAllowed, Key: KeyBoardDefaultAccessPolicy, Message: "the default access policy must be one of the allowed access policies"}
	}
	if !e.AnonymousLoginEnabled && (s.logins == nil || !s.logins.HasActiveLoginProvider(ctx)) {
		return &SettingsError{Code: CodeNoLoginMethod, Key: KeyAnonymousLoginEnabled, Message: "anonymous login cannot be disabled without an active login provider"}
	}
	return nil
}

// Seed stores the initial values of all keys that do not have a stored value yet.
func (s *Service) Seed(ctx context.Context, initial map[Key]any) error {
	encoded, err := encodeInitial(initial)
	if err != nil {
		return err
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	stored, err := s.db.GetAll(ctx)
	if err != nil {
		return fmt.Errorf("unable to load instance settings: %w", err)
	}

	missing := make(map[Key]json.RawMessage)
	for key, value := range encoded {
		if _, exists := stored[key]; !exists {
			missing[key] = value
		}
	}
	if len(missing) == 0 {
		return nil
	}

	if err := s.db.InsertIfAbsent(ctx, missing); err != nil {
		return fmt.Errorf("unable to seed instance settings: %w", err)
	}
	s.invalidate()
	return nil
}

// DivergingInitialValues returns the keys (sorted) whose explicitly configured initial value differs from the stored value.
func (s *Service) DivergingInitialValues(ctx context.Context, explicit map[Key]any) ([]Key, error) {
	encoded, err := encodeInitial(explicit)
	if err != nil {
		return nil, err
	}

	stored, err := s.db.GetAll(ctx)
	if err != nil {
		return nil, fmt.Errorf("unable to load instance settings: %w", err)
	}

	diverging := make([]Key, 0)
	for key, value := range encoded {
		raw, exists := stored[key]
		if !exists {
			continue
		}
		storedValue, err := decodeValue(key, raw)
		if err != nil {
			// a malformed stored value is replaced by the default, so it differs from the configured value
			diverging = append(diverging, key)
			continue
		}
		configured, _ := decodeValue(key, value)
		if !reflect.DeepEqual(storedValue, configured) {
			diverging = append(diverging, key)
		}
	}
	slices.Sort(diverging)
	return diverging, nil
}

// encodeInitial validates initial values and returns their JSON representation.
func encodeInitial(initial map[Key]any) (map[Key]json.RawMessage, error) {
	encoded := make(map[Key]json.RawMessage, len(initial))
	for key, value := range initial {
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, invalidSetting(key, "value cannot be encoded")
		}
		if _, err := decodeValue(key, raw); err != nil {
			return nil, err
		}
		encoded[key] = raw
	}
	return encoded, nil
}

// effectiveFrom builds the effective settings from stored values. Unknown keys and malformed values are ignored.
func effectiveFrom(ctx context.Context, stored map[Key]json.RawMessage) Effective {
	effective := Defaults()
	for _, key := range AllKeys() {
		raw, exists := stored[key]
		if !exists {
			continue
		}
		value, err := decodeValue(key, raw)
		if err != nil {
			logger.FromContext(ctx).Warnw("ignoring malformed instance setting, using default", "key", key, "err", err)
			continue
		}
		effective.set(key, value)
	}
	return effective
}

func invalidSetting(key Key, message string) *SettingsError {
	return &SettingsError{Code: CodeInvalidSetting, Key: key, Message: message}
}

func isAccessPolicy(value string) bool {
	return value == AccessPolicyPublic || value == AccessPolicyByPassphrase || value == AccessPolicyByInvite
}

// decodeValue strictly decodes a JSON value for the given key. The result is a bool, string or []string.
func decodeValue(key Key, raw json.RawMessage) (any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, invalidSetting(key, "value must not be null")
	}

	switch key {
	case KeyAnonymousLoginEnabled,
		KeyAnonymousBoardCreationEnabled,
		KeyAnonymousJoinEnabled,
		KeyAnonymousCustomTemplatesEnabled,
		KeyAnonymousHistoryEnabled,
		KeyBoardDefaultShowAuthors,
		KeyBoardDefaultShowNotesOfOtherUsers,
		KeyBoardDefaultShowNoteReactions,
		KeyBoardDefaultAllowStacking:
		var value bool
		if err := json.Unmarshal(trimmed, &value); err != nil {
			return nil, invalidSetting(key, "value must be a boolean")
		}
		return value, nil
	case KeyBoardDefaultAccessPolicy:
		var value string
		if err := json.Unmarshal(trimmed, &value); err != nil || !isAccessPolicy(value) {
			return nil, invalidSetting(key, "value must be one of PUBLIC, BY_PASSPHRASE, BY_INVITE")
		}
		return value, nil
	case KeyAllowedAccessPolicies:
		var values []*string
		if err := json.Unmarshal(trimmed, &values); err != nil {
			return nil, invalidSetting(key, "value must be a list of access policies")
		}
		policies := make([]string, 0, len(values))
		for _, value := range values {
			if value == nil || !isAccessPolicy(*value) {
				return nil, invalidSetting(key, "value must only contain PUBLIC, BY_PASSPHRASE, BY_INVITE")
			}
			if !slices.Contains(policies, *value) {
				policies = append(policies, *value)
			}
		}
		return policies, nil
	default:
		return nil, invalidSetting(key, "unknown setting")
	}
}

// set assigns a value returned by decodeValue to the matching field.
func (e *Effective) set(key Key, value any) {
	switch key {
	case KeyAnonymousLoginEnabled:
		e.AnonymousLoginEnabled = value.(bool)
	case KeyAnonymousBoardCreationEnabled:
		e.AnonymousBoardCreationEnabled = value.(bool)
	case KeyAnonymousJoinEnabled:
		e.AnonymousJoinEnabled = value.(bool)
	case KeyAnonymousCustomTemplatesEnabled:
		e.AnonymousCustomTemplatesEnabled = value.(bool)
	case KeyAnonymousHistoryEnabled:
		e.AnonymousHistoryEnabled = value.(bool)
	case KeyBoardDefaultAccessPolicy:
		e.BoardDefaultAccessPolicy = value.(string)
	case KeyBoardDefaultShowAuthors:
		e.BoardDefaultShowAuthors = value.(bool)
	case KeyBoardDefaultShowNotesOfOtherUsers:
		e.BoardDefaultShowNotesOfOtherUsers = value.(bool)
	case KeyBoardDefaultShowNoteReactions:
		e.BoardDefaultShowNoteReactions = value.(bool)
	case KeyBoardDefaultAllowStacking:
		e.BoardDefaultAllowStacking = value.(bool)
	case KeyAllowedAccessPolicies:
		e.AllowedAccessPolicies = slices.Clone(value.([]string))
	}
}

func (e Effective) clone() Effective {
	e.AllowedAccessPolicies = slices.Clone(e.AllowedAccessPolicies)
	return e
}

func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
