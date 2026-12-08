package serviceinitialize

import (
	"bytes"
	"encoding/base64"
	"scrumlr.io/server/authproviders"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/cache"
	"scrumlr.io/server/common"
	"scrumlr.io/server/crypto"
	"scrumlr.io/server/encoder"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/users"
)

func TestNewSettingsCipher_WithoutKeyCustomProvidersAreUnavailable(t *testing.T) {
	cipher, err := NewSettingsCipher("")

	assert.NoError(t, err, "the server must start without an encryption key")
	assert.Nil(t, cipher)
}

func TestNewSettingsCipher_MalformedKeyIsAnErrorWithoutTheKey(t *testing.T) {
	cipher, err := NewSettingsCipher("c2hvcnQta2V5")

	assert.ErrorIs(t, err, crypto.ErrInvalidKey)
	assert.NotContains(t, err.Error(), "c2hvcnQta2V5")
	assert.Nil(t, cipher)
}

func TestNewSettingsCipher_ValidKey(t *testing.T) {
	cipher, err := NewSettingsCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{4}, 32)))

	require.NoError(t, err)
	assert.NotNil(t, cipher)
}

func TestInitializeLoginProviderRegistry_KnowsDeploymentProviders(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))
	authConfig := auth.NewMockAuth(t)
	authConfig.EXPECT().Exists(mock.Anything).RunAndReturn(func(accountType common.AccountType) bool {
		return accountType == common.Google
	})
	authConfig.EXPECT().ProviderError(common.Google).Return(nil)

	registry := initializer.InitializeLoginProviderRegistry(authConfig, nil, "", authproviders.EgressPolicy{})

	_, usable := registry.Resolve("google")
	assert.True(t, usable)
	assert.True(t, registry.HasActiveLoginProvider(t.Context()))
}

func TestInitializeLoginProviderService(t *testing.T) {
	initializer := NewServiceInitializer(nil, &realtime.Broker{}, &cache.Cache{}, encoder.NewMockPasswordEncoder(t))
	authConfig := auth.NewMockAuth(t)
	authConfig.EXPECT().Exists(mock.Anything).Return(false)
	registry := initializer.InitializeLoginProviderRegistry(authConfig, nil, "", authproviders.EgressPolicy{})

	service := initializer.InitializeLoginProviderService(registry, nil, "", instancesettings.NewMockSettingsService(t), users.NewMockUserService(t), authproviders.EgressPolicy{})

	assert.NotNil(t, service)
}
