package authproviders

import (
	"errors"
	"fmt"
)

// ErrorCode is the machine readable code of a rejected provider change. It is sent to clients as "code".
type ErrorCode string

const (
	CodeProviderIDInvalid          ErrorCode = "PROVIDER_ID_INVALID"
	CodeProviderIDTaken            ErrorCode = "PROVIDER_ID_TAKEN"
	CodeProviderIDReserved         ErrorCode = "PROVIDER_ID_RESERVED"
	CodeDiscoveryFailed            ErrorCode = "DISCOVERY_FAILED"
	CodeCustomProvidersUnavailable ErrorCode = "CUSTOM_PROVIDERS_UNAVAILABLE"
	CodeManagedByDeployment        ErrorCode = "PROVIDER_MANAGED_BY_DEPLOYMENT"
	CodeNoLoginMethod              ErrorCode = "NO_LOGIN_METHOD"
	CodeSelfLockout                ErrorCode = "SELF_LOCKOUT"
)

// ErrNotFound is returned for unknown providers.
var ErrNotFound = errors.New("login provider not found")

// ProviderError is returned when a provider change is rejected.
type ProviderError struct {
	// HTTPStatus is the status code the API answers with (400, 409 or 422).
	HTTPStatus int
	// Code is empty for plain validation errors.
	Code    ErrorCode
	Message string
}

func (e *ProviderError) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}
