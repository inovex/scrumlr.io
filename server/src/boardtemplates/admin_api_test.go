package boardtemplates

import (
	"bytes"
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
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/common"
)

func instanceTemplateDto(id uuid.UUID) *BoardTemplateFull {
	return &BoardTemplateFull{
		Template: &BoardTemplate{ID: id, Creator: nil, Name: new("template.lean_coffee.name"), Description: new("template.lean_coffee.description"), Favourite: new(false), CreatedAt: time.Unix(1, 0), ModifiedAt: time.Unix(1, 0)},
		ColumnTemplates: []*columntemplates.ColumnTemplate{
			{ID: uuid.New(), BoardTemplate: id, Name: "template.lean_coffee.column.lean_coffee.name", Color: common.ColorBacklogBlue, Visible: true, Index: 0},
		},
	}
}

const validInstanceTemplateBody = `{"template":{"name":"Team health check","description":"How are we doing?"},` +
	`"columns":[{"name":"Good","description":"What works","color":"goal-green","visible":true,"index":0},` +
	`{"name":"Actions","description":"What we do next","color":"backlog-blue","visible":false,"index":1}]}`

func serve(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	// clients send JSON bodies with this content type, which the request decoding relies on
	request.Header.Set("Content-Type", "application/json")
	handler.ServeHTTP(response, request)
	return response
}

func TestRecommendedTemplates_ListMatchesContract(t *testing.T) {
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().GetRecommended(mock.Anything).Return([]*BoardTemplateFull{instanceTemplateDto(id)}, nil)

	response := serve(NewRecommendedTemplatesRouter(service), http.MethodGet, "/", "")

	require.Equal(t, http.StatusOK, response.Code)
	var raw []map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &raw))
	require.Len(t, raw, 1)
	var template map[string]any
	require.NoError(t, json.Unmarshal(raw[0]["template"], &template))
	assert.Equal(t, id.String(), template["id"])
	assert.Contains(t, template, "creator")
	assert.Nil(t, template["creator"], "instance templates have creator null")
	assert.Equal(t, false, template["favourite"])
	assert.Equal(t, "template.lean_coffee.name", template["name"])
	var columns []map[string]any
	require.NoError(t, json.Unmarshal(raw[0]["columns"], &columns))
	require.Len(t, columns, 1)
	assert.Equal(t, "backlog-blue", columns[0]["color"])
}

func TestRecommendedTemplates_NoTemplates_ReturnsEmptyJsonList(t *testing.T) {
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().GetRecommended(mock.Anything).Return([]*BoardTemplateFull{}, nil)

	response := serve(NewRecommendedTemplatesRouter(service), http.MethodGet, "/", "")

	assert.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `[]`, response.Body.String())
}

func TestRecommendedTemplates_ServiceError_IsInternalServerError(t *testing.T) {
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().GetRecommended(mock.Anything).Return(nil, errors.New("connection lost"))

	response := serve(NewRecommendedTemplatesRouter(service), http.MethodGet, "/", "")

	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

func TestRecommendedTemplates_OffersNoWriteAccess(t *testing.T) {
	// the mock has no expectations: any service call fails the test
	service := NewMockInstanceTemplateService(t)
	router := NewRecommendedTemplatesRouter(service)

	assert.Equal(t, http.StatusMethodNotAllowed, serve(router, http.MethodPost, "/", validInstanceTemplateBody).Code)
	assert.NotEqual(t, http.StatusOK, serve(router, http.MethodPut, "/"+uuid.New().String(), validInstanceTemplateBody).Code)
	assert.NotEqual(t, http.StatusNoContent, serve(router, http.MethodDelete, "/"+uuid.New().String(), "").Code)
}

func TestAdminTemplates_List(t *testing.T) {
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().GetRecommended(mock.Anything).Return([]*BoardTemplateFull{instanceTemplateDto(id)}, nil)

	response := serve(NewAdminTemplatesRouter(service), http.MethodGet, "/", "")

	require.Equal(t, http.StatusOK, response.Code)
	var result []*BoardTemplateFull
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Len(t, result, 1)
	assert.Equal(t, id, result[0].Template.ID)
	assert.Nil(t, result[0].Template.Creator)
}

func TestAdminTemplates_Create_ReturnsCreatedInstanceTemplate(t *testing.T) {
	id := uuid.New()
	var expected InstanceTemplateRequest
	require.NoError(t, json.Unmarshal([]byte(validInstanceTemplateBody), &expected))
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().CreateInstanceTemplate(mock.Anything, expected).Return(instanceTemplateDto(id), nil)

	response := serve(NewAdminTemplatesRouter(service), http.MethodPost, "/", validInstanceTemplateBody)

	require.Equal(t, http.StatusCreated, response.Code)
	var result BoardTemplateFull
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	assert.Equal(t, id, result.Template.ID)
	assert.Nil(t, result.Template.Creator)
}

func TestAdminTemplates_Create_UndecodableBody_IsBadRequest(t *testing.T) {
	bodies := map[string]string{
		"malformed json": `{"template":`,
		"unknown color":  `{"template":{"name":"x","description":""},"columns":[{"name":"a","description":"","color":"rainbow","visible":true,"index":0}]}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			// the mock has no expectations: the service must not be called
			service := NewMockInstanceTemplateService(t)

			response := serve(NewAdminTemplatesRouter(service), http.MethodPost, "/", body)

			assert.Equal(t, http.StatusBadRequest, response.Code)
		})
	}
}

func TestAdminTemplates_Create_RejectedByValidation_IsBadRequest(t *testing.T) {
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().CreateInstanceTemplate(mock.Anything, mock.Anything).
		Return(nil, CreateBoardTemplateError(BadRequest, "at least one column is required", errors.New("no columns")))

	response := serve(NewAdminTemplatesRouter(service), http.MethodPost, "/", `{"template":{"name":"x","description":""},"columns":[]}`)

	assert.Equal(t, http.StatusBadRequest, response.Code)
}

func TestAdminTemplates_Replace_ReturnsReplacedTemplate(t *testing.T) {
	id := uuid.New()
	var expected InstanceTemplateRequest
	require.NoError(t, json.Unmarshal([]byte(validInstanceTemplateBody), &expected))
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().ReplaceInstanceTemplate(mock.Anything, id, expected).Return(instanceTemplateDto(id), nil)

	response := serve(NewAdminTemplatesRouter(service), http.MethodPut, "/"+id.String(), validInstanceTemplateBody)

	require.Equal(t, http.StatusOK, response.Code)
	var result BoardTemplateFull
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	assert.Equal(t, id, result.Template.ID)
}

func TestAdminTemplates_Replace_TemplateOfUserOrUnknown_IsNotFound(t *testing.T) {
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().ReplaceInstanceTemplate(mock.Anything, id, mock.Anything).
		Return(nil, CreateBoardTemplateError(NotFound, "no instance template found", sql.ErrNoRows))

	response := serve(NewAdminTemplatesRouter(service), http.MethodPut, "/"+id.String(), validInstanceTemplateBody)

	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestAdminTemplates_Replace_UndecodableBody_IsBadRequest(t *testing.T) {
	service := NewMockInstanceTemplateService(t)

	response := serve(NewAdminTemplatesRouter(service), http.MethodPut, "/"+uuid.New().String(), `{"template":`)

	assert.Equal(t, http.StatusBadRequest, response.Code)
}

func TestAdminTemplates_Delete_ReturnsNoContent(t *testing.T) {
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().DeleteInstanceTemplate(mock.Anything, id).Return(nil)

	response := serve(NewAdminTemplatesRouter(service), http.MethodDelete, "/"+id.String(), "")

	assert.Equal(t, http.StatusNoContent, response.Code)
}

func TestAdminTemplates_Delete_TemplateOfUserOrUnknown_IsNotFound(t *testing.T) {
	id := uuid.New()
	service := NewMockInstanceTemplateService(t)
	service.EXPECT().DeleteInstanceTemplate(mock.Anything, id).
		Return(CreateBoardTemplateError(NotFound, "no instance template found", sql.ErrNoRows))

	response := serve(NewAdminTemplatesRouter(service), http.MethodDelete, "/"+id.String(), "")

	assert.Equal(t, http.StatusNotFound, response.Code)
}

func TestAdminTemplates_InvalidId_IsBadRequest(t *testing.T) {
	for _, method := range []string{http.MethodPut, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			service := NewMockInstanceTemplateService(t)

			response := serve(NewAdminTemplatesRouter(service), method, "/not-a-uuid", validInstanceTemplateBody)

			assert.Equal(t, http.StatusBadRequest, response.Code)
		})
	}
}
