package boardtemplates

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
)

// serveAsAdmin sends the request as the given acting admin.
func serveAsAdmin(handler http.Handler, actor uuid.UUID, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(context.WithValue(request.Context(), identifiers.UserIdentifier, actor))
	handler.ServeHTTP(response, request)
	return response
}

// templateWithColumns is an instance template with the given number of columns.
func templateWithColumns(id uuid.UUID, columns int) *BoardTemplateFull {
	result := &BoardTemplateFull{
		Template: &BoardTemplate{ID: id, Name: new("Team health check"), Description: new("How are we doing?"), Favourite: new(false), CreatedAt: time.Unix(1, 0), ModifiedAt: time.Unix(1, 0)},
	}
	for i := 0; i < columns; i++ {
		result.ColumnTemplates = append(result.ColumnTemplates, &columntemplates.ColumnTemplate{ID: uuid.New(), BoardTemplate: id, Name: "Column", Color: common.ColorGoalGreen, Visible: true, Index: i})
	}
	return result
}

func recordTemplateWrites(writer *auditlog.MockWriter, err error) *[]auditlog.Entry {
	var entries []auditlog.Entry
	writer.EXPECT().Write(mock.Anything, mock.Anything).
		Run(func(_ context.Context, entry auditlog.Entry) { entries = append(entries, entry) }).
		Return(uuid.New(), err)
	return &entries
}

func requireTemplateEntry(t *testing.T, entries []auditlog.Entry, action auditlog.Action, actor, template uuid.UUID) auditlog.Entry {
	t.Helper()
	require.Len(t, entries, 1)
	entry := entries[0]
	assert.Equal(t, action, entry.Action)
	assert.Equal(t, auditlog.ActorTypeAdmin, entry.Actor.Type)
	require.NotNil(t, entry.Actor.ID)
	assert.Equal(t, actor, *entry.Actor.ID)
	require.NotNil(t, entry.Target)
	assert.Equal(t, auditlog.TargetTypeTemplate, entry.Target.Type)
	assert.Equal(t, template.String(), entry.Target.ID)
	return entry
}

func TestAdminTemplates_CreateIsRecordedWithColumnCount(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().CreateInstanceTemplate(mock.Anything, mock.Anything).Return(templateWithColumns(id, 2), nil)
	writer := auditlog.NewMockWriter(t)
	entries := recordTemplateWrites(writer, nil)

	response := serveAsAdmin(NewAdminTemplatesRouter(service, WithAuditWriter(writer)), actor, http.MethodPost, "/", validInstanceTemplateBody)

	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	entry := requireTemplateEntry(t, *entries, auditlog.ActionTemplateCreated, actor, id)
	assert.Equal(t, auditlog.TemplateDetails{ColumnCount: 2}, entry.Details)
}

func TestAdminTemplates_ReplaceIsRecordedWithColumnCount(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().ReplaceInstanceTemplate(mock.Anything, id, mock.Anything).Return(templateWithColumns(id, 3), nil)
	writer := auditlog.NewMockWriter(t)
	entries := recordTemplateWrites(writer, nil)

	response := serveAsAdmin(NewAdminTemplatesRouter(service, WithAuditWriter(writer)), actor, http.MethodPut, "/"+id.String(), validInstanceTemplateBody)

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	entry := requireTemplateEntry(t, *entries, auditlog.ActionTemplateUpdated, actor, id)
	assert.Equal(t, auditlog.TemplateDetails{ColumnCount: 3}, entry.Details)
}

func TestAdminTemplates_DeleteIsRecorded(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	// reading the template before deleting it (e.g. to count its columns) is allowed
	service.EXPECT().GetRecommended(mock.Anything).Return([]*BoardTemplateFull{templateWithColumns(id, 2)}, nil).Maybe()
	service.EXPECT().DeleteInstanceTemplate(mock.Anything, id).Return(nil)
	writer := auditlog.NewMockWriter(t)
	entries := recordTemplateWrites(writer, nil)

	response := serveAsAdmin(NewAdminTemplatesRouter(service, WithAuditWriter(writer)), actor, http.MethodDelete, "/"+id.String(), "")

	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	entry := requireTemplateEntry(t, *entries, auditlog.ActionTemplateDeleted, actor, id)
	_, ok := entry.Details.(auditlog.TemplateDetails)
	assert.True(t, ok, "template.deleted carries TemplateDetails, got %T", entry.Details)
}

func TestAdminTemplates_AuditEntriesContainNoTemplateTexts(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().CreateInstanceTemplate(mock.Anything, mock.Anything).Return(templateWithColumns(id, 2), nil)
	writer := auditlog.NewMockWriter(t)
	entries := recordTemplateWrites(writer, nil)

	response := serveAsAdmin(NewAdminTemplatesRouter(service, WithAuditWriter(writer)), actor, http.MethodPost, "/", validInstanceTemplateBody)

	require.Equal(t, http.StatusCreated, response.Code)
	require.Len(t, *entries, 1)
	serialized, err := json.Marshal((*entries)[0].Details)
	require.NoError(t, err)
	for _, text := range []string{"Team health check", "How are we doing?", "Good", "What works", "Actions"} {
		assert.NotContains(t, string(serialized), text)
	}
}

func TestAdminTemplates_FailedChangesAreNotRecorded(t *testing.T) {
	id := uuid.New()
	notFound := CreateBoardTemplateError(NotFound, "no instance template found", sql.ErrNoRows)
	tests := []struct {
		name   string
		expect func(service *MockInstanceTemplateService)
		method string
		path   string
		body   string
		status int
	}{
		{name: "create rejected by validation", expect: func(s *MockInstanceTemplateService) {
			s.EXPECT().CreateInstanceTemplate(mock.Anything, mock.Anything).
				Return(nil, CreateBoardTemplateError(BadRequest, "at least one column is required", errors.New("no columns")))
		}, method: http.MethodPost, path: "/", body: `{"template":{"name":"x","description":""},"columns":[]}`, status: http.StatusBadRequest},
		{name: "create with malformed body", expect: func(*MockInstanceTemplateService) {}, method: http.MethodPost, path: "/", body: `{"template":`, status: http.StatusBadRequest},
		{name: "replace unknown template", expect: func(s *MockInstanceTemplateService) {
			s.EXPECT().ReplaceInstanceTemplate(mock.Anything, id, mock.Anything).Return(nil, notFound)
		}, method: http.MethodPut, path: "/" + id.String(), body: validInstanceTemplateBody, status: http.StatusNotFound},
		{name: "delete unknown template", expect: func(s *MockInstanceTemplateService) {
			s.EXPECT().GetRecommended(mock.Anything).Return([]*BoardTemplateFull{}, nil).Maybe()
			s.EXPECT().DeleteInstanceTemplate(mock.Anything, id).Return(notFound).Maybe()
		}, method: http.MethodDelete, path: "/" + id.String(), status: http.StatusNotFound},
		{name: "list", expect: func(s *MockInstanceTemplateService) {
			s.EXPECT().GetRecommended(mock.Anything).Return([]*BoardTemplateFull{}, nil)
		}, method: http.MethodGet, path: "/", status: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewMockInstanceTemplateService(t)
			tt.expect(service)
			// the writer mock has no expectations: recording anything fails the test
			writer := auditlog.NewMockWriter(t)

			response := serveAsAdmin(NewAdminTemplatesRouter(service, WithAuditWriter(writer)), uuid.New(), tt.method, tt.path, tt.body)

			assert.Equal(t, tt.status, response.Code, response.Body.String())
		})
	}
}

func TestAdminTemplates_ChangeSucceedsWhenRecordingFails(t *testing.T) {
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().ReplaceInstanceTemplate(mock.Anything, id, mock.Anything).Return(templateWithColumns(id, 2), nil)
	writer := auditlog.NewMockWriter(t)
	entries := recordTemplateWrites(writer, errors.New("connection lost"))

	response := serveAsAdmin(NewAdminTemplatesRouter(service, WithAuditWriter(writer)), uuid.New(), http.MethodPut, "/"+id.String(), validInstanceTemplateBody)

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result BoardTemplateFull
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	assert.Equal(t, id, result.Template.ID)
	assert.Len(t, *entries, 1)
}

func TestAdminTemplates_DeleteIsRecordedWithTheColumnCountReadBeforeDeleting(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	deleted := false
	service.EXPECT().GetRecommended(mock.Anything).
		RunAndReturn(func(context.Context) ([]*BoardTemplateFull, error) {
			assert.False(t, deleted, "the template is read before it is deleted")
			return []*BoardTemplateFull{templateWithColumns(uuid.New(), 5), templateWithColumns(id, 2)}, nil
		}).Once()
	service.EXPECT().DeleteInstanceTemplate(mock.Anything, id).
		RunAndReturn(func(context.Context, uuid.UUID) error {
			deleted = true
			return nil
		}).Once()
	writer := auditlog.NewMockWriter(t)
	entries := recordTemplateWrites(writer, nil)

	response := serveAsAdmin(NewAdminTemplatesRouter(service, WithAuditWriter(writer)), actor, http.MethodDelete, "/"+id.String(), "")

	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	entry := requireTemplateEntry(t, *entries, auditlog.ActionTemplateDeleted, actor, id)
	assert.Equal(t, auditlog.TemplateDetails{ColumnCount: 2}, entry.Details)
}

func TestAdminTemplates_DeleteIsRecordedWithoutColumnCountWhenTheTemplateCannotBeRead(t *testing.T) {
	tests := []struct {
		name    string
		listing []*BoardTemplateFull
		listErr error
	}{
		{name: "reading fails", listErr: errors.New("connection lost")},
		{name: "template is not listed", listing: []*BoardTemplateFull{templateWithColumns(uuid.New(), 3)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actor := uuid.New()
			id := uuid.New()
			service := NewMockInstanceTemplateService(t)
			service.EXPECT().GetRecommended(mock.Anything).Return(tt.listing, tt.listErr).Once()
			service.EXPECT().DeleteInstanceTemplate(mock.Anything, id).Return(nil).Once()
			writer := auditlog.NewMockWriter(t)
			entries := recordTemplateWrites(writer, nil)

			response := serveAsAdmin(NewAdminTemplatesRouter(service, WithAuditWriter(writer)), actor, http.MethodDelete, "/"+id.String(), "")

			require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
			entry := requireTemplateEntry(t, *entries, auditlog.ActionTemplateDeleted, actor, id)
			serialized, err := json.Marshal(entry.Details)
			require.NoError(t, err)
			assert.JSONEq(t, `{}`, string(serialized), "the deletion is recorded without a column count")
		})
	}
}
