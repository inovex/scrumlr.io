package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
	"scrumlr.io/server/dataprotection"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
)

// newDataProtectionRouterFixture mounts the deletion and transfer routes next to another feature, like the server.
// The service has no expectations: it must never be called in these tests.
func newDataProtectionRouterFixture(t *testing.T) *routerFixture {
	t.Helper()
	api := dataprotection.NewAPI(dataprotection.NewMockService(t))
	f := newRouterFixture(t, func(e *instancesettings.Effective) {},
		WithAdminUsersRegistrar(markerRegistrar("lookup", "/", "/{id}")),
		WithAdminUsersRegistrar(api.RegisterUserRoutes),
		WithAdminBoardsRegistrar(markerRegistrar("boards", "/", "/{id}")),
		WithAdminBoardsRegistrar(api.RegisterBoardRoutes),
	)
	f.auth.EXPECT().Exists(mock.Anything).Return(false).Maybe()
	return f
}

type dataProtectionRoute struct{ method, path string }

func dataProtectionRoutes() []dataProtectionRoute {
	id := uuid.New().String()
	return []dataProtectionRoute{
		{http.MethodPost, "/admin/users/" + id + "/deletion-preview"},
		{http.MethodDelete, "/admin/users/" + id},
		{http.MethodDelete, "/admin/boards/" + id},
		{http.MethodPut, "/admin/boards/" + id + "/owner"},
	}
}

func TestRouter_DataProtectionRoutesAreMountedForInstanceAdmins(t *testing.T) {
	for _, route := range dataProtectionRoutes() {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			f := newDataProtectionRouterFixture(t)
			_, token := f.signedIn(common.Google, users.InstanceRoleAdmin)

			rr := f.serve(route.method, route.path, token)

			// the request has no body: reaching the handler answers 400 INVALID_REQUEST
			require.Equal(t, http.StatusBadRequest, rr.Code, rr.Body.String())
			var body map[string]any
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body))
			assert.Equal(t, dataprotection.CodeInvalidRequest, body["code"])
		})
	}
}

func TestRouter_DataProtectionRoutesKeepTheGetRoutesOfOtherFeatures(t *testing.T) {
	id := uuid.New().String()
	f := newDataProtectionRouterFixture(t)
	_, token := f.signedIn(common.Google, users.InstanceRoleAdmin)

	users := f.serve(http.MethodGet, "/admin/users/"+id, token)
	boards := f.serve(http.MethodGet, "/admin/boards/"+id, token)

	assert.Equal(t, "lookup:/admin/users/"+id, users.Body.String())
	assert.Equal(t, "boards:/admin/boards/"+id, boards.Body.String())
}

func TestRouter_DataProtectionRoutesRejectEveryoneElse(t *testing.T) {
	callers := []struct {
		name           string
		signIn         func(f *routerFixture) string
		expectedStatus int
	}{
		{name: "not signed in", signIn: func(*routerFixture) string { return "" }, expectedStatus: http.StatusUnauthorized},
		{name: "anonymous user with stored admin role", signIn: func(f *routerFixture) string {
			_, token := f.signedIn(common.Anonymous, users.InstanceRoleAdmin)
			return token
		}, expectedStatus: http.StatusForbidden},
		{name: "user", signIn: func(f *routerFixture) string {
			_, token := f.signedIn(common.Google, users.InstanceRoleUser)
			return token
		}, expectedStatus: http.StatusForbidden},
	}

	for _, route := range dataProtectionRoutes() {
		for _, caller := range callers {
			t.Run(caller.name+" "+route.method+" "+route.path, func(t *testing.T) {
				f := newDataProtectionRouterFixture(t)
				token := caller.signIn(f)

				rr := f.serve(route.method, route.path, token)

				assert.Equal(t, caller.expectedStatus, rr.Code)
			})
		}
	}
}
