package api

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/auth"
	"scrumlr.io/server/common"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
)

func TestRouter_ExistingUserPassesTheExistenceCheck(t *testing.T) {
	checker := auth.NewMockUserExistenceChecker(t)
	f := newRouterFixture(t, func(e *instancesettings.Effective) {}, WithUserExistenceChecker(checker))
	userID, token := f.signedIn(common.Anonymous, users.InstanceRoleUser)
	checker.EXPECT().UserExists(mock.Anything, userID).Return(true, nil).Once()

	rr := f.serve(http.MethodGet, "/templates/recommended", token)

	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestRouter_DeletedUserIsUnauthorizedOnProtectedRoutes(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		upgrade bool
	}{
		{name: "user route", path: "/templates/recommended"},
		{name: "admin route, before the role check", path: "/admin/settings"},
		{name: "board websocket, before the upgrade", path: "/boards/" + uuid.New().String(), upgrade: true},
		{name: "session request websocket, before the upgrade", path: "/boards/" + uuid.New().String() + "/requests/" + uuid.New().String(), upgrade: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			checker := auth.NewMockUserExistenceChecker(t)
			f := newRouterFixture(t, func(e *instancesettings.Effective) {}, WithUserExistenceChecker(checker))
			userID, token := f.signedIn(common.Anonymous, users.InstanceRoleUser)
			checker.EXPECT().UserExists(mock.Anything, userID).Return(false, nil).Once()

			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			req.Header.Set("Authorization", "BEARER "+token)
			if tt.upgrade {
				req.Header.Set("Connection", "Upgrade")
				req.Header.Set("Upgrade", "websocket")
			}
			rr := httptest.NewRecorder()
			f.router.ServeHTTP(rr, req)

			assert.Equal(t, http.StatusUnauthorized, rr.Code)
			assert.JSONEq(t, `{"status":"Unauthorized.","error":"user does not exist","code":"USER_DELETED"}`, rr.Body.String())
		})
	}
}
