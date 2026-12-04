package serviceinitialize

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/instancesettings"
)

// the instance settings service is the production seeder
var _ InstanceSettingsSeeder = (*instancesettings.Service)(nil)

// recordingSeeder records the calls of SeedInstanceSettings in order.
type recordingSeeder struct {
	calls     []string
	seeded    map[instancesettings.Key]any
	compared  map[instancesettings.Key]any
	seedErr   error
	diverging []instancesettings.Key
}

func (s *recordingSeeder) Seed(_ context.Context, initial map[instancesettings.Key]any) error {
	s.calls = append(s.calls, "Seed")
	s.seeded = initial
	return s.seedErr
}

func (s *recordingSeeder) DivergingInitialValues(_ context.Context, explicit map[instancesettings.Key]any) ([]instancesettings.Key, error) {
	s.calls = append(s.calls, "DivergingInitialValues")
	s.compared = explicit
	return s.diverging, nil
}

func flagsSet(names ...string) func(string) bool {
	return func(name string) bool {
		for _, n := range names {
			if n == name {
				return true
			}
		}
		return false
	}
}

func TestSeedInstanceSettings_StoresFlagValuesWithInvertedLoginFlag(t *testing.T) {
	seeder := &recordingSeeder{}
	flags := instancesettings.LegacyFlags{
		DisableAnonymousLogin:         true,
		AllowAnonymousBoardCreation:   true,
		AllowAnonymousCustomTemplates: false,
		AllowAnonymousHistory:         true,
	}

	_, err := SeedInstanceSettings(t.Context(), seeder, flags, flagsSet())

	require.NoError(t, err)
	assert.Equal(t, map[instancesettings.Key]any{
		instancesettings.KeyAnonymousLoginEnabled:           false,
		instancesettings.KeyAnonymousBoardCreationEnabled:   true,
		instancesettings.KeyAnonymousCustomTemplatesEnabled: false,
		instancesettings.KeyAnonymousHistoryEnabled:         true,
	}, seeder.seeded)
}

func TestSeedInstanceSettings_DefaultFlagValuesSeedTodaysBehaviour(t *testing.T) {
	seeder := &recordingSeeder{}
	flags := instancesettings.LegacyFlags{AllowAnonymousBoardCreation: true}

	_, err := SeedInstanceSettings(t.Context(), seeder, flags, flagsSet())

	require.NoError(t, err)
	defaults := instancesettings.Defaults()
	assert.Equal(t, defaults.AnonymousLoginEnabled, seeder.seeded[instancesettings.KeyAnonymousLoginEnabled])
	assert.Equal(t, defaults.AnonymousBoardCreationEnabled, seeder.seeded[instancesettings.KeyAnonymousBoardCreationEnabled])
	assert.Equal(t, defaults.AnonymousCustomTemplatesEnabled, seeder.seeded[instancesettings.KeyAnonymousCustomTemplatesEnabled])
	assert.Equal(t, defaults.AnonymousHistoryEnabled, seeder.seeded[instancesettings.KeyAnonymousHistoryEnabled])
}

func TestSeedInstanceSettings_ComparesOnlyExplicitlySetFlagsAfterSeeding(t *testing.T) {
	seeder := &recordingSeeder{diverging: []instancesettings.Key{instancesettings.KeyAnonymousLoginEnabled}}
	flags := instancesettings.LegacyFlags{DisableAnonymousLogin: true, AllowAnonymousBoardCreation: true}

	diverging, err := SeedInstanceSettings(t.Context(), seeder, flags, flagsSet("disable-anonymous-login"))

	require.NoError(t, err)
	assert.Equal(t, []string{"Seed", "DivergingInitialValues"}, seeder.calls)
	assert.Equal(t, map[instancesettings.Key]any{instancesettings.KeyAnonymousLoginEnabled: false}, seeder.compared)
	assert.Equal(t, []instancesettings.Key{instancesettings.KeyAnonymousLoginEnabled}, diverging)
}

func TestSeedInstanceSettings_WithoutExplicitFlagsNothingDiverges(t *testing.T) {
	seeder := &recordingSeeder{}

	diverging, err := SeedInstanceSettings(t.Context(), seeder, instancesettings.LegacyFlags{AllowAnonymousBoardCreation: true}, flagsSet())

	require.NoError(t, err)
	assert.Empty(t, diverging)
	assert.Empty(t, seeder.compared)
}

func TestSeedInstanceSettings_SeedErrorStopsStartup(t *testing.T) {
	seedErr := errors.New("database unavailable")
	seeder := &recordingSeeder{seedErr: seedErr}

	_, err := SeedInstanceSettings(t.Context(), seeder, instancesettings.LegacyFlags{}, flagsSet("allow-anonymous-history"))

	assert.ErrorIs(t, err, seedErr)
	assert.Equal(t, []string{"Seed"}, seeder.calls)
}
