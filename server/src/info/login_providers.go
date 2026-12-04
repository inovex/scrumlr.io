package info

import (
	"context"
	"strings"

	"scrumlr.io/server/auth"
	"scrumlr.io/server/common"
	"scrumlr.io/server/instancesettings"
)

// deploymentProviders are the login provider types that can be configured for a deployment, in display order.
var deploymentProviders = []common.AccountType{common.Google, common.GitHub, common.Microsoft, common.AzureAd, common.Apple, common.TypeOIDC}

// ConfiguredProviders returns the login provider types configured for this deployment, in display order.
func ConfiguredProviders(authService auth.Auth) []common.AccountType {
	configured := make([]common.AccountType, 0, len(deploymentProviders))
	for _, provider := range deploymentProviders {
		if authService.Exists(provider) {
			configured = append(configured, provider)
		}
	}
	return configured
}

// ProviderID is the id of a deployment provider, which is the lower case provider type.
func ProviderID(provider common.AccountType) string {
	return strings.ToLower(string(provider))
}

// NewLoginMethodChecker reports whether at least one login provider is configured for this deployment.
func NewLoginMethodChecker(authService auth.Auth) instancesettings.LoginMethodChecker {
	return &loginMethodChecker{auth: authService}
}

type loginMethodChecker struct {
	auth auth.Auth
}

func (c *loginMethodChecker) HasActiveLoginProvider(_ context.Context) bool {
	return len(ConfiguredProviders(c.auth)) > 0
}
