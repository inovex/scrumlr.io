package common

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func throwAndDecode(t *testing.T, err error) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	Throw(rr, req, err)

	var body map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	return rr, body
}

func TestThrow_CodedErrorsRenderStatusTextErrorAndCode(t *testing.T) {
	tests := []struct {
		name           string
		err            *APIError
		expectedStatus int
		expectedText   string
	}{
		{
			name:           "bad request",
			err:            BadRequestErrorWithCode(errors.New("policy not allowed"), "ACCESS_POLICY_NOT_ALLOWED"),
			expectedStatus: http.StatusBadRequest,
			expectedText:   "Bad request.",
		},
		{
			name:           "forbidden",
			err:            ForbiddenErrorWithCode(errors.New("policy not allowed"), "ACCESS_POLICY_NOT_ALLOWED"),
			expectedStatus: http.StatusForbidden,
			expectedText:   "Forbidden.",
		},
		{
			name:           "unprocessable entity",
			err:            UnprocessableEntityErrorWithCode(errors.New("policy not allowed"), "ACCESS_POLICY_NOT_ALLOWED"),
			expectedStatus: http.StatusUnprocessableEntity,
			expectedText:   "Unprocessable entity.",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr, body := throwAndDecode(t, tt.err)

			assert.Equal(t, tt.expectedStatus, rr.Code)
			assert.Equal(t, tt.expectedText, body["status"])
			assert.Equal(t, "policy not allowed", body["error"])
			assert.Equal(t, "ACCESS_POLICY_NOT_ALLOWED", body["code"])
		})
	}
}

func TestThrow_ErrorsWithoutCodeKeepTheirFormat(t *testing.T) {
	rr, body := throwAndDecode(t, ForbiddenError(errors.New("participant is banned")))

	assert.Equal(t, http.StatusForbidden, rr.Code)
	assert.Equal(t, map[string]any{"status": "Forbidden.", "error": "participant is banned"}, body)
}

func TestThrow_CodedErrorKeepsWrappedError(t *testing.T) {
	cause := errors.New("cause")

	err := ForbiddenErrorWithCode(cause, "ANONYMOUS_JOIN_DISABLED")

	assert.ErrorIs(t, err.Err, cause)
	assert.Equal(t, "ANONYMOUS_JOIN_DISABLED", err.Code)
}
