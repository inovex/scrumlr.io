package info

import (
	"context"

	"scrumlr.io/server/auth"
	"scrumlr.io/server/instancesettings"
)

// NewLoginMethodChecker reports whether at least one login provider is configured for this deployment.
func NewLoginMethodChecker(authService auth.Auth) instancesettings.LoginMethodChecker {
	return &loginMethodChecker{auth: authService}
}

type loginMethodChecker struct {
	auth auth.Auth
}

func (c *loginMethodChecker) HasActiveLoginProvider(_ context.Context) bool {
	// not implemented yet
	return false
}
