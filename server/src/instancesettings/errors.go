package instancesettings

import (
	"fmt"
	"net/http"
)

// ErrorCode is the machine readable code of a rejected settings change. It is sent to clients as "code".
type ErrorCode string

const (
	CodeInvalidSetting          ErrorCode = "INVALID_SETTING"
	CodeNoLoginMethod           ErrorCode = "NO_LOGIN_METHOD"
	CodeDefaultPolicyNotAllowed ErrorCode = "DEFAULT_POLICY_NOT_ALLOWED"
	CodeNoAllowedPolicy         ErrorCode = "NO_ALLOWED_POLICY"
)

// SettingsError is returned when a settings change is rejected.
// INVALID_SETTING maps to HTTP 400, all rule violations map to HTTP 422.
type SettingsError struct {
	Code    ErrorCode
	Key     Key
	Message string
}

func (e *SettingsError) Error() string {
	if e.Key != "" {
		return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Key)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// HTTPStatus returns the HTTP status code that belongs to the error code.
func (e *SettingsError) HTTPStatus() int {
	if e.Code == CodeInvalidSetting {
		return http.StatusBadRequest
	}
	return http.StatusUnprocessableEntity
}
