package instancesettings

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/technical_helper"
)

func putSettings(api *API, actor uuid.UUID, body string) *httptest.ResponseRecorder {
	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPut, "/", strings.NewReader(body)).
		AddToContext(identifiers.UserIdentifier, actor)
	api.PutSettings(rr, req.Request())
	return rr
}

// recordWrites collects every entry written to the mock writer.
func recordWrites(writer *auditlog.MockWriter, err error) *[]auditlog.Entry {
	var entries []auditlog.Entry
	writer.EXPECT().Write(mock.Anything, mock.Anything).
		Run(func(_ context.Context, entry auditlog.Entry) { entries = append(entries, entry) }).
		Return(uuid.New(), err)
	return &entries
}

func TestPutSettings_RecordsEveryChangedKeyWithOldAndNewValue(t *testing.T) {
	actor := uuid.New()
	before := Defaults()
	before.AnonymousJoinEnabled = true
	before.AllowedAccessPolicies = []string{AccessPolicyPublic, AccessPolicyByPassphrase, AccessPolicyByInvite}
	after := before.clone()
	after.AnonymousJoinEnabled = false
	after.AllowedAccessPolicies = []string{AccessPolicyPublic}

	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(before)
	service.EXPECT().Update(mock.Anything, mock.Anything, actor).Return(after, nil).Once()
	writer := auditlog.NewMockWriter(t)
	entries := recordWrites(writer, nil)

	rr := putSettings(NewAPI(service, WithAuditWriter(writer)), actor,
		`{"settings":{"anonymousJoinEnabled":false,"allowedAccessPolicies":["PUBLIC"]}}`)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Len(t, *entries, 2, "one entry per changed key")
	byKey := map[string]auditlog.SettingsUpdatedDetails{}
	for _, entry := range *entries {
		assert.Equal(t, auditlog.ActionSettingsUpdated, entry.Action)
		assert.Equal(t, auditlog.ActorTypeAdmin, entry.Actor.Type)
		require.NotNil(t, entry.Actor.ID)
		assert.Equal(t, actor, *entry.Actor.ID)
		require.NotNil(t, entry.Target)
		assert.Equal(t, auditlog.TargetTypeSetting, entry.Target.Type)
		details, ok := entry.Details.(auditlog.SettingsUpdatedDetails)
		require.True(t, ok, "got %T", entry.Details)
		assert.Equal(t, details.Key, entry.Target.ID, "the target is the setting key")
		byKey[details.Key] = details
	}

	join, ok := byKey["anonymousJoinEnabled"]
	require.True(t, ok)
	assert.JSONEq(t, `true`, string(join.OldValue))
	assert.JSONEq(t, `false`, string(join.NewValue))

	policies, ok := byKey["allowedAccessPolicies"]
	require.True(t, ok)
	assert.JSONEq(t, `["PUBLIC","BY_PASSPHRASE","BY_INVITE"]`, string(policies.OldValue))
	assert.JSONEq(t, `["PUBLIC"]`, string(policies.NewValue))
}

func TestPutSettings_RejectedChangeIsNotRecorded(t *testing.T) {
	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(Defaults()).Maybe()
	service.EXPECT().Update(mock.Anything, mock.Anything, mock.Anything).
		Return(Effective{}, &SettingsError{Code: CodeNoLoginMethod, Message: "rejected"})
	// the writer mock has no expectations: recording anything fails the test
	writer := auditlog.NewMockWriter(t)

	rr := putSettings(NewAPI(service, WithAuditWriter(writer)), uuid.New(), `{"settings":{"anonymousLoginEnabled":false}}`)

	assert.Equal(t, http.StatusUnprocessableEntity, rr.Code)
}

func TestPutSettings_FailedStoreIsNotRecorded(t *testing.T) {
	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(Defaults()).Maybe()
	service.EXPECT().Update(mock.Anything, mock.Anything, mock.Anything).Return(Effective{}, errors.New("connection refused"))
	writer := auditlog.NewMockWriter(t)

	rr := putSettings(NewAPI(service, WithAuditWriter(writer)), uuid.New(), `{"settings":{"anonymousHistoryEnabled":true}}`)

	assert.Equal(t, http.StatusInternalServerError, rr.Code)
}

func TestPutSettings_MalformedBodyIsNotRecorded(t *testing.T) {
	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(Defaults()).Maybe()
	writer := auditlog.NewMockWriter(t)

	rr := putSettings(NewAPI(service, WithAuditWriter(writer)), uuid.New(), `{"settings":null}`)

	assert.Equal(t, http.StatusBadRequest, rr.Code)
}

func TestPutSettings_StoredChangeSucceedsWhenRecordingFails(t *testing.T) {
	actor := uuid.New()
	before := Defaults()
	before.AnonymousHistoryEnabled = false
	after := before.clone()
	after.AnonymousHistoryEnabled = true
	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(before)
	service.EXPECT().Update(mock.Anything, mock.Anything, actor).Return(after, nil).Once()
	writer := auditlog.NewMockWriter(t)
	entries := recordWrites(writer, errors.New("connection lost"))

	rr := putSettings(NewAPI(service, WithAuditWriter(writer)), actor, `{"settings":{"anonymousHistoryEnabled":true}}`)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	assert.JSONEq(t, `true`, string(decodeSettingsBody(t, rr)["anonymousHistoryEnabled"]))
	assert.Len(t, *entries, 1, "the change was attempted to be recorded")
}

func TestPutSettings_UnchangedKeysOfThePatchAreNotRecorded(t *testing.T) {
	actor := uuid.New()
	before := Defaults()
	before.AnonymousJoinEnabled = true
	before.AnonymousHistoryEnabled = false
	after := before.clone()
	after.AnonymousHistoryEnabled = true
	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(before)
	service.EXPECT().Update(mock.Anything, mock.Anything, actor).Return(after, nil).Once()
	writer := auditlog.NewMockWriter(t)
	entries := recordWrites(writer, nil)

	rr := putSettings(NewAPI(service, WithAuditWriter(writer)), actor,
		`{"settings":{"anonymousJoinEnabled":true,"anonymousHistoryEnabled":true}}`)

	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
	require.Len(t, *entries, 1, "only the changed key is recorded")
	assert.Equal(t, "anonymousHistoryEnabled", (*entries)[0].Target.ID)
}

func TestPutSettings_PatchWithoutChangeRecordsNothing(t *testing.T) {
	actor := uuid.New()
	before := Defaults()
	before.AllowedAccessPolicies = []string{AccessPolicyPublic, AccessPolicyByInvite}
	service := NewMockSettingsService(t)
	service.EXPECT().Current(mock.Anything).Return(before)
	service.EXPECT().Update(mock.Anything, mock.Anything, actor).Return(before.clone(), nil).Once()
	// the writer mock has no expectations: recording anything fails the test
	writer := auditlog.NewMockWriter(t)

	rr := putSettings(NewAPI(service, WithAuditWriter(writer)), actor,
		`{"settings":{"allowedAccessPolicies":["PUBLIC","BY_INVITE"]}}`)

	assert.Equal(t, http.StatusOK, rr.Code, rr.Body.String())
}
