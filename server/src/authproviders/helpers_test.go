package authproviders

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/markbates/goth"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"
	"scrumlr.io/server/common"
	"scrumlr.io/server/crypto"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
)

const testRedirectURIBase = "https://scrumlr.example.com/api/login/"

// --- encryption ---

func newTestCipher(t *testing.T, fill byte) *crypto.Cipher {
	t.Helper()
	c, err := crypto.NewCipher(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{fill}, 32)))
	require.NoError(t, err)
	return c
}

func encryptSecret(t *testing.T, c *crypto.Cipher, id uuid.UUID, secret string) []byte {
	t.Helper()
	enc, err := c.Encrypt([]byte(secret), id[:])
	require.NoError(t, err)
	return enc
}

// --- database ---

// fakeDatabase is an in-memory Database whose content can be changed between reconciles, like another replica would.
type fakeDatabase struct {
	mu          sync.Mutex
	providers   map[string]DatabaseProvider
	states      map[string]DatabaseDeploymentState
	listErr     error
	writeErr    error
	listCalls   int
	createCalls int
	clock       time.Time
}

func newFakeDatabase() *fakeDatabase {
	return &fakeDatabase{
		providers: map[string]DatabaseProvider{},
		states:    map[string]DatabaseDeploymentState{},
		clock:     time.Date(2026, time.December, 4, 10, 0, 0, 0, time.UTC),
	}
}

func (d *fakeDatabase) tick() time.Time {
	d.clock = d.clock.Add(time.Second)
	return d.clock
}

func (d *fakeDatabase) ListProviders(_ context.Context) ([]DatabaseProvider, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.listCalls++
	if d.listErr != nil {
		return nil, d.listErr
	}
	result := make([]DatabaseProvider, 0, len(d.providers))
	for _, p := range d.providers {
		p.ClientSecretEnc = bytes.Clone(p.ClientSecretEnc)
		result = append(result, p)
	}
	slices.SortFunc(result, func(a, b DatabaseProvider) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return result, nil
}

func (d *fakeDatabase) ListDeploymentStates(_ context.Context) ([]DatabaseDeploymentState, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.listErr != nil {
		return nil, d.listErr
	}
	result := make([]DatabaseDeploymentState, 0, len(d.states))
	for _, s := range d.states {
		result = append(result, s)
	}
	return result, nil
}

func (d *fakeDatabase) SetDeploymentEnabled(_ context.Context, slug string, enabled bool) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.writeErr != nil {
		return d.writeErr
	}
	d.states[slug] = DatabaseDeploymentState{Slug: slug, Enabled: enabled, UpdatedAt: d.tick()}
	return nil
}

func (d *fakeDatabase) CreateProvider(_ context.Context, provider DatabaseProvider) (DatabaseProvider, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.createCalls++
	if d.writeErr != nil {
		return DatabaseProvider{}, d.writeErr
	}
	if _, exists := d.providers[provider.Slug]; exists {
		return DatabaseProvider{}, ErrSlugTaken
	}
	now := d.tick()
	provider.CreatedAt = now
	provider.UpdatedAt = now
	d.providers[provider.Slug] = provider
	return provider, nil
}

func (d *fakeDatabase) SetProviderEnabled(_ context.Context, slug string, enabled bool) (DatabaseProvider, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.writeErr != nil {
		return DatabaseProvider{}, d.writeErr
	}
	p, ok := d.providers[slug]
	if !ok {
		return DatabaseProvider{}, sql.ErrNoRows
	}
	p.Enabled = enabled
	p.UpdatedAt = d.tick()
	d.providers[slug] = p
	return p, nil
}

func (d *fakeDatabase) DeleteProvider(_ context.Context, slug string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.writeErr != nil {
		return d.writeErr
	}
	if _, ok := d.providers[slug]; !ok {
		return sql.ErrNoRows
	}
	delete(d.providers, slug)
	return nil
}

// put stores a custom provider directly, as if another replica had created it.
func (d *fakeDatabase) put(p DatabaseProvider) DatabaseProvider {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p.ID == (uuid.UUID{}) {
		p.ID = uuid.New()
	}
	now := d.tick()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	d.providers[p.Slug] = p
	return p
}

func (d *fakeDatabase) get(slug string) (DatabaseProvider, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	p, ok := d.providers[slug]
	return p, ok
}

func (d *fakeDatabase) state(slug string) (DatabaseDeploymentState, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.states[slug]
	return s, ok
}

func (d *fakeDatabase) setListErr(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.listErr = err
}

func (d *fakeDatabase) creates() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.createCalls
}

// storedCustomProvider stores an enabled custom provider with an encrypted secret.
func storedCustomProvider(t *testing.T, db *fakeDatabase, c *crypto.Cipher, slug, discoveryURL string, enabled bool) DatabaseProvider {
	t.Helper()
	id := uuid.New()
	return db.put(DatabaseProvider{
		ID:              id,
		Slug:            slug,
		DisplayName:     "Provider " + slug,
		DiscoveryURL:    discoveryURL,
		ClientID:        "client-" + slug,
		ClientSecretEnc: encryptSecret(t, c, id, "secret-of-"+slug),
		Scopes:          DefaultScopes,
		Enabled:         enabled,
	})
}

// --- goth providers ---

// fakeGothProvider is a goth.Provider without network access.
type fakeGothProvider struct {
	name string
}

func (p *fakeGothProvider) Name() string        { return p.name }
func (p *fakeGothProvider) SetName(name string) { p.name = name }
func (p *fakeGothProvider) BeginAuth(string) (goth.Session, error) {
	return nil, errors.New("not supported")
}
func (p *fakeGothProvider) UnmarshalSession(string) (goth.Session, error) {
	return nil, errors.New("not supported")
}
func (p *fakeGothProvider) FetchUser(goth.Session) (goth.User, error) {
	return goth.User{}, errors.New("not supported")
}
func (p *fakeGothProvider) Debug(bool) {}
func (p *fakeGothProvider) RefreshToken(string) (*oauth2.Token, error) {
	return nil, errors.New("not supported")
}
func (p *fakeGothProvider) RefreshTokenAvailable() bool { return false }

// recordingBuilder is a BuildFunc that records its calls. Without a result function it succeeds immediately.
type recordingBuilder struct {
	mu      sync.Mutex
	configs []OIDCConfig
	result  func(config OIDCConfig) error
}

func (b *recordingBuilder) build(_ context.Context, config OIDCConfig) (goth.Provider, error) {
	b.mu.Lock()
	b.configs = append(b.configs, config)
	result := b.result
	b.mu.Unlock()
	if result != nil {
		if err := result(config); err != nil {
			return nil, err
		}
	}
	return &fakeGothProvider{name: config.Slug}, nil
}

func (b *recordingBuilder) calls() []OIDCConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.configs)
}

// recordingUse records the providers handed to goth instead of registering them globally.
type recordingUse struct {
	mu    sync.Mutex
	names []string
}

func (u *recordingUse) use(providers ...goth.Provider) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, p := range providers {
		u.names = append(u.names, p.Name())
	}
}

// --- discovery servers ---

// allowLocalNetwork lets tests reach their httptest servers on the loopback address.
var allowLocalNetwork = EgressPolicy{AllowPrivateNetworks: true}

// discoveryDocument returns a valid discovery document for the server url.
func discoveryDocument(serverURL string) map[string]any {
	return map[string]any{
		"issuer":                 serverURL,
		"authorization_endpoint": serverURL + "/authorize",
		"token_endpoint":         serverURL + "/token",
		"userinfo_endpoint":      serverURL + "/userinfo",
		"jwks_uri":               serverURL + "/jwks",
	}
}

// newDiscoveryServer serves a valid discovery document at /.well-known/openid-configuration.
func newDiscoveryServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/.well-known/openid-configuration" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(discoveryDocument(server.URL))
	}))
	t.Cleanup(server.Close)
	return server, server.URL + "/.well-known/openid-configuration"
}

// newFailingDiscoveryServer answers every request with the status code.
func newFailingDiscoveryServer(t *testing.T, status int) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)
	return server.URL + "/.well-known/openid-configuration"
}

// --- settings and users ---

type staticSettings struct {
	mu        sync.Mutex
	effective instancesettings.Effective
}

func settingsWithAnonymousLogin(enabled bool) *staticSettings {
	e := instancesettings.Defaults()
	e.AnonymousLoginEnabled = enabled
	return &staticSettings{effective: e}
}

func (s *staticSettings) Current(_ context.Context) instancesettings.Effective {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effective
}

// fakeUsers knows the signed-in admins and the OIDC provider they sign in with.
type fakeUsers struct {
	mu        sync.Mutex
	users     map[uuid.UUID]*users.User
	providers map[uuid.UUID]uuid.UUID
}

func newFakeUsers() *fakeUsers {
	return &fakeUsers{users: map[uuid.UUID]*users.User{}, providers: map[uuid.UUID]uuid.UUID{}}
}

// admin registers an admin signing in with the account type.
func (f *fakeUsers) admin(accountType common.AccountType) uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := uuid.New()
	f.users[id] = &users.User{ID: id, Name: "Admin", AccountType: accountType, InstanceRole: users.InstanceRoleAdmin}
	return id
}

// oidcAdmin registers an admin signing in with the OIDC provider.
func (f *fakeUsers) oidcAdmin(providerID uuid.UUID) uuid.UUID {
	id := f.admin(common.TypeOIDC)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.providers[id] = providerID
	return id
}

func (f *fakeUsers) Get(_ context.Context, userID uuid.UUID) (*users.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[userID]
	if !ok {
		return nil, sql.ErrNoRows
	}
	return u, nil
}

func (f *fakeUsers) GetOIDCProviderID(_ context.Context, userID uuid.UUID) (uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.providers[userID]
	if !ok {
		return uuid.UUID{}, sql.ErrNoRows
	}
	return p, nil
}

// --- service fixture ---

type serviceFixture struct {
	db       *fakeDatabase
	cipher   *crypto.Cipher
	builder  *recordingBuilder
	used     *recordingUse
	registry *Registry
	settings *staticSettings
	users    *fakeUsers
	service  *Service
}

type fixtureOptions struct {
	deployment       []DeploymentProvider
	noCipher         bool
	noRedirectBase   bool
	anonymousLoginOn bool
}

func newServiceFixture(t *testing.T, opts fixtureOptions) *serviceFixture {
	t.Helper()
	f := &serviceFixture{
		db:       newFakeDatabase(),
		builder:  &recordingBuilder{},
		used:     &recordingUse{},
		settings: settingsWithAnonymousLogin(opts.anonymousLoginOn),
		users:    newFakeUsers(),
	}
	redirectBase := testRedirectURIBase
	if opts.noRedirectBase {
		redirectBase = ""
	}
	if !opts.noCipher {
		f.cipher = newTestCipher(t, 7)
	}
	f.registry = NewRegistry(RegistryConfig{
		Deployment:      opts.deployment,
		Database:        f.db,
		Cipher:          f.cipher,
		RedirectURIBase: redirectBase,
		Build:           f.builder.build,
		Use:             f.used.use,
	})
	f.service = NewService(ServiceConfig{
		Registry:        f.registry,
		Database:        f.db,
		Cipher:          f.cipher,
		RedirectURIBase: redirectBase,
		Settings:        f.settings,
		Users:           f.users,
		Discovery:       NewDiscoverer(allowLocalNetwork),
	})
	return f
}

// reconcile applies the database to the registry and waits until no discovery is pending for enabled providers.
func (f *serviceFixture) reconcile(t *testing.T) {
	t.Helper()
	require.NoError(t, f.registry.Reconcile(t.Context()))
}

func deployment(types ...common.AccountType) []DeploymentProvider {
	result := make([]DeploymentProvider, 0, len(types))
	for _, accountType := range types {
		result = append(result, DeploymentProvider{Type: accountType})
	}
	return result
}

// requireProviderError asserts a rejected change with status and code.
func requireProviderError(t *testing.T, err error, status int, code ErrorCode) {
	t.Helper()
	require.Error(t, err)
	var providerErr *ProviderError
	require.ErrorAs(t, err, &providerErr)
	require.Equal(t, status, providerErr.HTTPStatus)
	require.Equal(t, code, providerErr.Code)
}

func adminProviderByID(providers []AdminProvider, id string) (AdminProvider, bool) {
	for _, p := range providers {
		if p.ID == id {
			return p, true
		}
	}
	return AdminProvider{}, false
}
