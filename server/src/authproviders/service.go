package authproviders

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"uuid"

	"scrumlr.io/server/common"
	"scrumlr.io/server/crypto"
	"scrumlr.io/server/instancesettings"
)

// AdminProvider is a login provider as shown to instance admins. There is no field for the client secret.
type AdminProvider struct {
	ID            string             `json:"id"`
	Type          common.AccountType `json:"type"`
	DisplayName   *string            `json:"displayName"`
	Source        Source             `json:"source"`
	Enabled       bool               `json:"enabled"`
	Status        Status             `json:"status"`
	StatusMessage string             `json:"statusMessage,omitempty"`
	// Current is true if the requesting admin is signed in with this provider.
	Current bool `json:"current"`
	// DiscoveryURL, ClientID and HasClientSecret are only set for custom providers.
	DiscoveryURL    string `json:"discoveryUrl,omitempty"`
	ClientID        string `json:"clientId,omitempty"`
	HasClientSecret *bool  `json:"hasClientSecret,omitempty"`
}

// Overview is the body of GET /admin/providers.
type Overview struct {
	// CustomProvidersAvailable is false without encryption key or without auth callback host.
	CustomProvidersAvailable bool `json:"customProvidersAvailable"`
	// RedirectURIBase is the start of the callback url of a login provider, followed by "<id>/callback".
	RedirectURIBase string          `json:"redirectUriBase"`
	Providers       []AdminProvider `json:"providers"`
}

// CreateRequest is the body of POST /admin/providers.
type CreateRequest struct {
	ID           string `json:"id"`
	DisplayName  string `json:"displayName"`
	DiscoveryURL string `json:"discoveryUrl"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	Scopes       string `json:"scopes"`
	Enabled      bool   `json:"enabled"`
}

// TestResult is the body of POST /admin/providers/test.
type TestResult struct {
	OK     bool   `json:"ok"`
	Issuer string `json:"issuer,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ServiceConfig configures a Service.
type ServiceConfig struct {
	Registry *Registry
	Database Database
	// Cipher encrypts client secrets; nil if no encryption key is configured.
	Cipher *crypto.Cipher
	// RedirectURIBase is empty if no auth callback host is configured.
	RedirectURIBase string
	Settings        instancesettings.Reader
	Users           UserLookup
	Discovery       DiscoveryClient
}

// Service implements the admin operations on login providers. Every change is applied to the own registry
// immediately; other replicas follow with their next reconcile.
type Service struct {
	config ServiceConfig
}

func NewService(config ServiceConfig) *Service {
	return &Service{config: config}
}

// slugPattern is the format of the id of a custom provider.
var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)

const (
	maxDisplayNameLength  = 64
	maxDiscoveryURLLength = 2048
	maxClientIDLength     = 256
	maxScopesLength       = 256
)

// customProvidersAvailable is false without encryption key or without auth callback host.
func (s *Service) customProvidersAvailable() bool {
	return s.config.Cipher != nil && s.config.RedirectURIBase != ""
}

// Overview lists all providers as seen by the acting admin.
func (s *Service) Overview(ctx context.Context, actor uuid.UUID) (Overview, error) {
	current, err := s.currentSlug(ctx, actor)
	if err != nil {
		return Overview{}, err
	}
	providers := s.config.Registry.List()
	result := make([]AdminProvider, 0, len(providers))
	for _, p := range providers {
		result = append(result, toAdminProvider(p, current))
	}
	return Overview{
		CustomProvidersAvailable: s.customProvidersAvailable(),
		RedirectURIBase:          s.config.RedirectURIBase,
		Providers:                result,
	}, nil
}

// SetEnabled enables or disables a deployment or custom provider.
// Disabling is rejected with NO_LOGIN_METHOD if no login method would remain and with SELF_LOCKOUT if the actor
// signs in with the provider. Unknown providers return ErrNotFound.
func (s *Service) SetEnabled(ctx context.Context, actor uuid.UUID, slug string, enabled bool) (AdminProvider, error) {
	provider, ok := s.config.Registry.Get(slug)
	if !ok {
		return AdminProvider{}, ErrNotFound
	}
	current, err := s.currentSlug(ctx, actor)
	if err != nil {
		return AdminProvider{}, err
	}
	if !enabled && provider.Enabled {
		if err := s.checkLoginReachable(ctx, provider, current); err != nil {
			return AdminProvider{}, err
		}
	}

	switch provider.Source {
	case SourceDeployment:
		if err := s.config.Database.SetDeploymentEnabled(ctx, slug, enabled); err != nil {
			return AdminProvider{}, fmt.Errorf("unable to store the state of login provider %s: %w", slug, err)
		}
		updated, ok := s.config.Registry.setDeploymentEnabled(slug, enabled)
		if !ok {
			return AdminProvider{}, ErrNotFound
		}
		return toAdminProvider(updated, current), nil
	default:
		row, err := s.config.Database.SetProviderEnabled(ctx, slug, enabled)
		if errors.Is(err, sql.ErrNoRows) {
			// deleted on another replica
			s.config.Registry.removeCustom(slug)
			return AdminProvider{}, ErrNotFound
		}
		if err != nil {
			return AdminProvider{}, fmt.Errorf("unable to store the state of login provider %s: %w", slug, err)
		}
		return toAdminProvider(s.config.Registry.upsertCustom(row), current), nil
	}
}

// Create adds a custom OIDC provider after checking its discovery document. The client secret is stored encrypted.
func (s *Service) Create(ctx context.Context, actor uuid.UUID, request CreateRequest) (AdminProvider, error) {
	if !s.customProvidersAvailable() {
		return AdminProvider{}, &ProviderError{
			HTTPStatus: http.StatusConflict,
			Code:       CodeCustomProvidersUnavailable,
			Message:    "custom login providers need an encryption key and an auth callback host",
		}
	}

	slug := strings.TrimSpace(request.ID)
	displayName := strings.TrimSpace(request.DisplayName)
	discoveryURL := strings.TrimSpace(request.DiscoveryURL)
	clientID := strings.TrimSpace(request.ClientID)
	scopes := strings.Join(strings.Fields(request.Scopes), " ")
	if scopes == "" {
		scopes = DefaultScopes
	}

	if !slugPattern.MatchString(slug) {
		return AdminProvider{}, &ProviderError{
			HTTPStatus: http.StatusBadRequest,
			Code:       CodeProviderIDInvalid,
			Message:    "the id must start with a lower case letter and contain 2 to 32 lower case letters, digits or dashes",
		}
	}
	if slices.Contains(ReservedSlugs, slug) {
		return AdminProvider{}, &ProviderError{HTTPStatus: http.StatusConflict, Code: CodeProviderIDReserved, Message: "the id is reserved"}
	}
	if err := validateCreateFields(displayName, discoveryURL, clientID, request.ClientSecret, scopes); err != nil {
		return AdminProvider{}, err
	}
	if _, taken := s.config.Registry.Get(slug); taken {
		return AdminProvider{}, errSlugTaken()
	}

	if _, err := s.config.Discovery.Discover(ctx, discoveryURL); err != nil {
		return AdminProvider{}, &ProviderError{
			HTTPStatus: http.StatusUnprocessableEntity,
			Code:       CodeDiscoveryFailed,
			Message:    err.Error(),
		}
	}

	id := uuid.New()
	secretEnc, err := s.config.Cipher.Encrypt([]byte(request.ClientSecret), id[:])
	if err != nil {
		return AdminProvider{}, fmt.Errorf("unable to encrypt the client secret: %w", err)
	}

	row, err := s.config.Database.CreateProvider(ctx, DatabaseProvider{
		ID:              id,
		Slug:            slug,
		DisplayName:     displayName,
		DiscoveryURL:    discoveryURL,
		ClientID:        clientID,
		ClientSecretEnc: secretEnc,
		Scopes:          scopes,
		Enabled:         request.Enabled,
	})
	if errors.Is(err, ErrSlugTaken) {
		return AdminProvider{}, errSlugTaken()
	}
	if err != nil {
		return AdminProvider{}, fmt.Errorf("unable to store login provider %s: %w", slug, err)
	}

	// the acting admin cannot be signed in with a provider that did not exist before
	return toAdminProvider(s.config.Registry.upsertCustom(row), ""), nil
}

// Delete removes a custom provider. Deployment providers cannot be deleted.
func (s *Service) Delete(ctx context.Context, actor uuid.UUID, slug string) error {
	provider, ok := s.config.Registry.Get(slug)
	if !ok {
		return ErrNotFound
	}
	if provider.Source == SourceDeployment {
		return &ProviderError{
			HTTPStatus: http.StatusConflict,
			Code:       CodeManagedByDeployment,
			Message:    "the provider is configured by the deployment, it can only be disabled",
		}
	}
	current, err := s.currentSlug(ctx, actor)
	if err != nil {
		return err
	}
	if err := s.checkLoginReachable(ctx, provider, current); err != nil {
		return err
	}

	err = s.config.Database.DeleteProvider(ctx, slug)
	if errors.Is(err, sql.ErrNoRows) {
		s.config.Registry.removeCustom(slug)
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("unable to delete login provider %s: %w", slug, err)
	}
	s.config.Registry.removeCustom(slug)
	return nil
}

// Test checks a discovery url without storing anything.
func (s *Service) Test(ctx context.Context, discoveryURL string) TestResult {
	discovery, err := s.config.Discovery.Discover(ctx, strings.TrimSpace(discoveryURL))
	if err != nil {
		return TestResult{OK: false, Error: err.Error()}
	}
	return TestResult{OK: true, Issuer: discovery.Issuer}
}

// checkLoginReachable rejects taking the provider away (disabling or deleting) if the actor signs in with it or if no
// login method would remain: anonymous login is disabled and no other provider can be used to sign in right now.
func (s *Service) checkLoginReachable(ctx context.Context, provider Provider, current string) error {
	if provider.Slug == current {
		return &ProviderError{
			HTTPStatus: http.StatusUnprocessableEntity,
			Code:       CodeSelfLockout,
			Message:    "you are signed in with this provider",
		}
	}
	if !provider.Enabled {
		return nil
	}
	if s.config.Settings != nil && s.config.Settings.Current(ctx).AnonymousLoginEnabled {
		return nil
	}
	// only providers that can be used right now count: not ERROR and, for custom providers, set up completely
	if s.config.Registry.hasUsableProviderExcept(provider.Slug) {
		return nil
	}
	return &ProviderError{
		HTTPStatus: http.StatusUnprocessableEntity,
		Code:       CodeNoLoginMethod,
		Message:    "no login method would remain: enable anonymous login or another provider first",
	}
}

// currentSlug returns the slug of the provider the user signs in with, empty if it is none of the known providers.
func (s *Service) currentSlug(ctx context.Context, userID uuid.UUID) (string, error) {
	user, err := s.config.Users.Get(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("unable to load the acting user: %w", err)
	}
	if user.AccountType != common.TypeOIDC {
		slug := strings.ToLower(string(user.AccountType))
		if p, ok := s.config.Registry.Get(slug); ok && p.Source == SourceDeployment {
			return slug, nil
		}
		return "", nil
	}

	providerID, err := s.config.Users.GetOIDCProviderID(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		// OIDC users without a stored provider sign in with the provider of the deployment
		providerID = DeploymentOIDCProviderID
	} else if err != nil {
		return "", fmt.Errorf("unable to load the login provider of the acting user: %w", err)
	}
	if p, ok := s.config.Registry.GetByID(providerID); ok {
		return p.Slug, nil
	}
	return "", nil
}

func validateCreateFields(displayName, discoveryURL, clientID, clientSecret, scopes string) error {
	invalid := func(message string) error {
		return &ProviderError{HTTPStatus: http.StatusBadRequest, Message: message}
	}
	switch {
	case displayName == "":
		return invalid("the display name is missing")
	case utf8.RuneCountInString(displayName) > maxDisplayNameLength:
		return invalid(fmt.Sprintf("the display name may have at most %d characters", maxDisplayNameLength))
	case discoveryURL == "":
		return invalid("the discovery url is missing")
	case len(discoveryURL) > maxDiscoveryURLLength:
		return invalid(fmt.Sprintf("the discovery url may have at most %d characters", maxDiscoveryURLLength))
	case clientID == "":
		return invalid("the client id is missing")
	case len(clientID) > maxClientIDLength:
		return invalid(fmt.Sprintf("the client id may have at most %d characters", maxClientIDLength))
	case strings.TrimSpace(clientSecret) == "":
		return invalid("the client secret is missing")
	case len(scopes) > maxScopesLength:
		return invalid(fmt.Sprintf("the scopes may have at most %d characters", maxScopesLength))
	}
	return nil
}

func errSlugTaken() error {
	return &ProviderError{HTTPStatus: http.StatusConflict, Code: CodeProviderIDTaken, Message: "a provider with this id already exists"}
}

// toAdminProvider converts a provider for the admin overview. Client details are only shown for custom providers,
// the client secret never.
func toAdminProvider(p Provider, current string) AdminProvider {
	result := AdminProvider{
		ID:            p.Slug,
		Type:          p.Type,
		DisplayName:   p.DisplayName,
		Source:        p.Source,
		Enabled:       p.Enabled,
		Status:        p.Status,
		StatusMessage: p.StatusMessage,
		Current:       current != "" && p.Slug == current,
	}
	if p.Source == SourceDatabase {
		hasClientSecret := p.HasClientSecret
		result.DiscoveryURL = p.DiscoveryURL
		result.ClientID = p.ClientID
		result.HasClientSecret = &hasClientSecret
	}
	return result
}
