package instancesettings

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/technical_helper"
)

func decodeSettingsBody(t *testing.T, rr *httptest.ResponseRecorder) map[string]json.RawMessage {
	t.Helper()
	var body struct {
		Settings map[string]json.RawMessage `json:"settings"`
	}
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	return body.Settings
}

func decodeErrorBody(t *testing.T, rr *httptest.ResponseRecorder) ErrorResponse {
	t.Helper()
	var body ErrorResponse
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	return body
}

func TestGetSettings_RespondsWithAllKeysUnderSettings(t *testing.T) {
	current := Defaults()
	current.AnonymousJoinEnabled = false
	current.AllowedAccessPolicies = []string{AccessPolicyPublic, AccessPolicyByInvite}

	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(current)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)
	NewAPI(service).GetSettings(rr, req.Request())

	assert.Equal(t, http.StatusOK, rr.Code)
	settings := decodeSettingsBody(t, rr)
	assert.Len(t, settings, len(AllKeys()))
	for _, key := range AllKeys() {
		assert.Contains(t, settings, string(key))
	}
	assert.JSONEq(t, `false`, string(settings["anonymousJoinEnabled"]))
	assert.JSONEq(t, `"PUBLIC"`, string(settings["boardDefaultAccessPolicy"]))
	assert.JSONEq(t, `["PUBLIC","BY_INVITE"]`, string(settings["allowedAccessPolicies"]))
}

func TestPutSettings_PassesPatchAndActorAndRespondsWithResultingSettings(t *testing.T) {
	actor := uuid.New()
	result := Defaults()
	result.AnonymousHistoryEnabled = true

	service := NewMockSettingsService(t)
	service.EXPECT().Update(mock.Anything, mock.Anything, actor).
		Run(func(_ context.Context, patch map[string]json.RawMessage, _ uuid.UUID) {
			assert.Len(t, patch, 2)
			assert.JSONEq(t, `true`, string(patch["anonymousHistoryEnabled"]))
			assert.JSONEq(t, `["PUBLIC"]`, string(patch["allowedAccessPolicies"]))
		}).
		Return(result, nil)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPut, "/",
		strings.NewReader(`{"settings":{"anonymousHistoryEnabled":true,"allowedAccessPolicies":["PUBLIC"]}}`)).
		AddToContext(identifiers.UserIdentifier, actor)
	NewAPI(service).PutSettings(rr, req.Request())

	assert.Equal(t, http.StatusOK, rr.Code)
	settings := decodeSettingsBody(t, rr)
	assert.Len(t, settings, len(AllKeys()))
	assert.JSONEq(t, `true`, string(settings["anonymousHistoryEnabled"]))
}

func TestPutSettings_RejectedChangeRespondsWithStatusAndCode(t *testing.T) {
	tests := []struct {
		code   ErrorCode
		status int
	}{
		{CodeInvalidSetting, http.StatusBadRequest},
		{CodeNoLoginMethod, http.StatusUnprocessableEntity},
		{CodeDefaultPolicyNotAllowed, http.StatusUnprocessableEntity},
		{CodeNoAllowedPolicy, http.StatusUnprocessableEntity},
	}

	for _, tt := range tests {
		t.Run(string(tt.code), func(t *testing.T) {
			service := NewMockSettingsService(t)
			service.EXPECT().Update(mock.Anything, mock.Anything, mock.Anything).
				Return(Effective{}, &SettingsError{Code: tt.code, Key: KeyAnonymousLoginEnabled, Message: "rejected"})

			rr := httptest.NewRecorder()
			req := technical_helper.NewTestRequestBuilder(http.MethodPut, "/",
				strings.NewReader(`{"settings":{"anonymousLoginEnabled":false}}`)).
				AddToContext(identifiers.UserIdentifier, uuid.New())
			NewAPI(service).PutSettings(rr, req.Request())

			assert.Equal(t, tt.status, rr.Code)
			body := decodeErrorBody(t, rr)
			assert.Equal(t, tt.code, body.Code)
			assert.Equal(t, http.StatusText(tt.status), body.Status)
			assert.NotEmpty(t, body.Error)
		})
	}
}

func TestPutSettings_MalformedBodyRespondsWith400WithoutCallingService(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"not JSON", `settings=true`},
		{"empty body", ``},
		{"missing settings object", `{"anonymousLoginEnabled":false}`},
		{"settings is null", `{"settings":null}`},
		{"settings is not an object", `{"settings":["anonymousLoginEnabled"]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewMockSettingsService(t)

			rr := httptest.NewRecorder()
			req := technical_helper.NewTestRequestBuilder(http.MethodPut, "/", strings.NewReader(tt.body)).
				AddToContext(identifiers.UserIdentifier, uuid.New())
			NewAPI(service).PutSettings(rr, req.Request())

			assert.Equal(t, http.StatusBadRequest, rr.Code)
			service.AssertNotCalled(t, "Update", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func TestPutSettings_UnexpectedErrorRespondsWith500(t *testing.T) {
	service := NewMockSettingsService(t)
	service.EXPECT().Update(mock.Anything, mock.Anything, mock.Anything).
		Return(Effective{}, errors.New("connection refused"))

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPut, "/",
		strings.NewReader(`{"settings":{"anonymousHistoryEnabled":true}}`)).
		AddToContext(identifiers.UserIdentifier, uuid.New())
	NewAPI(service).PutSettings(rr, req.Request())

	assert.Equal(t, http.StatusInternalServerError, rr.Code)
	assert.NotContains(t, rr.Body.String(), "connection refused", "internal errors must not leak")
}

func TestRouter_ServesGetAndPutOnRoot(t *testing.T) {
	actor := uuid.New()
	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(Defaults())
	service.EXPECT().Update(mock.Anything, mock.Anything, actor).Return(Defaults(), nil)
	router := NewRouter(NewAPI(service))

	getRR := httptest.NewRecorder()
	router.ServeHTTP(getRR, technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil).Request())
	assert.Equal(t, http.StatusOK, getRR.Code)

	putRR := httptest.NewRecorder()
	router.ServeHTTP(putRR, technical_helper.NewTestRequestBuilder(http.MethodPut, "/",
		strings.NewReader(`{"settings":{"anonymousJoinEnabled":true}}`)).
		AddToContext(identifiers.UserIdentifier, actor).Request())
	assert.Equal(t, http.StatusOK, putRR.Code)

	postRR := httptest.NewRecorder()
	router.ServeHTTP(postRR, technical_helper.NewTestRequestBuilder(http.MethodPost, "/", strings.NewReader(`{}`)).Request())
	assert.Equal(t, http.StatusMethodNotAllowed, postRR.Code)
}
