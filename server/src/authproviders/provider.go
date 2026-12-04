// Package authproviders manages the login providers of an instance: the providers configured by the deployment
// and custom OIDC providers added by instance admins at runtime.
package authproviders

import (
	"context"
	"errors"
	"time"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/common"
	"scrumlr.io/server/users"
)

// Source tells where a login provider is configured.
type Source string

const (
	SourceDeployment Source = "DEPLOYMENT"
	SourceDatabase   Source = "DATABASE"
)

// Status tells whether a login provider can be used.
type Status string

const (
	StatusOK    Status = "OK"
	StatusError Status = "ERROR"
)

// DefaultScopes are stored for a custom provider created without scopes.
const DefaultScopes = "openid profile"

// DeploymentOIDCProviderID is the provider id of the OIDC provider configured by the deployment.
var DeploymentOIDCProviderID = users.DeploymentOIDCProviderID

// DeploymentTypes are the provider types a deployment can configure, in display order.
var DeploymentTypes = []common.AccountType{common.Google, common.GitHub, common.Microsoft, common.AzureAd, common.Apple, common.TypeOIDC}

// ReservedSlugs cannot be used for custom providers.
var ReservedSlugs = []string{"google", "github", "microsoft", "azure_ad", "apple", "oidc", "anonymous"}

// Provider is a login provider as known to the registry. It never contains the client secret.
type Provider struct {
	// ID is auth_providers.id for custom providers, DeploymentOIDCProviderID for the deployment OIDC provider
	// and the nil UUID for the other deployment providers.
	ID uuid.UUID
	// Slug is the provider name used in /login/{slug}; the lower case type for deployment providers.
	Slug            string
	Type            common.AccountType
	DisplayName     *string
	Source          Source
	Enabled         bool
	Status          Status
	StatusMessage   string
	DiscoveryURL    string
	ClientID        string
	HasClientSecret bool
	CreatedAt       time.Time
}

// DeploymentProvider is a provider configured by the deployment (environment or config file).
type DeploymentProvider struct {
	Type common.AccountType
	// Err is set if the provider could not be set up, e.g. because the OIDC discovery failed.
	Err error
}

// DatabaseProvider is a stored custom OIDC provider.
type DatabaseProvider struct {
	bun.BaseModel   `bun:"table:auth_providers"`
	ID              uuid.UUID
	Slug            string
	DisplayName     string
	DiscoveryURL    string
	ClientID        string
	ClientSecretEnc []byte
	Scopes          string
	Enabled         bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// DatabaseDeploymentState is the stored enabled state of a deployment provider.
// Deployment providers without a stored state are enabled.
type DatabaseDeploymentState struct {
	bun.BaseModel `bun:"table:deployment_auth_providers"`
	Slug          string
	Enabled       bool
	UpdatedAt     time.Time
}

// ErrSlugTaken is returned by the database when a custom provider with the slug already exists.
var ErrSlugTaken = errors.New("a provider with this id already exists")

// Database stores custom providers and the enabled state of deployment providers.
// Unknown slugs are reported as sql.ErrNoRows.
type Database interface {
	// ListProviders returns all stored custom providers.
	ListProviders(ctx context.Context) ([]DatabaseProvider, error)
	// ListDeploymentStates returns all stored enabled states of deployment providers.
	ListDeploymentStates(ctx context.Context) ([]DatabaseDeploymentState, error)
	// SetDeploymentEnabled stores the enabled state of a deployment provider.
	SetDeploymentEnabled(ctx context.Context, slug string, enabled bool) error
	// CreateProvider stores a new custom provider; ErrSlugTaken if the slug exists.
	CreateProvider(ctx context.Context, provider DatabaseProvider) (DatabaseProvider, error)
	// SetProviderEnabled changes the enabled state of a custom provider.
	SetProviderEnabled(ctx context.Context, slug string, enabled bool) (DatabaseProvider, error)
	// DeleteProvider removes a custom provider.
	DeleteProvider(ctx context.Context, slug string) error
}

// UserLookup tells with which login provider a user signs in. users.UserService implements it.
type UserLookup interface {
	Get(ctx context.Context, userID uuid.UUID) (*users.User, error)
	GetOIDCProviderID(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
}
