package authproviders

import (
	"context"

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

// Overview lists all providers as seen by the acting admin.
func (s *Service) Overview(ctx context.Context, actor uuid.UUID) (Overview, error) {
	panic("not implemented")
}

// SetEnabled enables or disables a deployment or custom provider.
// Disabling is rejected with NO_LOGIN_METHOD if no login method would remain and with SELF_LOCKOUT if the actor
// signs in with the provider. Unknown providers return ErrNotFound.
func (s *Service) SetEnabled(ctx context.Context, actor uuid.UUID, slug string, enabled bool) (AdminProvider, error) {
	panic("not implemented")
}

// Create adds a custom OIDC provider after checking its discovery document. The client secret is stored encrypted.
func (s *Service) Create(ctx context.Context, actor uuid.UUID, request CreateRequest) (AdminProvider, error) {
	panic("not implemented")
}

// Delete removes a custom provider. Deployment providers cannot be deleted.
func (s *Service) Delete(ctx context.Context, actor uuid.UUID, slug string) error {
	panic("not implemented")
}

// Test checks a discovery url without storing anything.
func (s *Service) Test(ctx context.Context, discoveryURL string) TestResult {
	panic("not implemented")
}
