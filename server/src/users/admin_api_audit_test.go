package users

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
)

func auditedAdminsRouter(t *testing.T, writer auditlog.Writer) (chi.Router, *MockInstanceAdminService) {
	t.Helper()
	service := NewMockInstanceAdminService(t)
	return NewAdminsRouter(service, WithAuditWriter(writer)), service
}

func recordAdminWrites(writer *auditlog.MockWriter, err error) *[]auditlog.Entry {
	var entries []auditlog.Entry
	writer.EXPECT().Write(mock.Anything, mock.Anything).
		Run(func(_ context.Context, entry auditlog.Entry) { entries = append(entries, entry) }).
		Return(uuid.New(), err)
	return &entries
}

func requireRoleEntry(t *testing.T, entries []auditlog.Entry, action auditlog.Action, actor, target uuid.UUID) {
	t.Helper()
	require.Len(t, entries, 1)
	entry := entries[0]
	assert.Equal(t, action, entry.Action)
	assert.Equal(t, auditlog.ActorTypeAdmin, entry.Actor.Type)
	require.NotNil(t, entry.Actor.ID)
	assert.Equal(t, actor, *entry.Actor.ID)
	require.NotNil(t, entry.Target)
	assert.Equal(t, auditlog.TargetTypeUser, entry.Target.Type)
	assert.Equal(t, target.String(), entry.Target.ID)
	assert.Equal(t, auditlog.NoDetails{}, entry.Details)
}

func TestAdminsAPI_GrantIsRecorded(t *testing.T) {
	writer := auditlog.NewMockWriter(t)
	entries := recordAdminWrites(writer, nil)
	router, service := auditedAdminsRouter(t, writer)
	actor := uuid.New()
	id := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&User{ID: id, Name: "Grace", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, true, nil)

	response := serveAsAdmin(router, actor, http.MethodPost, "/", `{"userId":"`+id.String()+`"}`)

	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	requireRoleEntry(t, *entries, auditlog.ActionAdminGranted, actor, id)
}

func TestAdminsAPI_GrantWithoutChangeIsNotRecorded(t *testing.T) {
	// the writer mock has no expectations: recording anything fails the test
	writer := auditlog.NewMockWriter(t)
	router, service := auditedAdminsRouter(t, writer)
	id := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&User{ID: id, Name: "Grace", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, false, nil)

	response := serveAsAdmin(router, uuid.New(), http.MethodPost, "/", `{"userId":"`+id.String()+`"}`)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAdminsAPI_RevokeIsRecorded(t *testing.T) {
	writer := auditlog.NewMockWriter(t)
	entries := recordAdminWrites(writer, nil)
	router, service := auditedAdminsRouter(t, writer)
	actor := uuid.New()
	id := uuid.New()
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(&User{ID: id, Name: "Grace", AccountType: common.Google, InstanceRole: InstanceRoleUser}, nil)

	response := serveAsAdmin(router, actor, http.MethodDelete, "/"+id.String(), "")

	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	requireRoleEntry(t, *entries, auditlog.ActionAdminRevoked, actor, id)
}

func TestAdminsAPI_RejectedRoleChangesAreNotRecorded(t *testing.T) {
	actor := uuid.New()
	id := uuid.New()
	tests := []struct {
		name   string
		expect func(service *MockInstanceAdminService)
		method string
		path   string
		body   string
		status int
	}{
		{name: "grant to unknown user", expect: func(s *MockInstanceAdminService) {
			s.EXPECT().GrantInstanceAdmin(mock.Anything, id).Return(nil, false, CreateUserError(NotFound, "user not found", errors.New("no rows")))
		}, method: http.MethodPost, path: "/", body: `{"userId":"` + id.String() + `"}`, status: http.StatusNotFound},
		{name: "grant to anonymous user", expect: func(s *MockInstanceAdminService) {
			s.EXPECT().GrantInstanceAdmin(mock.Anything, id).Return(nil, false, ErrAnonymousInstanceAdmin)
		}, method: http.MethodPost, path: "/", body: `{"userId":"` + id.String() + `"}`, status: http.StatusUnprocessableEntity},
		{name: "grant with invalid body", expect: func(*MockInstanceAdminService) {}, method: http.MethodPost, path: "/", body: `{"userId":"nope"}`, status: http.StatusBadRequest},
		{name: "revoke own role", expect: func(*MockInstanceAdminService) {}, method: http.MethodDelete, path: "/" + actor.String(), status: http.StatusUnprocessableEntity},
		{name: "revoke the last admin", expect: func(s *MockInstanceAdminService) {
			s.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(nil, ErrLastInstanceAdmin)
		}, method: http.MethodDelete, path: "/" + id.String(), status: http.StatusUnprocessableEntity},
		{name: "revoke from a non admin", expect: func(s *MockInstanceAdminService) {
			s.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(nil, ErrNotInstanceAdmin)
		}, method: http.MethodDelete, path: "/" + id.String(), status: http.StatusNotFound},
		{name: "list", expect: func(s *MockInstanceAdminService) {
			s.EXPECT().ListAdmins(mock.Anything).Return([]*User{}, nil)
		}, method: http.MethodGet, path: "/", status: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// the writer mock has no expectations: recording anything fails the test
			writer := auditlog.NewMockWriter(t)
			router, service := auditedAdminsRouter(t, writer)
			tt.expect(service)

			response := serveAsAdmin(router, actor, tt.method, tt.path, tt.body)

			assert.Equal(t, tt.status, response.Code, response.Body.String())
		})
	}
}

func TestAdminsAPI_RoleChangeSucceedsWhenRecordingFails(t *testing.T) {
	writer := auditlog.NewMockWriter(t)
	entries := recordAdminWrites(writer, errors.New("connection lost"))
	router, service := auditedAdminsRouter(t, writer)
	id := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&User{ID: id, Name: "Grace", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, true, nil)

	response := serveAsAdmin(router, uuid.New(), http.MethodPost, "/", `{"userId":"`+id.String()+`"}`)

	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.JSONEq(t, `{"id":"`+id.String()+`","name":"Grace","accountType":"GOOGLE","current":false}`, response.Body.String())
	assert.Len(t, *entries, 1)
}
