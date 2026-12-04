package authproviders

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/timeprovider"
)

// disableAnonymousLogin tries to disable anonymous login with the registry as the login method checker.
func disableAnonymousLogin(t *testing.T, registry *Registry) error {
	t.Helper()
	db := instancesettings.NewMockSettingsDatabase(t)
	db.EXPECT().GetAll(mock.Anything).Return(map[instancesettings.Key]json.RawMessage{}, nil).Maybe()
	db.EXPECT().Upsert(mock.Anything, mock.Anything).Return(nil).Maybe()
	settings := instancesettings.NewService(db, timeprovider.NewClock(), registry)

	_, err := settings.Update(t.Context(), map[string]json.RawMessage{
		string(instancesettings.KeyAnonymousLoginEnabled): json.RawMessage(`false`),
	}, uuid.New())
	return err
}

func TestInstanceSettings_DisablingAnonymousLoginIsRejectedWhenTheOnlyProviderHasAnError(t *testing.T) {
	registry := registryWith(t, newFakeDatabase(), 1,
		[]DeploymentProvider{{Type: common.TypeOIDC, Err: errors.New("discovery failed")}}, &recordingBuilder{})
	require.NoError(t, registry.Reconcile(t.Context()))

	err := disableAnonymousLogin(t, registry)

	var settingsErr *instancesettings.SettingsError
	require.ErrorAs(t, err, &settingsErr)
	assert.Equal(t, instancesettings.CodeNoLoginMethod, settingsErr.Code)
}

func TestInstanceSettings_DisablingAnonymousLoginIsRejectedWhileTheOnlyProviderIsSetUp(t *testing.T) {
	db := newFakeDatabase()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	registry := registryWith(t, db, 1, nil, &recordingBuilder{result: func(OIDCConfig) error { <-release; return nil }})
	storedCustomProvider(t, db, newTestCipher(t, 1), "slow", "https://slow.example/.well-known/openid-configuration", true)
	require.NoError(t, registry.Reconcile(t.Context()))

	err := disableAnonymousLogin(t, registry)

	var settingsErr *instancesettings.SettingsError
	require.ErrorAs(t, err, &settingsErr)
	assert.Equal(t, instancesettings.CodeNoLoginMethod, settingsErr.Code)
}

func TestInstanceSettings_DisablingAnonymousLoginIsAllowedWithAUsableProvider(t *testing.T) {
	registry := registryWith(t, newFakeDatabase(), 1, deployment(common.Google), &recordingBuilder{})
	require.NoError(t, registry.Reconcile(t.Context()))

	assert.NoError(t, disableAnonymousLogin(t, registry))
}

func TestSetEnabled_ProviderWhoseSetupIsRunningIsNoRemainingLoginMethod(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: deployment(common.Google)})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.builder.result = func(OIDCConfig) error { <-release; return nil }
	storedCustomProvider(t, f.db, f.cipher, "company-sso", "https://sso.example.com/.well-known/openid-configuration", true)
	f.reconcile(t)
	actor := f.users.admin(common.Microsoft)

	_, err := f.service.SetEnabled(t.Context(), actor, "google", false)

	requireProviderError(t, err, http.StatusUnprocessableEntity, CodeNoLoginMethod)
}

func TestSetEnabled_ProviderWithErrorIsNoRemainingLoginMethod(t *testing.T) {
	f := newServiceFixture(t, fixtureOptions{deployment: []DeploymentProvider{
		{Type: common.Google},
		{Type: common.TypeOIDC, Err: errors.New("discovery failed")},
	}})
	actor := f.users.admin(common.Microsoft)

	_, err := f.service.SetEnabled(t.Context(), actor, "google", false)

	requireProviderError(t, err, http.StatusUnprocessableEntity, CodeNoLoginMethod)
}
