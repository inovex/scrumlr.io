package serviceinitialize

import (
	"errors"

	"scrumlr.io/server/auth"
	"scrumlr.io/server/authproviders"
	"scrumlr.io/server/crypto"
	"scrumlr.io/server/instancesettings"
)

// NewSettingsCipher creates the cipher for secrets stored in the database from the base64 encoded key.
// Without a key it returns nil and no error: custom login providers are then not available.
// A malformed key is an error; the key itself is never part of the error.
func NewSettingsCipher(base64Key string) (*crypto.Cipher, error) {
	cipher, err := crypto.NewCipher(base64Key)
	if errors.Is(err, crypto.ErrNoKey) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return cipher, nil
}

// InitializeLoginProviderRegistry creates the registry of the login providers configured by the deployment and the
// custom providers stored in the database. cipher may be nil and redirectURIBase empty, then custom providers
// cannot be used. egress limits the addresses custom providers may be reached at.
func (init *ServiceInitializer) InitializeLoginProviderRegistry(authConfig auth.Auth, cipher *crypto.Cipher, redirectURIBase string, egress authproviders.EgressPolicy) *authproviders.Registry {
	return authproviders.NewRegistry(authproviders.RegistryConfig{
		Deployment:      authproviders.DeploymentProvidersFrom(authConfig),
		Database:        authproviders.NewDatabase(init.db),
		Cipher:          cipher,
		RedirectURIBase: redirectURIBase,
		Egress:          egress,
	})
}

// InitializeLoginProviderService creates the service behind /admin/providers.
func (init *ServiceInitializer) InitializeLoginProviderService(registry *authproviders.Registry, cipher *crypto.Cipher, redirectURIBase string, settings instancesettings.Reader, users authproviders.UserLookup, egress authproviders.EgressPolicy) *authproviders.Service {
	return authproviders.NewService(authproviders.ServiceConfig{
		Registry:        registry,
		Database:        authproviders.NewDatabase(init.db),
		Cipher:          cipher,
		RedirectURIBase: redirectURIBase,
		Settings:        settings,
		Users:           users,
		Discovery:       authproviders.NewDiscoverer(egress),
	})
}
