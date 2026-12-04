package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
)

// adminAreaRouter mounts a route with a path parameter behind InstanceAdminContext, like the admin routes are.
func adminAreaRouter(server *Server, userID *uuid.UUID) (chi.Router, *bool) {
	reached := false
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if userID != nil {
				req = req.WithContext(context.WithValue(req.Context(), identifiers.UserIdentifier, *userID))
			}
			next.ServeHTTP(w, req)
		})
	})
	r.Route("/admin", func(r chi.Router) {
		r.Use(server.InstanceAdminContext)
		r.Route("/users", func(r chi.Router) {
			r.Put("/{id}", func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(http.StatusOK)
			})
		})
	})
	return r, &reached
}

func auditedInstanceAdminServer(t *testing.T, user users.DatabaseUser, lookupErr error, writer auditlog.Writer) *Server {
	t.Helper()
	server := instanceAdminServer(t, user, lookupErr)
	WithAuditWriter(writer)(server)
	return server
}

func TestInstanceAdminContext_RecordsDeniedAccessWithRoutePatternOnly(t *testing.T) {
	tests := []struct {
		name        string
		accountType common.AccountType
		role        users.InstanceRole
	}{
		{name: "user without admin role", accountType: common.Google, role: users.InstanceRoleUser},
		{name: "anonymous user", accountType: common.Anonymous, role: users.InstanceRoleUser},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.New()
			target := uuid.New()
			writer := auditlog.NewMockWriter(t)
			var recorded auditlog.Entry
			writer.EXPECT().Write(mock.Anything, mock.Anything).
				Run(func(_ context.Context, entry auditlog.Entry) { recorded = entry }).
				Return(uuid.New(), nil).Once()
			server := auditedInstanceAdminServer(t, users.DatabaseUser{ID: userID, Name: "Someone", AccountType: tt.accountType, InstanceRole: tt.role}, nil, writer)
			router, reached := adminAreaRouter(server, &userID)

			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest(http.MethodPut, "/admin/users/"+target.String()+"?query=secret-term", nil))

			assert.Equal(t, http.StatusForbidden, rr.Code)
			assert.False(t, *reached)
			assert.Equal(t, auditlog.ActionAccessDenied, recorded.Action)
			assert.Equal(t, auditlog.OutcomeDenied, recorded.Outcome)
			require.NotNil(t, recorded.Actor.ID)
			assert.Equal(t, userID, *recorded.Actor.ID)
			assert.Nil(t, recorded.Target)
			details, ok := recorded.Details.(auditlog.AccessDeniedDetails)
			require.True(t, ok, "access.denied carries AccessDeniedDetails, got %T", recorded.Details)
			assert.Equal(t, http.MethodPut, details.Method)
			assert.Equal(t, "/admin/users/{id}", details.Route, "the route pattern, not the requested path")
			assert.NotContains(t, details.Route, target.String())
			assert.NotContains(t, details.Route, "secret-term", "the query is never recorded")
		})
	}
}

func TestInstanceAdminContext_DeniedAccessStaysForbiddenWhenRecordingFails(t *testing.T) {
	userID := uuid.New()
	writer := auditlog.NewMockWriter(t)
	writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.Nil(), errors.New("connection lost")).Once()
	server := auditedInstanceAdminServer(t, users.DatabaseUser{ID: userID, Name: "Someone", AccountType: common.Google, InstanceRole: users.InstanceRoleUser}, nil, writer)
	router, reached := adminAreaRouter(server, &userID)

	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodPut, "/admin/users/"+uuid.New().String(), nil))

	assert.Equal(t, http.StatusForbidden, rr.Code)
	assert.False(t, *reached)
}

func TestInstanceAdminContext_RecordsNothingUnlessAccessIsDenied(t *testing.T) {
	tests := []struct {
		name           string
		user           users.DatabaseUser
		lookupErr      error
		signedIn       bool
		expectedStatus int
	}{
		{name: "admin passes", user: users.DatabaseUser{Name: "Ada", AccountType: common.Google, InstanceRole: users.InstanceRoleAdmin}, signedIn: true, expectedStatus: http.StatusOK},
		{name: "not signed in", signedIn: false, expectedStatus: http.StatusUnauthorized},
		{name: "user no longer stored", lookupErr: sql.ErrNoRows, signedIn: true, expectedStatus: http.StatusUnauthorized},
		{name: "role lookup fails", lookupErr: errors.New("database unavailable"), signedIn: true, expectedStatus: http.StatusInternalServerError},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.New()
			tt.user.ID = userID
			// the writer mock has no expectations: recording anything fails the test
			writer := auditlog.NewMockWriter(t)
			var server *Server
			if tt.signedIn {
				server = auditedInstanceAdminServer(t, tt.user, tt.lookupErr, writer)
			} else {
				server = &Server{users: users.NewMockUserService(t), settings: newStaticSettings(instancesettings.Defaults())}
				WithAuditWriter(writer)(server)
			}
			var id *uuid.UUID
			if tt.signedIn {
				id = &userID
			}
			router, _ := adminAreaRouter(server, id)

			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, httptest.NewRequest(http.MethodPut, "/admin/users/"+uuid.New().String(), nil))

			assert.Equal(t, tt.expectedStatus, rr.Code)
		})
	}
}

// --- /admin/audit-log ---

func newAuditLogRouterFixture(t *testing.T) *routerFixture {
	t.Helper()
	f := newRouterFixture(t, func(e *instancesettings.Effective) {}, WithAdminAuditLogRoutes(markerRouter("admin-audit-log")))
	f.auth.EXPECT().Exists(mock.Anything).Return(false).Maybe()
	return f
}

func TestRouter_AuditLogIsMountedForInstanceAdmins(t *testing.T) {
	entryID := uuid.New().String()
	paths := map[string]string{
		"/admin/audit-log":                     "admin-audit-log",
		"/admin/audit-log/" + entryID:          "admin-audit-log:/admin/audit-log/" + entryID,
		"/admin/audit-log?action=user.deleted": "admin-audit-log",
	}

	for path, marker := range paths {
		t.Run(path, func(t *testing.T) {
			f := newAuditLogRouterFixture(t)
			_, token := f.signedIn(common.Google, users.InstanceRoleAdmin)

			rr := f.serve(http.MethodGet, path, token)

			assert.Equal(t, http.StatusOK, rr.Code)
			assert.Equal(t, marker, rr.Body.String())
		})
	}
}

func TestRouter_AuditLogRejectsEveryoneElse(t *testing.T) {
	callers := []struct {
		name           string
		signIn         func(f *routerFixture) string
		expectedStatus int
	}{
		{name: "not signed in", signIn: func(*routerFixture) string { return "" }, expectedStatus: http.StatusUnauthorized},
		{name: "anonymous user", signIn: func(f *routerFixture) string {
			_, token := f.signedIn(common.Anonymous, users.InstanceRoleUser)
			return token
		}, expectedStatus: http.StatusForbidden},
		{name: "user", signIn: func(f *routerFixture) string {
			_, token := f.signedIn(common.Google, users.InstanceRoleUser)
			return token
		}, expectedStatus: http.StatusForbidden},
	}

	for _, caller := range callers {
		t.Run(caller.name, func(t *testing.T) {
			f := newAuditLogRouterFixture(t)
			token := caller.signIn(f)

			rr := f.serve(http.MethodGet, "/admin/audit-log", token)

			assert.Equal(t, caller.expectedStatus, rr.Code)
			assert.NotContains(t, rr.Body.String(), "admin-audit-log")
		})
	}
}

func TestRouter_DeniedAccessToTheAdminAreaIsRecorded(t *testing.T) {
	writer := auditlog.NewMockWriter(t)
	var recorded auditlog.Entry
	writer.EXPECT().Write(mock.Anything, mock.Anything).
		Run(func(_ context.Context, entry auditlog.Entry) { recorded = entry }).
		Return(uuid.New(), nil).Once()
	f := newRouterFixture(t, func(e *instancesettings.Effective) {},
		WithAdminAuditLogRoutes(markerRouter("admin-audit-log")),
		WithAuditWriter(writer),
	)
	f.auth.EXPECT().Exists(mock.Anything).Return(false).Maybe()
	userID, token := f.signedIn(common.Google, users.InstanceRoleUser)

	rr := f.serve(http.MethodGet, "/admin/audit-log?actorId="+uuid.New().String(), token)

	assert.Equal(t, http.StatusForbidden, rr.Code)
	assert.Equal(t, auditlog.ActionAccessDenied, recorded.Action)
	require.NotNil(t, recorded.Actor.ID)
	assert.Equal(t, userID, *recorded.Actor.ID)
	details, ok := recorded.Details.(auditlog.AccessDeniedDetails)
	require.True(t, ok, "got %T", recorded.Details)
	assert.Equal(t, http.MethodGet, details.Method)
	assert.Contains(t, details.Route, "/admin/audit-log")
	assert.NotContains(t, details.Route, "actorId")
}

func TestInstanceAdminContext_DeniedAccessIsRecordedWithTheUserAsActor(t *testing.T) {
	userID := uuid.New()
	writer := auditlog.NewMockWriter(t)
	var recorded auditlog.Entry
	writer.EXPECT().Write(mock.Anything, mock.Anything).
		Run(func(_ context.Context, entry auditlog.Entry) { recorded = entry }).
		Return(uuid.New(), nil).Once()
	server := auditedInstanceAdminServer(t, users.DatabaseUser{ID: userID, Name: "Someone", AccountType: common.Google, InstanceRole: users.InstanceRoleUser}, nil, writer)
	router, _ := adminAreaRouter(server, &userID)

	rr := httptest.NewRecorder()
	router.ServeHTTP(rr, httptest.NewRequest(http.MethodPut, "/admin/users/"+uuid.New().String(), nil))

	require.Equal(t, http.StatusForbidden, rr.Code)
	assert.Equal(t, auditlog.ActorTypeUser, recorded.Actor.Type, "the denied caller is no admin")
}

func TestInstanceAdminContext_RepeatedDenialsAreRecordedOnce(t *testing.T) {
	userID := uuid.New()
	writer := auditlog.NewMockWriter(t)
	writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.New(), nil).Once()
	server := auditedInstanceAdminServer(t, users.DatabaseUser{ID: userID, Name: "Someone", AccountType: common.Google, InstanceRole: users.InstanceRoleUser}, nil, writer)
	router, _ := adminAreaRouter(server, &userID)

	for i := 0; i < 100; i++ {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodPut, "/admin/users/"+uuid.New().String(), nil))
		require.Equal(t, http.StatusForbidden, rr.Code)
	}
}
