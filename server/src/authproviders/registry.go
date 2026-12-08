package authproviders

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"uuid"

	"github.com/markbates/goth"
	oidc "github.com/markbates/goth/providers/openidConnect"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/common"
	"scrumlr.io/server/crypto"
	"scrumlr.io/server/logger"
)

const (
	// buildTimeout limits the setup of a custom provider (decryption and OIDC discovery).
	buildTimeout = 30 * time.Second
	// buildRetryInterval is the time after which a failed setup of an unchanged provider is tried again.
	buildRetryInterval = time.Minute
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
	// Egress limits the addresses the discovery and the login requests may connect to.
	Egress EgressPolicy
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
	// Egress limits the addresses custom providers may be reached at.
	Egress EgressPolicy
}

// fingerprint identifies the configuration a goth provider was built from. A changed fingerprint (e.g. a provider
// that was deleted and created again with the same slug) requires a new build.
type fingerprint struct {
	id              uuid.UUID
	discoveryURL    string
	clientID        string
	clientSecretEnc string
	scopes          string
}

// customEntry is the state of a custom provider in the registry.
type customEntry struct {
	provider    Provider
	fingerprint fingerprint
	// ready is true once the goth provider was built and registered for the fingerprint.
	ready bool
	// building is true while a build for the fingerprint runs.
	building bool
	// failedAt is the time of the last failed build, zero if it did not fail.
	failedAt time.Time
}

// Registry is the thread-safe, in-process view of all login providers. It is kept in sync with the database
// by Reconcile, which compares against the full set of stored providers so that deleted providers disappear.
// OIDC discovery of new custom providers happens asynchronously and never blocks readers or Reconcile.
type Registry struct {
	config RegistryConfig
	build  BuildFunc
	use    func(providers ...goth.Provider)
	now    func() time.Time

	mu sync.RWMutex
	// deployment holds the deployment providers in display order.
	deployment []Provider
	// custom holds the custom providers in creation order.
	custom []*customEntry
	// generation is increased by every change applied by this replica, so that a Reconcile that loaded the
	// database before the change does not overwrite it with older data.
	generation uint64
}

// NewRegistry creates a registry that knows the deployment providers. Custom providers appear after Reconcile.
func NewRegistry(config RegistryConfig) *Registry {
	r := &Registry{config: config, build: config.Build, use: config.Use, now: time.Now}
	if r.build == nil {
		r.build = NewOIDCProvider
	}
	if r.use == nil {
		r.use = goth.UseProviders
	}

	deployment := slices.Clone(config.Deployment)
	slices.SortStableFunc(deployment, func(a, b DeploymentProvider) int {
		return slices.Index(DeploymentTypes, a.Type) - slices.Index(DeploymentTypes, b.Type)
	})
	for _, d := range deployment {
		p := Provider{
			Slug:    deploymentSlug(d),
			Type:    d.Type,
			Source:  SourceDeployment,
			Enabled: true,
			Status:  StatusOK,
		}
		if d.Type == common.TypeOIDC {
			p.ID = DeploymentOIDCProviderID
		}
		if d.Err != nil {
			p.Status = StatusError
			p.StatusMessage = d.Err.Error()
		}
		r.deployment = append(r.deployment, p)
	}
	return r
}

func deploymentSlug(d DeploymentProvider) string {
	return strings.ToLower(string(d.Type))
}

// DeploymentProvidersFrom lists the providers configured by the deployment, in display order.
func DeploymentProvidersFrom(a auth.Auth) []DeploymentProvider {
	providers := make([]DeploymentProvider, 0, len(DeploymentTypes))
	for _, accountType := range DeploymentTypes {
		if a.Exists(accountType) {
			providers = append(providers, DeploymentProvider{Type: accountType, Err: a.ProviderError(accountType)})
		}
	}
	return providers
}

// NewOIDCProvider is the default BuildFunc. It runs the OIDC discovery and names the provider after the slug.
// The discovery uses the same restrictions as the connection test (https only, egress policy, no redirects, timeout,
// size limit); the requests of the login (token, user info) are limited by the egress policy as well.
func NewOIDCProvider(ctx context.Context, config OIDCConfig) (goth.Provider, error) {
	document, err := NewDiscoverer(config.Egress).fetch(ctx, config.DiscoveryURL)
	if err != nil {
		return nil, err
	}
	provider, err := oidc.NewCustomisedURL(
		config.ClientID,
		config.ClientSecret,
		config.RedirectURI,
		document.AuthorizationEndpoint,
		document.TokenEndpoint,
		document.Issuer,
		document.UserInfoEndpoint,
		document.EndSessionEndpoint,
		config.Scopes...,
	)
	if err != nil {
		return nil, err
	}
	provider.HTTPClient = config.Egress.Client(loginRequestTimeout, true)
	provider.SetName(config.Slug)
	return provider, nil
}

// loginRequestTimeout limits the requests to a custom provider during a login.
const loginRequestTimeout = 15 * time.Second

// Reconcile loads all stored providers and deployment states and applies them. It returns without waiting
// for the discovery of new or changed custom providers. On a database error the last known state is kept.
func (r *Registry) Reconcile(ctx context.Context) error {
	r.mu.RLock()
	generation := r.generation
	r.mu.RUnlock()

	if r.config.Database == nil {
		return nil
	}
	states, err := r.config.Database.ListDeploymentStates(ctx)
	if err != nil {
		return err
	}
	stored, err := r.config.Database.ListProviders(ctx)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.generation != generation {
		// this replica changed a provider while the database was read; the next reconcile picks up both
		return nil
	}

	enabled := make(map[string]bool, len(states))
	for _, state := range states {
		enabled[state.Slug] = state.Enabled
	}
	for i := range r.deployment {
		state, ok := enabled[r.deployment[i].Slug]
		r.deployment[i].Enabled = !ok || state
	}

	slices.SortStableFunc(stored, func(a, b DatabaseProvider) int { return a.CreatedAt.Compare(b.CreatedAt) })
	custom := make([]*customEntry, 0, len(stored))
	for _, row := range stored {
		custom = append(custom, r.mergeLocked(row))
	}
	r.custom = custom
	return nil
}

// Run reconciles every interval until the context is done.
func (r *Registry) Run(ctx context.Context, interval time.Duration) {
	reconcile := func() {
		if err := r.Reconcile(ctx); err != nil && ctx.Err() == nil {
			logger.FromContext(ctx).Warnw("unable to load the login providers, keeping the last known state", "err", err)
		}
	}
	reconcile()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			reconcile()
		}
	}
}

// List returns all providers: deployment providers in display order, then custom providers by creation time.
func (r *Registry) List() []Provider {
	r.mu.RLock()
	defer r.mu.RUnlock()
	providers := make([]Provider, 0, len(r.deployment)+len(r.custom))
	for _, p := range r.deployment {
		providers = append(providers, copyProvider(p))
	}
	for _, entry := range r.custom {
		providers = append(providers, copyProvider(entry.provider))
	}
	return providers
}

// Get returns the provider with the slug, regardless of its state.
func (r *Registry) Get(slug string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if p, ok := r.deploymentLocked(slug); ok {
		return copyProvider(p), true
	}
	if entry := r.customLocked(slug); entry != nil {
		return copyProvider(entry.provider), true
	}
	return Provider{}, false
}

// GetByID returns the provider with the id (custom providers and the deployment OIDC provider).
func (r *Registry) GetByID(id uuid.UUID) (Provider, bool) {
	if id == uuid.Nil() {
		return Provider{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.deployment {
		if p.ID == id {
			return copyProvider(p), true
		}
	}
	for _, entry := range r.custom {
		if entry.provider.ID == id {
			return copyProvider(entry.provider), true
		}
	}
	return Provider{}, false
}

// Resolve returns the provider if it can be used to sign in right now: it is enabled, its status is OK and, for
// custom providers, its setup (OIDC discovery) has finished.
func (r *Registry) Resolve(slug string) (Provider, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if p, ok := r.deploymentLocked(slug); ok {
		if usableDeployment(p) {
			return copyProvider(p), true
		}
		return Provider{}, false
	}
	if entry := r.customLocked(slug); entry != nil && entry.usable() {
		return copyProvider(entry.provider), true
	}
	return Provider{}, false
}

// HasActiveLoginProvider reports whether at least one provider can be used to sign in right now, by the same rule
// as Resolve: providers with status ERROR and custom providers whose setup is still running do not count.
// It implements instancesettings.LoginMethodChecker.
func (r *Registry) HasActiveLoginProvider(_ context.Context) bool {
	return r.hasUsableProviderExcept("")
}

// hasUsableProviderExcept reports whether a provider other than the slug can be used to sign in right now.
func (r *Registry) hasUsableProviderExcept(slug string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, p := range r.deployment {
		if p.Slug != slug && usableDeployment(p) {
			return true
		}
	}
	for _, entry := range r.custom {
		if entry.provider.Slug != slug && entry.usable() {
			return true
		}
	}
	return false
}

func usableDeployment(p Provider) bool {
	return p.Enabled && p.Status == StatusOK
}

// usable is true if the custom provider is enabled and its goth provider is built and registered.
func (e *customEntry) usable() bool {
	return e.provider.Enabled && e.ready && e.provider.Status == StatusOK
}

// setDeploymentEnabled applies a stored state of a deployment provider to this replica right away.
func (r *Registry) setDeploymentEnabled(slug string, enabled bool) (Provider, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.deployment {
		if r.deployment[i].Slug == slug {
			r.generation++
			r.deployment[i].Enabled = enabled
			return copyProvider(r.deployment[i]), true
		}
	}
	return Provider{}, false
}

// upsertCustom applies a stored custom provider to this replica right away.
func (r *Registry) upsertCustom(row DatabaseProvider) Provider {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.generation++
	entry := r.mergeLocked(row)
	index := slices.IndexFunc(r.custom, func(e *customEntry) bool { return e.provider.Slug == row.Slug })
	if index >= 0 {
		r.custom[index] = entry
	} else {
		r.custom = append(r.custom, entry)
		slices.SortStableFunc(r.custom, func(a, b *customEntry) int {
			return a.provider.CreatedAt.Compare(b.provider.CreatedAt)
		})
	}
	return copyProvider(entry.provider)
}

// removeCustom removes a deleted custom provider from this replica right away.
func (r *Registry) removeCustom(slug string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.generation++
	r.custom = slices.DeleteFunc(r.custom, func(e *customEntry) bool { return e.provider.Slug == slug })
}

// mergeLocked returns the entry for a stored provider. The build state is kept while the configuration is unchanged,
// otherwise the entry starts over. A build is started for enabled providers that are not ready.
// The caller must hold the write lock.
func (r *Registry) mergeLocked(row DatabaseProvider) *customEntry {
	fp := fingerprint{
		id:              row.ID,
		discoveryURL:    row.DiscoveryURL,
		clientID:        row.ClientID,
		clientSecretEnc: string(row.ClientSecretEnc),
		scopes:          row.Scopes,
	}
	displayName := row.DisplayName
	provider := Provider{
		ID:              row.ID,
		Slug:            row.Slug,
		Type:            common.TypeOIDC,
		DisplayName:     &displayName,
		Source:          SourceDatabase,
		Enabled:         row.Enabled,
		Status:          StatusOK,
		DiscoveryURL:    row.DiscoveryURL,
		ClientID:        row.ClientID,
		HasClientSecret: len(row.ClientSecretEnc) > 0,
		CreatedAt:       row.CreatedAt,
	}

	entry := &customEntry{provider: provider, fingerprint: fp}
	if existing := r.customLocked(row.Slug); existing != nil && existing.fingerprint == fp {
		entry.ready = existing.ready
		entry.building = existing.building
		entry.failedAt = existing.failedAt
		entry.provider.Status = existing.provider.Status
		entry.provider.StatusMessage = existing.provider.StatusMessage
	}

	if entry.provider.Enabled && !entry.ready && !entry.building &&
		(entry.failedAt.IsZero() || r.now().Sub(entry.failedAt) >= buildRetryInterval) {
		entry.building = true
		go r.runBuild(row, fp)
	}
	return entry
}

// runBuild decrypts the secret and builds the goth provider without holding the lock. The result is only applied
// if the provider still has the configuration the build started with.
func (r *Registry) runBuild(row DatabaseProvider, fp fingerprint) {
	ctx, cancel := context.WithTimeout(context.Background(), buildTimeout)
	defer cancel()

	provider, err := r.buildProvider(ctx, row)

	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.customLocked(row.Slug)
	if entry == nil || entry.fingerprint != fp {
		// deleted or changed meanwhile; a newer build takes care of it
		return
	}
	entry.building = false
	if err != nil {
		entry.ready = false
		entry.failedAt = r.now()
		entry.provider.Status = StatusError
		entry.provider.StatusMessage = err.Error()
		logger.Get().Warnw("login provider cannot be used", "provider", row.Slug, "err", err)
		return
	}
	// registered under the lock, so that an outdated build can never replace a newer one in goth
	r.use(provider)
	entry.ready = true
	entry.failedAt = time.Time{}
	entry.provider.Status = StatusOK
	entry.provider.StatusMessage = ""
}

var errNoCipher = errors.New("no encryption key is configured, the client secret cannot be read")
var errNoRedirectURIBase = errors.New("no auth callback host is configured, the provider has no callback url")
var errSecretUnreadable = errors.New("the client secret cannot be decrypted, the encryption key may have changed")

func (r *Registry) buildProvider(ctx context.Context, row DatabaseProvider) (goth.Provider, error) {
	if r.config.Cipher == nil {
		return nil, errNoCipher
	}
	if r.config.RedirectURIBase == "" {
		return nil, errNoRedirectURIBase
	}
	secret, err := r.config.Cipher.Decrypt(row.ClientSecretEnc, row.ID[:])
	if err != nil {
		return nil, errSecretUnreadable
	}
	scopes := strings.Fields(row.Scopes)
	if len(scopes) == 0 {
		scopes = strings.Fields(DefaultScopes)
	}
	provider, err := r.build(ctx, OIDCConfig{
		Slug:         row.Slug,
		ClientID:     row.ClientID,
		ClientSecret: string(secret),
		RedirectURI:  r.config.RedirectURIBase + row.Slug + "/callback",
		DiscoveryURL: row.DiscoveryURL,
		Scopes:       scopes,
		Egress:       r.config.Egress,
	})
	if err != nil {
		return nil, err
	}
	if provider.Name() != row.Slug {
		provider.SetName(row.Slug)
	}
	return provider, nil
}

func (r *Registry) deploymentLocked(slug string) (Provider, bool) {
	for _, p := range r.deployment {
		if p.Slug == slug {
			return p, true
		}
	}
	return Provider{}, false
}

func (r *Registry) customLocked(slug string) *customEntry {
	for _, entry := range r.custom {
		if entry.provider.Slug == slug {
			return entry
		}
	}
	return nil
}

// copyProvider returns a copy that does not share the display name with the registry.
func copyProvider(p Provider) Provider {
	if p.DisplayName != nil {
		name := *p.DisplayName
		p.DisplayName = &name
	}
	return p
}
