package common

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBadRequestError(t *testing.T) {
	cause := errors.New("request failed")
	apiError := BadRequestError(cause)

	assert.Same(t, cause, apiError.Err)
	assert.Equal(t, http.StatusBadRequest, apiError.StatusCode)
	assert.Equal(t, "Bad request.", apiError.StatusText)
	assert.Equal(t, "request failed", apiError.ErrorText)
	assert.Equal(t, "request failed", apiError.Error())
}

func TestForbiddenError(t *testing.T) {
	cause := errors.New("request failed")
	apiError := ForbiddenError(cause)

	assert.Same(t, cause, apiError.Err)
	assert.Equal(t, http.StatusForbidden, apiError.StatusCode)
	assert.Equal(t, "Forbidden.", apiError.StatusText)
	assert.Equal(t, "request failed", apiError.ErrorText)
	assert.Equal(t, "request failed", apiError.Error())
}

func TestConflictError(t *testing.T) {
	cause := errors.New("request failed")
	apiError := ConflictError(cause)

	assert.Same(t, cause, apiError.Err)
	assert.Equal(t, http.StatusConflict, apiError.StatusCode)
	assert.Equal(t, "Conflict", apiError.StatusText)
	assert.Equal(t, "request failed", apiError.ErrorText)
	assert.Equal(t, "request failed", apiError.Error())
}

func TestThrowAPIError(t *testing.T) {
	apiError := BadRequestError(errors.New("invalid request"))

	assertThrowResponse(t, apiError, http.StatusBadRequest, "Bad request.", "invalid request")
}

func TestThrowWrappedAPIError(t *testing.T) {
	var apiError error = BadRequestError(errors.New("invalid request"))
	wrappedError := fmt.Errorf("request handling failed: %w", apiError)

	assertThrowResponse(t, wrappedError, http.StatusBadRequest, "Bad request.", "invalid request")
}

func TestThrowNotFoundError(t *testing.T) {
	assertThrowResponse(t, NotFoundError, http.StatusNotFound, "Resource not found.", "")
}

func TestThrowInternalServerError(t *testing.T) {
	assertThrowResponse(t, InternalServerError, http.StatusInternalServerError, "Internal server error.", "")
}

func TestThrowUnknownError(t *testing.T) {
	assertThrowResponse(t, errors.New("unexpected failure"), http.StatusInternalServerError, "Internal server error.", "")
}

func assertThrowResponse(t *testing.T, err error, statusCode int, statusText, errorText string) {
	t.Helper()

	response := httptest.NewRecorder()
	Throw(response, httptest.NewRequest(http.MethodGet, "/", nil), err)

	assert.Equal(t, statusCode, response.Code)
	var body struct {
		Status string `json:"status"`
		Error  string `json:"error"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	assert.Equal(t, statusText, body.Status)
	assert.Equal(t, errorText, body.Error)
}
