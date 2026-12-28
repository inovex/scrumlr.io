package auth

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/go-chi/jwtauth/v5"
	"github.com/lestrrat-go/jwx/v3/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/timeprovider"
)

func TestAuthMiddleware(t *testing.T) {
	userId := uuid.New()
	tokenAuth := jwtauth.New("HS256", []byte("SuperSecret"), nil)
	_, token, err := tokenAuth.Encode(map[string]any{"id": userId.String()})
	assert.NoError(t, err)

	verifiedToken, err := jwtauth.VerifyToken(tokenAuth, token)
	assert.NoError(t, err)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)
	ctx := jwtauth.NewContext(req.Req.Context(), verifiedToken, nil)
	req.Req = req.Req.WithContext(ctx)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id := ctx.Value(identifiers.UserIdentifier).(uuid.UUID)

		assert.Equal(t, userId, id)
		w.WriteHeader(http.StatusOK)
	})

	handler := AuthMiddleware(next)
	handler.ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode)
}

func TestAuthMiddlewareIdNotFound(t *testing.T) {
	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := AuthMiddleware(next)
	handler.ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusUnauthorized, rr.Result().StatusCode)
	body, err := io.ReadAll(rr.Result().Body)
	assert.NoError(t, err)
	assert.Equal(t, "failed to get user id", strings.Trim(string(body), "\n"))
}

func TestAuthMiddlewareInvalidUserId(t *testing.T) {
	tokenAuth := jwtauth.New("HS256", []byte("SuperSecret"), nil)
	_, token, err := tokenAuth.Encode(map[string]any{"id": "ThisIsMyKey"})
	assert.NoError(t, err)

	verifiedToken, err := jwtauth.VerifyToken(tokenAuth, token)
	assert.NoError(t, err)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)
	ctx := jwtauth.NewContext(req.Req.Context(), verifiedToken, nil)
	req.Req = req.Req.WithContext(ctx)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := AuthMiddleware(next)
	handler.ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusUnauthorized, rr.Result().StatusCode)
	body, err := io.ReadAll(rr.Result().Body)
	assert.NoError(t, err)
	assert.Equal(t, "invalid user id", strings.Trim(string(body), "\n"))
}

func TestAuthMiddlewareAnonymousLoginDisabled(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)

	authApi := NewAuthApi(mockAuthService, mockClock, "", true)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := authApi.AnonymousLoginDisabledContext(next)
	handler.ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusForbidden, rr.Result().StatusCode)
}

func TestAuthMiddlewareAnonymousLoginEnabled(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := authApi.AnonymousLoginDisabledContext(next)
	handler.ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode)
}

func TestAuthMiddlewareAuthenticator(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)

	tokenAuth := jwtauth.New("HS256", []byte("SuperSecret"), nil)
	mockAuthService.EXPECT().Authenticator().
		Return(jwtauth.Authenticator(tokenAuth))

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	userId := uuid.New()
	_, token, err := tokenAuth.Encode(map[string]any{"id": userId.String()})
	assert.NoError(t, err)

	verifiedToken, err := jwtauth.VerifyToken(tokenAuth, token)
	assert.NoError(t, err)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)
	ctx := jwtauth.NewContext(req.Req.Context(), verifiedToken, nil)
	req.Req = req.Req.WithContext(ctx)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := authApi.Authenticator()
	handler(next).ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode)
}

func TestAuthMiddlewareVerifier(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().HasUnsafeKey().
		Return(false)

	userId := uuid.New()
	token := jwt.New()
	err := token.Set("id", userId.String())
	assert.NoError(t, err)

	mockAuthService.EXPECT().VerifyToken(mock.Anything, "test-token").
		Return(token, nil)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)
	req.Req.AddCookie(&http.Cookie{Name: "jwt", Value: "test-token"})

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, claims, err := jwtauth.FromContext(r.Context())

		assert.NoError(t, err)
		assert.NotNil(t, token)
		assert.NotNil(t, claims)
		assert.Len(t, claims, 1)

		tokenIdString, ok := claims["id"].(string)
		assert.True(t, ok)
		tokenId, err := uuid.Parse(tokenIdString)
		assert.NoError(t, err)

		assert.Equal(t, userId, tokenId)

		w.WriteHeader(http.StatusOK)
	})

	handler := authApi.Verifier()
	handler(next).ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode)
}

func TestAuthMiddlewareVerifierHasUsafeTokenTokenVerified(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().HasUnsafeKey().
		Return(true)

	userId := uuid.New()
	token := jwt.New()
	err := token.Set("id", userId.String())
	assert.NoError(t, err)

	mockAuthService.EXPECT().VerifyToken(mock.Anything, "test-token").
		Return(token, nil)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)
	req.Req.AddCookie(&http.Cookie{Name: "jwt", Value: "test-token"})

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, claims, err := jwtauth.FromContext(r.Context())

		assert.NoError(t, err)
		assert.NotNil(t, token)
		assert.NotNil(t, claims)
		assert.Len(t, claims, 1)

		tokenIdString, ok := claims["id"].(string)
		assert.True(t, ok)
		tokenId, err := uuid.Parse(tokenIdString)
		assert.NoError(t, err)

		assert.Equal(t, userId, tokenId)

		w.WriteHeader(http.StatusOK)
	})

	handler := authApi.Verifier()
	handler(next).ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode)
	assert.Empty(t, rr.Result().Cookies())
}

func TestAuthMiddlewareVerifierHasUnsafeTokenMigrateUnsafeKey(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().HasUnsafeKey().
		Return(true)

	userId := uuid.New()
	token := jwt.New()
	err := token.Set("id", userId.String())
	assert.NoError(t, err)

	mockAuthService.EXPECT().VerifyToken(mock.Anything, "unsafe-token").
		Return(nil, jwtauth.ErrUnauthorized)
	mockAuthService.EXPECT().MigrateUnsafeKey(mock.Anything, "unsafe-token").
		Return(token, "new-token", nil)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)
	req.Req.AddCookie(&http.Cookie{Name: "jwt", Value: "unsafe-token"})

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, claims, err := jwtauth.FromContext(r.Context())

		assert.NoError(t, err)
		assert.NotNil(t, token)
		assert.NotNil(t, claims)
		assert.Len(t, claims, 1)

		tokenIdString, ok := claims["id"].(string)
		assert.True(t, ok)
		tokenId, err := uuid.Parse(tokenIdString)
		assert.NoError(t, err)

		assert.Equal(t, userId, tokenId)

		w.WriteHeader(http.StatusOK)
	})

	handler := authApi.Verifier()
	handler(next).ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode)

	cookies := rr.Result().Cookies()
	assert.Len(t, cookies, 1)
	assert.Equal(t, "jwt", cookies[0].Name)
	assert.Equal(t, "new-token", cookies[0].Value)
	assert.Equal(t, "/", cookies[0].Path)
	assert.True(t, cookies[0].HttpOnly)
	assert.False(t, cookies[0].Secure)
}

func TestAuthMiddlewareVerifierHasUnsafeTokenTokenNotFound(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().HasUnsafeKey().
		Return(true)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, claims, err := jwtauth.FromContext(r.Context())

		assert.Error(t, err)
		assert.Nil(t, token)
		assert.NotNil(t, claims)
		assert.Len(t, claims, 0)

		w.WriteHeader(http.StatusOK)
	})

	handler := authApi.Verifier()
	handler(next).ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode) // TODO check if we could return an early unauthorized error istead heading to the next handler
}

func TestAuthMiddlewareVerifierNoToken(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().HasUnsafeKey().
		Return(false)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, claims, err := jwtauth.FromContext(r.Context())

		assert.Error(t, err)
		assert.Nil(t, token)
		assert.NotNil(t, claims)
		assert.Len(t, claims, 0)

		w.WriteHeader(http.StatusBadRequest)
	})

	handler := authApi.Verifier()
	handler(next).ServeHTTP(rr, req.Req)

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}
