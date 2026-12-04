package users

import (
	"bytes"
	"encoding/json"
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
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/technical_helper"
)

func decodeJSONObject(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var obj map[string]any
	require.NoError(t, json.Unmarshal(body, &obj))
	return obj
}

func TestApiGetUser_CurrentUserIncludesInstanceRole(t *testing.T) {
	for _, role := range []InstanceRole{InstanceRoleAdmin, InstanceRoleUser} {
		t.Run(string(role), func(t *testing.T) {
			userID := uuid.New()
			service := NewMockUserService(t)
			service.EXPECT().Get(mock.Anything, userID).
				Return(&User{ID: userID, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: role}, nil)
			api := NewUserApi(service, sessions.NewMockSessionService(t), true, true)

			rr := httptest.NewRecorder()
			req := technical_helper.NewTestRequestBuilder("GET", "/", nil).
				AddToContext(identifiers.UserIdentifier, userID)
			api.GetUser(rr, req.Request())

			require.Equal(t, http.StatusOK, rr.Result().StatusCode)
			body := decodeJSONObject(t, rr.Body.Bytes())
			assert.Equal(t, string(role), body["instanceRole"])
			assert.Equal(t, userID.String(), body["id"])
			assert.Equal(t, "Ada", body["name"])
			assert.Equal(t, string(common.TypeOIDC), body["accountType"])
		})
	}
}

func TestApiGetUserByID_DoesNotExposeInstanceRole(t *testing.T) {
	other := User{ID: uuid.New(), Name: "Grace", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleAdmin}
	service := NewMockUserService(t)
	service.EXPECT().Get(mock.Anything, other.ID).Return(&other, nil)
	api := NewUserApi(service, sessions.NewMockSessionService(t), true, true)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder("GET", "/", nil).
		AddToContext(identifiers.UserIdentifier, uuid.New())
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("user", other.ID.String())
	req.AddToContext(chi.RouteCtxKey, rctx)
	api.GetUserByID(rr, req.Request())

	require.Equal(t, http.StatusOK, rr.Result().StatusCode)
	body := decodeJSONObject(t, rr.Body.Bytes())
	assert.NotContains(t, body, "instanceRole")
	assert.NotContains(t, rr.Body.String(), "ADMIN")
}

func TestApiGetUsersFromBoard_DoesNotExposeInstanceRole(t *testing.T) {
	boardID := uuid.New()
	participants := []*User{
		{ID: uuid.New(), Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleAdmin},
		{ID: uuid.New(), Name: "Bob", AccountType: common.Anonymous, InstanceRole: InstanceRoleUser},
	}
	service := NewMockUserService(t)
	service.EXPECT().GetBoardUsers(mock.Anything, boardID).Return(participants, nil)
	api := NewUserApi(service, sessions.NewMockSessionService(t), true, true)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder("GET", "/", nil).
		AddToContext(identifiers.BoardIdentifier, boardID)
	api.GetUsersFromBoard(rr, req.Request())

	require.Equal(t, http.StatusOK, rr.Result().StatusCode)
	var body []map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
	require.Len(t, body, 2)
	for _, participant := range body {
		assert.NotContains(t, participant, "instanceRole")
	}
	assert.NotContains(t, rr.Body.String(), "ADMIN")
}

func TestApiUpdateUser_IgnoresInstanceRoleInBody(t *testing.T) {
	userID := uuid.New()
	service := NewMockUserService(t)
	// Only the plain profile update may reach the service; any role change would be an unexpected call.
	service.EXPECT().Update(mock.Anything, UserUpdateRequest{ID: userID, Name: "Ada"}).
		Return(&User{ID: userID, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleUser}, nil)
	api := NewUserApi(service, sessions.NewMockSessionService(t), true, true)

	rr := httptest.NewRecorder()
	body := []byte(`{"name":"Ada","instanceRole":"ADMIN"}`)
	req := technical_helper.NewTestRequestBuilder("PUT", "/", bytes.NewReader(body)).
		AddToContext(identifiers.UserIdentifier, userID)
	api.Update(rr, req.Request())

	require.Equal(t, http.StatusOK, rr.Result().StatusCode)
	assert.NotContains(t, rr.Body.String(), "ADMIN")
}
