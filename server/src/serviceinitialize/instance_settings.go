package serviceinitialize

import (
	"context"
	"fmt"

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
	initial := instancesettings.InitialFromFlags(flags)
	if err := seeder.Seed(ctx, initial); err != nil {
		return nil, fmt.Errorf("unable to seed instance settings: %w", err)
	}

	explicit := make(map[instancesettings.Key]any)
	for flagName, key := range instancesettings.LegacyFlagKeys {
		if isSet(flagName) {
			explicit[key] = initial[key]
		}
	}
	if len(explicit) == 0 {
		return nil, nil
	}

	diverging, err := seeder.DivergingInitialValues(ctx, explicit)
	if err != nil {
		return nil, fmt.Errorf("unable to compare deprecated flags with instance settings: %w", err)
	}
	return diverging, nil
}
