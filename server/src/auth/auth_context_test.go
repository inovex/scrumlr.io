package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"uuid"

	"github.com/go-chi/jwtauth/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/identifiers"
)

// authContextRequest returns a request whose verified token carries the given user id claim.
func authContextRequest(t *testing.T, host, userID string) *http.Request {
	t.Helper()
	token, _, err := jwtauth.New("HS256", []byte("auth-context-test-secret"), nil).Encode(map[string]any{"id": userID})
	require.NoError(t, err)

	request := httptest.NewRequest(http.MethodGet, "http://"+host+"/boards", nil)
	return request.WithContext(jwtauth.NewContext(request.Context(), token, nil))
}

// serveAuthContext runs the middleware and reports whether the next handler was reached and with which user.
func serveAuthContext(checker UserExistenceChecker, request *http.Request) (*httptest.ResponseRecorder, *uuid.UUID) {
	var passedUser *uuid.UUID
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userID, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID); ok {
			passedUser = &userID
		}
		w.WriteHeader(http.StatusOK)
	})

	recorder := httptest.NewRecorder()
	NewAuthContext(checker)(next).ServeHTTP(recorder, request)
	return recorder, passedUser
}

func jwtCookies(recorder *httptest.ResponseRecorder) []*http.Cookie {
	var cookies []*http.Cookie
	for _, cookie := range recorder.Result().Cookies() {
		if cookie.Name == "jwt" {
			cookies = append(cookies, cookie)
		}
	}
	return cookies
}

func TestAuthContext_ExistingUserPassesWithTheUserInTheContext(t *testing.T) {
	userID := uuid.New()
	checker := NewMockUserExistenceChecker(t)
	checker.EXPECT().UserExists(mock.Anything, userID).Return(true, nil).Once()

	recorder, passedUser := serveAuthContext(checker, authContextRequest(t, "scrumlr.io", userID.String()))

	assert.Equal(t, http.StatusOK, recorder.Code)
	require.NotNil(t, passedUser)
	assert.Equal(t, userID, *passedUser)
	assert.Empty(t, jwtCookies(recorder), "the cookie of an existing user must be kept")
}

func TestAuthContext_InvalidUserIDIsABadRequest(t *testing.T) {
	checker := NewMockUserExistenceChecker(t) // must not be asked

	recorder, passedUser := serveAuthContext(checker, authContextRequest(t, "scrumlr.io", "not-a-uuid"))

	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	assert.Nil(t, passedUser)
}

func TestAuthContext_DeletedUserIsUnauthorizedWithCodeUserDeleted(t *testing.T) {
	userID := uuid.New()
	checker := NewMockUserExistenceChecker(t)
	checker.EXPECT().UserExists(mock.Anything, userID).Return(false, nil).Once()

	recorder, passedUser := serveAuthContext(checker, authContextRequest(t, "scrumlr.io", userID.String()))

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	assert.JSONEq(t, `{"status":"Unauthorized.","error":"user does not exist","code":"USER_DELETED"}`, recorder.Body.String())
	assert.Nil(t, passedUser, "a deleted user must not reach the handler")
}

func TestAuthContext_DeletedUserLosesTheJWTCookie(t *testing.T) {
	userID := uuid.New()
	checker := NewMockUserExistenceChecker(t)
	checker.EXPECT().UserExists(mock.Anything, userID).Return(false, nil).Once()

	recorder, _ := serveAuthContext(checker, authContextRequest(t, "scrumlr.io", userID.String()))

	cookies := jwtCookies(recorder)
	require.Len(t, cookies, 1)
	assert.Equal(t, "deleted", cookies[0].Value)
	assert.Equal(t, "/", cookies[0].Path)
	assert.Equal(t, "scrumlr.io", cookies[0].Domain)
	assert.True(t, cookies[0].HttpOnly)
	assert.Equal(t, -1, cookies[0].MaxAge, "the cookie must be expired like on logout")
}

func TestAuthContext_DeletedUserLosesTheJWTCookieOfTheSubdomain(t *testing.T) {
	userID := uuid.New()
	checker := NewMockUserExistenceChecker(t)
	checker.EXPECT().UserExists(mock.Anything, userID).Return(false, nil).Once()

	recorder, _ := serveAuthContext(checker, authContextRequest(t, "retro.scrumlr.io:8080", userID.String()))

	var domains []string
	for _, cookie := range jwtCookies(recorder) {
		assert.Equal(t, "deleted", cookie.Value)
		assert.Equal(t, -1, cookie.MaxAge)
		domains = append(domains, cookie.Domain)
	}
	assert.ElementsMatch(t, []string{"scrumlr.io", "retro.scrumlr.io"}, domains,
		"like logout, the cookie of the top level domain and of the subdomain must be deleted")
}

func TestAuthContext_FailedExistenceCheckIsAnInternalServerError(t *testing.T) {
	userID := uuid.New()
	checker := NewMockUserExistenceChecker(t)
	checker.EXPECT().UserExists(mock.Anything, userID).Return(false, errors.New("database unavailable")).Once()

	recorder, passedUser := serveAuthContext(checker, authContextRequest(t, "scrumlr.io", userID.String()))

	assert.Equal(t, http.StatusInternalServerError, recorder.Code, "a failed lookup must not sign the user out")
	assert.Nil(t, passedUser)
	assert.Empty(t, jwtCookies(recorder), "the cookie must be kept when the existence is unknown")
}

func TestAuthContext_WebsocketUpgradeOfADeletedUserIsRejectedBeforeTheUpgrade(t *testing.T) {
	userID := uuid.New()
	checker := NewMockUserExistenceChecker(t)
	checker.EXPECT().UserExists(mock.Anything, userID).Return(false, nil).Once()

	request := authContextRequest(t, "scrumlr.io", userID.String())
	request.Header.Set("Connection", "Upgrade")
	request.Header.Set("Upgrade", "websocket")
	request.Header.Set("Sec-WebSocket-Version", "13")
	request.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")

	recorder, passedUser := serveAuthContext(checker, request)

	assert.Equal(t, http.StatusUnauthorized, recorder.Code)
	assert.Nil(t, passedUser, "the websocket handler must not be reached")
}
