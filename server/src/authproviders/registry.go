package authproviders

import (
	"context"
	"time"

	"uuid"

	"github.com/markbates/goth"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/crypto"
)

// OIDCConfig is everything needed to build the goth provider of a custom OIDC provider.
type OIDCConfig struct {
	// Slug is the goth provider name, it must equal the slug used in /login/{slug}.
	Slug         string
	ClientID     string
	ClientSecret string
	// RedirectURI is RedirectURIBase + slug + "/callback".
	RedirectURI  string
	DiscoveryURL string
	Scopes       []string
}

// BuildFunc builds the goth provider of a custom OIDC provider. It may do network calls (OIDC discovery)
// and is therefore never called while a lock is held or in a request path.
type BuildFunc func(ctx context.Context, config OIDCConfig) (goth.Provider, error)

// RegistryConfig configures a Registry.
type RegistryConfig struct {
	// Deployment are the providers configured by the deployment.
	Deployment []DeploymentProvider
	// Database holds the custom providers and the enabled state of the deployment providers.
	Database Database
	// Cipher decrypts the client secrets; nil if no encryption key is configured.
	Cipher *crypto.Cipher
	// RedirectURIBase is the start of the callback url, e.g. "https://scrumlr.example.com/api/login/".
	RedirectURIBase string
	// Build builds custom OIDC providers; nil uses NewOIDCProvider.
	Build BuildFunc
	// Use registers goth providers; nil uses goth.UseProviders. Providers are never removed from goth,
	// removed or disabled providers are blocked by the registry instead.
	Use func(providers ...goth.Provider)
}

// Registry is the thread-safe, in-process view of all login providers. It is kept in sync with the database
// by Reconcile, which compares against the full set of stored providers so that deleted providers disappear.
// OIDC discovery of new custom providers happens asynchronously and never blocks readers or Reconcile.
type Registry struct {
	config RegistryConfig
}

// NewRegistry creates a registry that knows the deployment providers. Custom providers appear after Reconcile.
func NewRegistry(config RegistryConfig) *Registry {
	return &Registry{config: config}
}

// DeploymentProvidersFrom lists the providers configured by the deployment, in display order.
func DeploymentProvidersFrom(a auth.Auth) []DeploymentProvider {
	panic("not implemented")
}

// NewOIDCProvider is the default BuildFunc. It runs the OIDC discovery and names the provider after the slug.
func NewOIDCProvider(ctx context.Context, config OIDCConfig) (goth.Provider, error) {
	panic("not implemented")
}

// Reconcile loads all stored providers and deployment states and applies them. It returns without waiting
// for the discovery of new or changed custom providers. On a database error the last known state is kept.
func (r *Registry) Reconcile(ctx context.Context) error {
	panic("not implemented")
}

// Run reconciles every interval until the context is done.
func (r *Registry) Run(ctx context.Context, interval time.Duration) {
	panic("not implemented")
}

// List returns all providers: deployment providers in display order, then custom providers by creation time.
func (r *Registry) List() []Provider {
	panic("not implemented")
}

// Get returns the provider with the slug, regardless of its state.
func (r *Registry) Get(slug string) (Provider, bool) {
	panic("not implemented")
}

// GetByID returns the provider with the id (custom providers and the deployment OIDC provider).
func (r *Registry) GetByID(id uuid.UUID) (Provider, bool) {
	panic("not implemented")
}

// Resolve returns the provider if it can be used to sign in right now: it is enabled and its status is OK.
func (r *Registry) Resolve(slug string) (Provider, bool) {
	panic("not implemented")
}

// HasActiveLoginProvider reports whether at least one provider is enabled, regardless of its status, so that a
// provider whose discovery is still running after a restart counts. It implements
// instancesettings.LoginMethodChecker.
func (r *Registry) HasActiveLoginProvider(ctx context.Context) bool {
	panic("not implemented")
}
