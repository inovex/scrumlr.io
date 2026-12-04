package serviceinitialize

import (
	"context"
	"errors"

	"scrumlr.io/server/instancesettings"
)

// InstanceSettingsSeeder stores initial setting values and compares configured values with the stored ones.
// It is implemented by *instancesettings.Service.
type InstanceSettingsSeeder interface {
	Seed(ctx context.Context, initial map[instancesettings.Key]any) error
	DivergingInitialValues(ctx context.Context, explicit map[instancesettings.Key]any) ([]instancesettings.Key, error)
}

// SeedInstanceSettings stores the values of the deprecated deployment flags as initial instance settings.
// Settings that are already stored keep their value. It returns the settings whose flag was explicitly set
// (isSet reports this per flag name) but differs from the stored value, so the caller can warn that the flag is ignored.
func SeedInstanceSettings(ctx context.Context, seeder InstanceSettingsSeeder, flags instancesettings.LegacyFlags, isSet func(flagName string) bool) ([]instancesettings.Key, error) {
	return nil, errors.New("not implemented")
}
