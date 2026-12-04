package common

import (
	"errors"
	"net/http"

	"github.com/go-chi/render"
)

type APIError struct {
	Err        error  `json:"-"`
	StatusCode int    `json:"-"`
	StatusText string `json:"status"`
	ErrorText  string `json:"error,omitempty"`
	// Code is an optional machine readable error code, e.g. ANONYMOUS_JOIN_DISABLED.
	Code string `json:"code,omitempty"`
}

func (e APIError) Error() string {
	return e.ErrorText
}

func (e *APIError) Render(_ http.ResponseWriter, r *http.Request) error {
	render.Status(r, e.StatusCode)
	return nil
}

func BadRequestError(err error) *APIError {
	return &APIError{
		Err:        err,
		StatusCode: http.StatusBadRequest,
		StatusText: "Bad request.",
		ErrorText:  err.Error(),
	}
}

func ForbiddenError(err error) *APIError {
	return &APIError{
		Err:        err,
		StatusCode: http.StatusForbidden,
		StatusText: "Forbidden.",
		ErrorText:  err.Error(),
	}
}

func ConflictError(err error) *APIError {
	return &APIError{
		Err:        err,
		StatusCode: http.StatusConflict,
		StatusText: "Conflict",
		ErrorText:  err.Error(),
	}
}

// BadRequestErrorWithCode returns a 400 error carrying a machine readable code.
func BadRequestErrorWithCode(err error, code string) *APIError {
	apiErr := BadRequestError(err)
	apiErr.Code = code
	return apiErr
}

// ForbiddenErrorWithCode returns a 403 error carrying a machine readable code.
func ForbiddenErrorWithCode(err error, code string) *APIError {
	apiErr := ForbiddenError(err)
	apiErr.Code = code
	return apiErr
}

// UnprocessableEntityErrorWithCode returns a 422 error carrying a machine readable code.
func UnprocessableEntityErrorWithCode(err error, code string) *APIError {
	return &APIError{
		Err:        err,
		StatusCode: http.StatusUnprocessableEntity,
		StatusText: "Unprocessable entity.",
		ErrorText:  err.Error(),
		Code:       code,
	}
}

var NotFoundError = &APIError{StatusCode: http.StatusNotFound, StatusText: "Resource not found."}
var InternalServerError = &APIError{StatusCode: http.StatusInternalServerError, StatusText: "Internal server error."}

func Throw(w http.ResponseWriter, r *http.Request, err error) {
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		_ = render.Render(w, r, apiErr)
		return
	}
	_ = render.Render(w, r, InternalServerError)
}
