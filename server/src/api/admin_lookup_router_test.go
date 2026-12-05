package api

import (
	"net/http"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/common"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
)

// markerRegistrar registers routes that answer with a marker, like a feature adding routes below /admin/users or
// /admin/boards.
func markerRegistrar(marker string, patterns ...string) func(chi.Router) {
	return func(r chi.Router) {
		for _, pattern := range patterns {
			r.Get(pattern, func(w http.ResponseWriter, req *http.Request) { _, _ = w.Write([]byte(marker + ":" + req.URL.Path)) })
		}
	}
}

func newAdminLookupRouterFixture(t *testing.T) *routerFixture {
	t.Helper()
	f := newRouterFixture(t, func(e *instancesettings.Effective) {},
		WithAdminUsersRegistrar(markerRegistrar("lookup", "/", "/{id}", "/{id}/boards")),
		WithAdminUsersRegistrar(markerRegistrar("export", "/{id}/export")),
		WithAdminBoardsRegistrar(markerRegistrar("boards", "/", "/{id}", "/{id}/participants")),
	)
	f.auth.EXPECT().Exists(mock.Anything).Return(false).Maybe()
	return f
}

func TestRouter_AdminLookupRoutesOfAllRegistrarsAreMountedForInstanceAdmins(t *testing.T) {
	id := uuid.New().String()
	paths := map[string]string{
		"/admin/users":                          "lookup:/admin/users",
		"/admin/users/" + id:                    "lookup:/admin/users/" + id,
		"/admin/users/" + id + "/boards":        "lookup:/admin/users/" + id + "/boards",
		"/admin/users/" + id + "/export":        "export:/admin/users/" + id + "/export",
		"/admin/boards":                         "boards:/admin/boards",
		"/admin/boards/" + id:                   "boards:/admin/boards/" + id,
		"/admin/boards/" + id + "/participants": "boards:/admin/boards/" + id + "/participants",
	}

	for path, marker := range paths {
		t.Run(path, func(t *testing.T) {
			f := newAdminLookupRouterFixture(t)
			_, token := f.signedIn(common.Google, users.InstanceRoleAdmin)

			rr := f.serve(http.MethodGet, path, token)

			assert.Equal(t, http.StatusOK, rr.Code)
			assert.Equal(t, marker, rr.Body.String())
		})
	}
}

func TestRouter_AdminLookupRoutesRejectEveryoneElse(t *testing.T) {
	id := uuid.New().String()
	paths := []string{"/admin/users?query=Ada", "/admin/users/" + id, "/admin/boards?orphaned=true", "/admin/boards/" + id + "/participants"}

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

	for _, path := range paths {
		for _, caller := range callers {
			t.Run(caller.name+" "+path, func(t *testing.T) {
				f := newAdminLookupRouterFixture(t)
				token := caller.signIn(f)

				rr := f.serve(http.MethodGet, path, token)

				assert.Equal(t, caller.expectedStatus, rr.Code)
				for _, marker := range []string{"lookup:", "export:", "boards:"} {
					assert.NotContains(t, rr.Body.String(), marker)
				}
			})
		}
	}
}
