package users

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
)

// serveAsAdmin sends the request to the router as the given acting admin.
func serveAsAdmin(router chi.Router, actor uuid.UUID, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(context.WithValue(request.Context(), identifiers.UserIdentifier, actor))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func adminsRouter(t *testing.T) (chi.Router, *MockInstanceAdminService) {
	t.Helper()
	service := NewMockInstanceAdminService(t)
	return NewAdminsRouter(service), service
}

func adminUsersRouter(t *testing.T) (chi.Router, *MockInstanceAdminService) {
	t.Helper()
	service := NewMockInstanceAdminService(t)
	return NewAdminUsersRouter(service), service
}

// requireErrorCode asserts the status and the machine readable code of an error response.
func requireErrorCode(t *testing.T, response *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	require.Equal(t, status, response.Code, response.Body.String())
	assert.Equal(t, code, decodeJSONObject(t, response.Body.Bytes())["code"])
}

var errStoreDown = CreateUserError(Internal, "failed to get user", errors.New("connection lost"))

// GET /admin/admins

func TestAdminsAPI_ListMatchesContract(t *testing.T) {
	router, service := adminsRouter(t)
	actor := uuid.New()
	other := uuid.New()
	avatar := &common.Avatar{ClotheColor: "Black"}
	service.EXPECT().ListAdmins(mock.Anything).Return([]*User{
		{ID: actor, Name: "Ada", AccountType: common.GitHub, InstanceRole: InstanceRoleAdmin, Avatar: avatar},
		{ID: other, Name: "Bob", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleAdmin},
	}, nil)

	response := serveAsAdmin(router, actor, http.MethodGet, "/", "")

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body struct {
		Admins []map[string]any `json:"admins"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Len(t, body.Admins, 2)

	ada := body.Admins[0]
	assert.Equal(t, actor.String(), ada["id"])
	assert.Equal(t, "Ada", ada["name"])
	assert.Equal(t, string(common.GitHub), ada["accountType"])
	assert.Equal(t, true, ada["current"])
	assert.Contains(t, ada, "avatar")

	bob := body.Admins[1]
	assert.Equal(t, other.String(), bob["id"])
	assert.Equal(t, "Bob", bob["name"])
	assert.Equal(t, string(common.TypeOIDC), bob["accountType"])
	assert.Equal(t, false, bob["current"])
	assert.NotContains(t, bob, "avatar", "the avatar is only sent when there is one")
}

func TestAdminsAPI_ListMarksOnlyTheRequestingAdminAsCurrent(t *testing.T) {
	router, service := adminsRouter(t)
	actor := uuid.New()
	service.EXPECT().ListAdmins(mock.Anything).Return([]*User{
		{ID: uuid.New(), Name: "Ada", AccountType: common.Google},
		{ID: actor, Name: "Bob", AccountType: common.Google},
		{ID: uuid.New(), Name: "Cleo", AccountType: common.Google},
	}, nil)

	response := serveAsAdmin(router, actor, http.MethodGet, "/", "")

	require.Equal(t, http.StatusOK, response.Code)
	var body InstanceAdminList
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	current := 0
	for _, admin := range body.Admins {
		if admin.Current {
			current++
			assert.Equal(t, actor, admin.ID)
		}
	}
	assert.Equal(t, 1, current)
}

func TestAdminsAPI_ListIsSortedByNameIgnoringCase(t *testing.T) {
	router, service := adminsRouter(t)
	service.EXPECT().ListAdmins(mock.Anything).Return([]*User{
		{ID: uuid.New(), Name: "grace", AccountType: common.Google},
		{ID: uuid.New(), Name: "Ada", AccountType: common.Google},
		{ID: uuid.New(), Name: "bob", AccountType: common.Google},
	}, nil)

	response := serveAsAdmin(router, uuid.New(), http.MethodGet, "/", "")

	require.Equal(t, http.StatusOK, response.Code)
	var body InstanceAdminList
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	names := make([]string, 0, len(body.Admins))
	for _, admin := range body.Admins {
		names = append(names, admin.Name)
	}
	assert.Equal(t, []string{"Ada", "bob", "grace"}, names)
}

func TestAdminsAPI_ListWithoutAdminsIsAnEmptyList(t *testing.T) {
	router, service := adminsRouter(t)
	service.EXPECT().ListAdmins(mock.Anything).Return([]*User{}, nil)

	response := serveAsAdmin(router, uuid.New(), http.MethodGet, "/", "")

	require.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"admins":[]}`, response.Body.String())
}

func TestAdminsAPI_ListFailureIsInternalServerError(t *testing.T) {
	router, service := adminsRouter(t)
	service.EXPECT().ListAdmins(mock.Anything).Return(nil, errStoreDown)

	response := serveAsAdmin(router, uuid.New(), http.MethodGet, "/", "")

	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

func TestAdminsAPI_RequestWithoutSignedInUserIsUnauthorized(t *testing.T) {
	requests := []struct{ method, path, body string }{
		{http.MethodGet, "/", ""},
		{http.MethodPost, "/", `{"userId":"` + uuid.New().String() + `"}`},
		{http.MethodDelete, "/" + uuid.New().String(), ""},
	}
	for _, req := range requests {
		t.Run(req.method, func(t *testing.T) {
			router, _ := adminsRouter(t) // no expectations: the service must not be called

			request := httptest.NewRequest(req.method, req.path, bytes.NewBufferString(req.body))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			assert.Equal(t, http.StatusUnauthorized, response.Code)
		})
	}
}

// GET /admin/users/{id}

func TestAdminUsersAPI_PreviewMatchesContract(t *testing.T) {
	router, service := adminUsersRouter(t)
	id := uuid.New()
	service.EXPECT().GetUserPreview(mock.Anything, id).Return(&AdminUserPreview{
		ID: id, Name: "Ada", AccountType: common.Microsoft, InstanceRole: InstanceRoleUser, BoardCount: 12,
	}, nil)

	response := serveAsAdmin(router, uuid.New(), http.MethodGet, "/"+id.String(), "")

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"id":"`+id.String()+`","name":"Ada","accountType":"MICROSOFT","instanceRole":"USER","boardCount":12}`, response.Body.String())
}

func TestAdminUsersAPI_PreviewOfUnknownUserIsNotFound(t *testing.T) {
	router, service := adminUsersRouter(t)
	id := uuid.New()
	service.EXPECT().GetUserPreview(mock.Anything, id).Return(nil, CreateUserError(NotFound, "user not found", nil))

	response := serveAsAdmin(router, uuid.New(), http.MethodGet, "/"+id.String(), "")

	requireErrorCode(t, response, http.StatusNotFound, "USER_NOT_FOUND")
}

func TestAdminUsersAPI_PreviewWithInvalidIDIsBadRequest(t *testing.T) {
	router, _ := adminUsersRouter(t) // no expectations: the service must not be called

	response := serveAsAdmin(router, uuid.New(), http.MethodGet, "/not-a-uuid", "")

	assert.Equal(t, http.StatusBadRequest, response.Code)
}

func TestAdminUsersAPI_PreviewFailureIsInternalServerError(t *testing.T) {
	router, service := adminUsersRouter(t)
	id := uuid.New()
	service.EXPECT().GetUserPreview(mock.Anything, id).Return(nil, errStoreDown)

	response := serveAsAdmin(router, uuid.New(), http.MethodGet, "/"+id.String(), "")

	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

// POST /admin/admins

func TestAdminsAPI_GrantNewAdminIsCreated(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&User{ID: id, Name: "Grace", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, true, nil)

	response := serveAsAdmin(router, uuid.New(), http.MethodPost, "/", `{"userId":"`+id.String()+`"}`)

	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.JSONEq(t, `{"id":"`+id.String()+`","name":"Grace","accountType":"GOOGLE","current":false}`, response.Body.String())
}

func TestAdminsAPI_GrantExistingAdminIsIdempotent(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&User{ID: id, Name: "Grace", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, false, nil)

	response := serveAsAdmin(router, uuid.New(), http.MethodPost, "/", `{"userId":"`+id.String()+`"}`)

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"id":"`+id.String()+`","name":"Grace","accountType":"GOOGLE","current":false}`, response.Body.String())
}

func TestAdminsAPI_GrantToOneselfMarksTheAdminAsCurrent(t *testing.T) {
	router, service := adminsRouter(t)
	actor := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, actor).
		Return(&User{ID: actor, Name: "Ada", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, false, nil)

	response := serveAsAdmin(router, actor, http.MethodPost, "/", `{"userId":"`+actor.String()+`"}`)

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, true, decodeJSONObject(t, response.Body.Bytes())["current"])
}

func TestAdminsAPI_GrantToUnknownUserIsNotFound(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).Return(nil, false, CreateUserError(NotFound, "user not found", nil))

	response := serveAsAdmin(router, uuid.New(), http.MethodPost, "/", `{"userId":"`+id.String()+`"}`)

	requireErrorCode(t, response, http.StatusNotFound, "USER_NOT_FOUND")
}

func TestAdminsAPI_GrantToAnonymousUserIsUnprocessable(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(nil, false, CreateUserError(BadRequest, ErrAnonymousInstanceAdmin.Error(), ErrAnonymousInstanceAdmin))

	response := serveAsAdmin(router, uuid.New(), http.MethodPost, "/", `{"userId":"`+id.String()+`"}`)

	requireErrorCode(t, response, http.StatusUnprocessableEntity, "ANONYMOUS_USER")
}

func TestAdminsAPI_GrantWithInvalidBodyIsBadRequest(t *testing.T) {
	bodies := map[string]string{
		"invalid uuid":   `{"userId":"not-a-uuid"}`,
		"missing userId": `{}`,
		"empty userId":   `{"userId":""}`,
		"no json":        `userId=1`,
		"empty body":     ``,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			router, _ := adminsRouter(t) // no expectations: the service must not be called

			response := serveAsAdmin(router, uuid.New(), http.MethodPost, "/", body)

			assert.Equal(t, http.StatusBadRequest, response.Code)
		})
	}
}

func TestAdminsAPI_GrantFailureIsInternalServerError(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).Return(nil, false, errStoreDown)

	response := serveAsAdmin(router, uuid.New(), http.MethodPost, "/", `{"userId":"`+id.String()+`"}`)

	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

// DELETE /admin/admins/{id}

func TestAdminsAPI_RevokeAdminIsNoContent(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(&User{ID: id, Name: "Grace", AccountType: common.Google, InstanceRole: InstanceRoleUser}, nil)

	response := serveAsAdmin(router, uuid.New(), http.MethodDelete, "/"+id.String(), "")

	assert.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	assert.Empty(t, response.Body.String())
}

func TestAdminsAPI_RevokeOwnRoleIsUnprocessable(t *testing.T) {
	router, _ := adminsRouter(t) // no expectations: the role must not be touched
	actor := uuid.New()

	response := serveAsAdmin(router, actor, http.MethodDelete, "/"+actor.String(), "")

	requireErrorCode(t, response, http.StatusUnprocessableEntity, "SELF_DEMOTION")
}

func TestAdminsAPI_RevokeLastAdminIsUnprocessable(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(nil, CreateUserError(BadRequest, ErrLastInstanceAdmin.Error(), ErrLastInstanceAdmin))

	response := serveAsAdmin(router, uuid.New(), http.MethodDelete, "/"+id.String(), "")

	requireErrorCode(t, response, http.StatusUnprocessableEntity, "LAST_ADMIN")
}

func TestAdminsAPI_RevokeFromNonAdminIsNotFound(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(nil, CreateUserError(BadRequest, ErrNotInstanceAdmin.Error(), ErrNotInstanceAdmin))

	response := serveAsAdmin(router, uuid.New(), http.MethodDelete, "/"+id.String(), "")

	requireErrorCode(t, response, http.StatusNotFound, "NOT_AN_ADMIN")
}

func TestAdminsAPI_RevokeFromUnknownUserIsNotFound(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(nil, CreateUserError(NotFound, "user not found", nil))

	response := serveAsAdmin(router, uuid.New(), http.MethodDelete, "/"+id.String(), "")

	requireErrorCode(t, response, http.StatusNotFound, "USER_NOT_FOUND")
}

func TestAdminsAPI_RevokeWithInvalidIDIsBadRequest(t *testing.T) {
	router, _ := adminsRouter(t) // no expectations: the service must not be called

	response := serveAsAdmin(router, uuid.New(), http.MethodDelete, "/not-a-uuid", "")

	assert.Equal(t, http.StatusBadRequest, response.Code)
}

func TestAdminsAPI_RevokeFailureIsInternalServerError(t *testing.T) {
	router, service := adminsRouter(t)
	id := uuid.New()
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(nil, errStoreDown)

	response := serveAsAdmin(router, uuid.New(), http.MethodDelete, "/"+id.String(), "")

	assert.Equal(t, http.StatusInternalServerError, response.Code)
}
