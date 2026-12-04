package instancesettings

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"scrumlr.io/server/timeprovider"
)

// Service reads, caches, validates and stores the instance settings.
type Service struct{}

// NewService creates the settings service. logins may be nil if no login provider information is available.
func NewService(db SettingsDatabase, clock timeprovider.TimeProvider, logins LoginMethodChecker) *Service {
	panic("not implemented")
}

// Current returns the effective settings. It never fails: on database errors it returns the last
// successfully loaded values, or the defaults if nothing was loaded yet.
func (s *Service) Current(ctx context.Context) Effective {
	panic("not implemented")
}

// Update applies a partial patch atomically. Validation runs against the resulting complete state.
func (s *Service) Update(ctx context.Context, patch map[string]json.RawMessage, actor uuid.UUID) (Effective, error) {
	panic("not implemented")
}

// Seed stores the initial values of all keys that do not have a stored value yet.
func (s *Service) Seed(ctx context.Context, initial map[Key]any) error {
	panic("not implemented")
}

// DivergingInitialValues returns the keys (sorted) whose explicitly configured initial value differs from the stored value.
func (s *Service) DivergingInitialValues(ctx context.Context, explicit map[Key]any) ([]Key, error) {
	panic("not implemented")
}
