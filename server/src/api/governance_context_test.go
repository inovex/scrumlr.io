package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/users"
	"uuid"
)

// runMiddleware serves a request for the given user through the middleware and reports whether the next handler ran.
func runMiddleware(t *testing.T, middleware func(http.Handler) http.Handler, userID *uuid.UUID) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if userID != nil {
		req = req.WithContext(context.WithValue(req.Context(), identifiers.UserIdentifier, *userID))
	}
	rr := httptest.NewRecorder()

	nextCalled := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextCalled = true
		w.WriteHeader(http.StatusOK)
	})

	middleware(next).ServeHTTP(rr, req)
	return rr, nextCalled
}

func decodeBody(t *testing.T, rr *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &body), "body: %s", rr.Body.String())
	return body
}

func settingsWith(change func(e *instancesettings.Effective)) *staticSettings {
	effective := instancesettings.Defaults()
	change(&effective)
	return newStaticSettings(effective)
}

func TestAnonymousLoginDisabledContext(t *testing.T) {
	tests := []struct {
		name                  string
		anonymousLoginEnabled bool
		expectedStatus        int
		expectedToCallNext    bool
	}{
		{name: "anonymous login is possible when enabled", anonymousLoginEnabled: true, expectedStatus: http.StatusOK, expectedToCallNext: true},
		{name: "anonymous login is forbidden when disabled", anonymousLoginEnabled: false, expectedStatus: http.StatusForbidden, expectedToCallNext: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := &Server{settings: settingsWith(func(e *instancesettings.Effective) { e.AnonymousLoginEnabled = tt.anonymousLoginEnabled })}

			rr, nextCalled := runMiddleware(t, server.AnonymousLoginDisabledContext, nil)

			assert.Equal(t, tt.expectedStatus, rr.Code)
			assert.Equal(t, tt.expectedToCallNext, nextCalled)
		})
	}
}

func TestAnonymousLoginDisabledContext_ReadsSettingOnEveryRequest(t *testing.T) {
	settings := newStaticSettings(instancesettings.Defaults())
	server := &Server{settings: settings}
	handler := server.AnonymousLoginDisabledContext

	rr, nextCalled := runMiddleware(t, handler, nil)
	assert.Equal(t, http.StatusOK, rr.Code)
	assert.True(t, nextCalled)

	settings.update(func(e *instancesettings.Effective) { e.AnonymousLoginEnabled = false })

	rr, nextCalled = runMiddleware(t, handler, nil)
	assert.Equal(t, http.StatusForbidden, rr.Code)
	assert.False(t, nextCalled)
}

func TestAnonymousCustomTemplateCreationContext(t *testing.T) {
	tests := []struct {
		name               string
		customTemplates    bool
		accountType        common.AccountType
		expectedStatus     int
		expectedToCallNext bool
	}{
		{name: "signed-in user passes when disabled", customTemplates: false, accountType: common.GitHub, expectedStatus: http.StatusOK, expectedToCallNext: true},
		{name: "anonymous user passes when enabled", customTemplates: true, accountType: common.Anonymous, expectedStatus: http.StatusOK, expectedToCallNext: true},
		{name: "anonymous user is forbidden when disabled", customTemplates: false, accountType: common.Anonymous, expectedStatus: http.StatusForbidden, expectedToCallNext: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.New()
			mockUsers := users.NewMockUserService(t)
			mockUsers.EXPECT().Get(mock.Anything, userID).Return(&users.User{ID: userID, AccountType: tt.accountType}, nil)
			server := &Server{
				users:    mockUsers,
				settings: settingsWith(func(e *instancesettings.Effective) { e.AnonymousCustomTemplatesEnabled = tt.customTemplates }),
			}

			rr, nextCalled := runMiddleware(t, server.AnonymousCustomTemplateCreationContext, &userID)

			assert.Equal(t, tt.expectedStatus, rr.Code)
			assert.Equal(t, tt.expectedToCallNext, nextCalled)
		})
	}
}

func TestAnonymousHistoryContext(t *testing.T) {
	tests := []struct {
		name               string
		historyEnabled     bool
		accountType        common.AccountType
		expectedStatus     int
		expectedToCallNext bool
	}{
		{name: "anonymous user is forbidden when disabled", historyEnabled: false, accountType: common.Anonymous, expectedStatus: http.StatusForbidden, expectedToCallNext: false},
		{name: "anonymous user passes when enabled", historyEnabled: true, accountType: common.Anonymous, expectedStatus: http.StatusOK, expectedToCallNext: true},
		{name: "signed-in user passes when disabled", historyEnabled: false, accountType: common.Google, expectedStatus: http.StatusOK, expectedToCallNext: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.New()
			mockUsers := users.NewMockUserService(t)
			mockUsers.EXPECT().Get(mock.Anything, userID).Return(&users.User{ID: userID, AccountType: tt.accountType}, nil).Maybe()
			server := &Server{
				users:    mockUsers,
				settings: settingsWith(func(e *instancesettings.Effective) { e.AnonymousHistoryEnabled = tt.historyEnabled }),
			}

			rr, nextCalled := runMiddleware(t, server.AnonymousHistoryContext, &userID)

			assert.Equal(t, tt.expectedStatus, rr.Code)
			assert.Equal(t, tt.expectedToCallNext, nextCalled)
			if tt.expectedStatus == http.StatusForbidden {
				assert.Equal(t, "ANONYMOUS_HISTORY_DISABLED", decodeBody(t, rr)["code"])
			}
		})
	}
}

func TestAnonymousHistoryContext_UserLookupErrorReturnsInternalServerError(t *testing.T) {
	userID := uuid.New()
	mockUsers := users.NewMockUserService(t)
	mockUsers.EXPECT().Get(mock.Anything, userID).Return(nil, errors.New("database unavailable"))
	server := &Server{users: mockUsers, settings: settingsWith(func(e *instancesettings.Effective) { e.AnonymousHistoryEnabled = false })}

	rr, nextCalled := runMiddleware(t, server.AnonymousHistoryContext, &userID)

	assert.Equal(t, http.StatusInternalServerError, rr.Code)
	assert.False(t, nextCalled)
}

func TestAnonymousHistoryContext_DoesNotLoadUserWhileHistoryIsEnabled(t *testing.T) {
	userID := uuid.New()
	// the user service mock has no expectation: a lookup would fail the test
	server := &Server{
		users:    users.NewMockUserService(t),
		settings: settingsWith(func(e *instancesettings.Effective) { e.AnonymousHistoryEnabled = true }),
	}

	rr, nextCalled := runMiddleware(t, server.AnonymousHistoryContext, &userID)

	assert.Equal(t, http.StatusOK, rr.Code)
	assert.True(t, nextCalled)
}

// instanceAdminServer uses the real user service so the admin rule of the users package is applied.
func instanceAdminServer(t *testing.T, user users.DatabaseUser, lookupErr error) *Server {
	t.Helper()
	db := users.NewMockUserDatabase(t)
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, lookupErr).Maybe()
	return &Server{users: users.NewUserService(db, nil, nil, nil), settings: newStaticSettings(instancesettings.Defaults())}
}

func TestInstanceAdminContext(t *testing.T) {
	tests := []struct {
		name               string
		accountType        common.AccountType
		role               users.InstanceRole
		expectedStatus     int
		expectedToCallNext bool
	}{
		{name: "admin passes", accountType: common.Google, role: users.InstanceRoleAdmin, expectedStatus: http.StatusOK, expectedToCallNext: true},
		{name: "user without admin role is forbidden", accountType: common.Google, role: users.InstanceRoleUser, expectedStatus: http.StatusForbidden, expectedToCallNext: false},
		{name: "anonymous user is forbidden", accountType: common.Anonymous, role: users.InstanceRoleUser, expectedStatus: http.StatusForbidden, expectedToCallNext: false},
		{name: "anonymous user with a stored admin role is forbidden", accountType: common.Anonymous, role: users.InstanceRoleAdmin, expectedStatus: http.StatusForbidden, expectedToCallNext: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			userID := uuid.New()
			server := instanceAdminServer(t, users.DatabaseUser{ID: userID, Name: "Someone", AccountType: tt.accountType, InstanceRole: tt.role}, nil)

			rr, nextCalled := runMiddleware(t, server.InstanceAdminContext, &userID)

			assert.Equal(t, tt.expectedStatus, rr.Code)
			assert.Equal(t, tt.expectedToCallNext, nextCalled)
		})
	}
}

func TestInstanceAdminContext_UserLookupErrorDoesNotGrantAccess(t *testing.T) {
	userID := uuid.New()
	server := instanceAdminServer(t, users.DatabaseUser{ID: userID}, errors.New("database unavailable"))

	rr, nextCalled := runMiddleware(t, server.InstanceAdminContext, &userID)

	assert.Equal(t, http.StatusInternalServerError, rr.Code)
	assert.False(t, nextCalled)
}

func TestInstanceAdminContext_UserNoLongerStoredIsUnauthorized(t *testing.T) {
	userID := uuid.New()
	server := instanceAdminServer(t, users.DatabaseUser{ID: userID}, sql.ErrNoRows)

	rr, nextCalled := runMiddleware(t, server.InstanceAdminContext, &userID)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
	assert.False(t, nextCalled)
}

func TestInstanceAdminContext_MissingUserIsUnauthorized(t *testing.T) {
	server := &Server{users: users.NewMockUserService(t), settings: newStaticSettings(instancesettings.Defaults())}

	rr, nextCalled := runMiddleware(t, server.InstanceAdminContext, nil)

	assert.Equal(t, http.StatusUnauthorized, rr.Code)
	assert.False(t, nextCalled)
}
