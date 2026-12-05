package api

import (
	"database/sql"
	"net/http"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/common"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
)

func newAdminManagementRouterFixture(t *testing.T) *routerFixture {
	t.Helper()
	f := newRouterFixture(t, func(e *instancesettings.Effective) {},
		WithAdminAdminsRoutes(markerRouter("admin-admins")),
		WithAdminUsersRegistrar(markerRegistrar("admin-users", "/{id}")),
	)
	f.auth.EXPECT().Exists(mock.Anything).Return(false).Maybe()
	return f
}

func TestRouter_AdminManagementRoutesAreMountedForInstanceAdmins(t *testing.T) {
	userID := uuid.New().String()
	paths := map[string]string{
		"/admin/admins":           "admin-admins",
		"/admin/users/" + userID:  "admin-users:/admin/users/" + userID,
		"/admin/admins/" + userID: "admin-admins:/admin/admins/" + userID,
	}

	for path, marker := range paths {
		t.Run(path, func(t *testing.T) {
			f := newAdminManagementRouterFixture(t)
			_, token := f.signedIn(common.Google, users.InstanceRoleAdmin)

			rr := f.serve(http.MethodGet, path, token)

			assert.Equal(t, http.StatusOK, rr.Code)
			assert.Equal(t, marker, rr.Body.String())
		})
	}
}

func TestRouter_AdminManagementRoutesRejectEveryoneElse(t *testing.T) {
	paths := []string{"/admin/admins", "/admin/users/" + uuid.New().String()}

	callers := []struct {
		name           string
		signIn         func(f *routerFixture) string
		expectedStatus int
		expectedCode   string
	}{
		{name: "not signed in", signIn: func(*routerFixture) string { return "" }, expectedStatus: http.StatusUnauthorized},
		{name: "unknown user", signIn: func(f *routerFixture) string {
			userID := uuid.New()
			// rejected by the existence check before the role check asks for the user
			f.userDB.EXPECT().GetExistingUserIDs(mock.Anything, []uuid.UUID{userID}).Return([]uuid.UUID{}, nil).Once()
			f.userDB.EXPECT().GetUser(mock.Anything, userID).Return(users.DatabaseUser{}, sql.ErrNoRows).Maybe()
			_, token, err := f.jwt.Encode(map[string]any{"id": userID.String()})
			if err != nil {
				t.Fatal(err)
			}
			return token
		}, expectedStatus: http.StatusUnauthorized, expectedCode: "USER_DELETED"},
		{name: "anonymous user", signIn: func(f *routerFixture) string {
			_, token := f.signedIn(common.Anonymous, users.InstanceRoleUser)
			return token
		}, expectedStatus: http.StatusForbidden},
		{name: "anonymous user with stored admin role", signIn: func(f *routerFixture) string {
			_, token := f.signedIn(common.Anonymous, users.InstanceRoleAdmin)
			return token
		}, expectedStatus: http.StatusForbidden},
		{name: "user", signIn: func(f *routerFixture) string {
			_, token := f.signedIn(common.Google, users.InstanceRoleUser)
			return token
		}, expectedStatus: http.StatusForbidden},
	}

	for _, path := range paths {
		for _, caller := range callers {
			t.Run(caller.name+" "+path, func(t *testing.T) {
				f := newAdminManagementRouterFixture(t)
				token := caller.signIn(f)

				rr := f.serve(http.MethodGet, path, token)

				assert.Equal(t, caller.expectedStatus, rr.Code)
				if caller.expectedCode != "" {
					assert.Contains(t, rr.Body.String(), `"code":"`+caller.expectedCode+`"`)
				}
				assert.NotContains(t, rr.Body.String(), "admin-admins")
				assert.NotContains(t, rr.Body.String(), "admin-users")
			})
		}
	}
}
