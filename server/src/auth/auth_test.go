package auth

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/go-chi/jwtauth/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"golang.org/x/crypto/ssh"
	"scrumlr.io/server/account"
	"scrumlr.io/server/auth/devkeys"
	"scrumlr.io/server/common"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/users"
)

func withMockAuthProvider(t *testing.T, provider AuthProvider, accountType account.Type) AuthOptions {
	t.Helper()
	return func(options *options) error {
		if len(options.provider) == 0 {
			options.provider = make(map[account.Type]AuthProvider)
		}

		options.provider[accountType] = provider

		return nil
	}
}

func TestAuthNewAuthService(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)
	mockAuthProvider := NewMockAuthProvider(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "", withMockAuthProvider(t, mockAuthProvider, account.OIDC))

	assert.NoError(t, err)
	assert.NotNil(t, authService)

	service := authService.(*Service)
	assert.Len(t, service.providers, 1)
}

func TestAuthNewServiceWithoutProvider(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")

	assert.NoError(t, err)
	assert.NotNil(t, authService)

	service := authService.(*Service)
	assert.Len(t, service.providers, 0)
}

func TestAuthNewServiceWithSafeAndUnsafeKey(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	unsafeKey, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	assert.NoError(t, err)
	unsafeBlock, err := ssh.MarshalPrivateKey(unsafeKey, "")
	assert.NoError(t, err)
	unsafePem := string(pem.EncodeToMemory(unsafeBlock))

	authService, err := NewAuthService(ctx, mockUserService, devkeys.PrivateKey, unsafePem)

	assert.NoError(t, err)
	assert.NotNil(t, authService)

	service := authService.(*Service)
	assert.NotNil(t, service.auth)
	assert.NotNil(t, service.unsafeAuth)
}

func TestAuthNewServiceInvalidPrivateKey(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "invalid-private-key", "")

	assert.Nil(t, authService)
	assert.Error(t, err)
	assert.ErrorContains(t, err, "unable to parse auth keys")
}

func TestAuthNewServiceNonEcdsaPrivateKeyKey(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	assert.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(edKey, "")
	assert.NoError(t, err)
	edPem := string(pem.EncodeToMemory(block))

	authService, err := NewAuthService(ctx, mockUserService, edPem, "")

	assert.Nil(t, authService)
	assert.EqualError(t, err, "the provided keys are no ecdsa keys")
}

func TestAuthNewServiceInvalidUnsafePrivateKey(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "invalid-unsafe-key")

	assert.Nil(t, authService)
	assert.Error(t, err)
	assert.ErrorContains(t, err, "unable to parse unsafe auth keys")
}

func TestAuthNewServiceNonEcdsaUnsafePrivateKeyKey(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	_, edKey, err := ed25519.GenerateKey(rand.Reader)
	assert.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(edKey, "")
	assert.NoError(t, err)
	edPem := string(pem.EncodeToMemory(block))

	authService, err := NewAuthService(ctx, mockUserService, "", edPem)

	assert.Nil(t, authService)
	assert.EqualError(t, err, "the provided unsafe keys are no ecdsa keys")
}

func TestAuthNewServiceFailedToInitializeOptions(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)
	failingOption := func(options *options) error {
		return errors.New("failed to init option")
	}

	authService, err := NewAuthService(ctx, mockUserService, "", "", failingOption)

	assert.Nil(t, authService)
	assert.EqualError(t, err, "failed to init option")
}

func TestAuthLoginAnonymous(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()
	expectedUser := &users.User{
		ID:          userId,
		Name:        "Stan",
		AccountType: account.Anonymous,
	}

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().Create(mock.Anything, "", "Stan", "", account.Anonymous).
		Return(expectedUser, nil)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	user, tokenString, err := authService.LoginAnonymous(ctx, "Stan")

	assert.NoError(t, err)
	assert.Equal(t, expectedUser, user)
	assert.NotEmpty(t, tokenString)

	token, err := authService.VerifyToken(ctx, tokenString)
	assert.NoError(t, err)

	var id string
	err = token.Get("id", &id)
	assert.NoError(t, err)
	assert.Equal(t, userId.String(), id)
}

func TestAuthLoginAnonymousFailedToCreateUser(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().Create(mock.Anything, "", "Stan", "", account.Anonymous).
		Return(nil, errors.New("failed to create user"))

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	user, tokenString, err := authService.LoginAnonymous(ctx, "Stan")

	assert.EqualError(t, err, "failed to create user")
	assert.Nil(t, user)
	assert.Empty(t, tokenString)
}

func TestAuthLoginAnonymousFailedToSignToken(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().Create(mock.Anything, "", "Stan", "", account.Anonymous).
		Return(&users.User{ID: userId, Name: "Stan", AccountType: account.Anonymous}, nil)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	authService.(*Service).auth = jwtauth.New("ES512", nil, nil)

	user, tokenString, err := authService.LoginAnonymous(ctx, "Stan")

	assert.ErrorIs(t, err, common.InternalServerError)
	assert.Nil(t, user)
	assert.Empty(t, tokenString)
}

func TestAuthLogin(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().Create(mock.Anything, "google-user-id", "Stan", "https://example.com/avatar.png", account.Google).
		Return(&users.User{ID: userId, Name: "Stan", AccountType: account.Google}, nil)

	mockAuthProvider := NewMockAuthProvider(t)
	mockAuthProvider.EXPECT().Authenticate(mock.Anything, "auth-code").
		Return(&UserInformation{
			Provider:  account.Google,
			Ident:     "google-user-id",
			Name:      "Stan",
			AvatarURL: "https://example.com/avatar.png",
		}, nil)

	authService, err := NewAuthService(ctx, mockUserService, "", "", withMockAuthProvider(t, mockAuthProvider, account.Google))
	assert.NoError(t, err)

	tokenString, err := authService.Login(ctx, "auth-code", account.Google, "")

	assert.NoError(t, err)
	assert.NotEmpty(t, tokenString)

	token, err := authService.VerifyToken(ctx, tokenString)
	assert.NoError(t, err)
	var id string
	err = token.Get("id", &id)
	assert.NoError(t, err)
	assert.Equal(t, userId.String(), id)
}

func TestAuthLoginPostForm(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()
	postUserInfo := `{"name":{"firstName":"Stan","lastName":""},"email":"stan@example.com"}`

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().Create(mock.Anything, "apple-user-id", "Stan", "", account.Apple).
		Return(&users.User{ID: userId, Name: "Stan", AccountType: account.Apple}, nil)

	mockAuthProvider := NewMockAuthProvider(t)
	mockAuthProvider.EXPECT().Authenticate(mock.Anything, "auth-code").
		Return(&UserInformation{
			Provider: account.Apple,
			Ident:    "apple-user-id",
		}, nil)

	authService, err := NewAuthService(ctx, mockUserService, "", "", withMockAuthProvider(t, mockAuthProvider, account.Apple))
	assert.NoError(t, err)

	tokenString, err := authService.Login(ctx, "auth-code", account.Apple, postUserInfo)

	assert.NoError(t, err)
	assert.NotEmpty(t, tokenString)

	token, err := authService.VerifyToken(ctx, tokenString)
	assert.NoError(t, err)

	var id string
	err = token.Get("id", &id)
	assert.NoError(t, err)
	assert.Equal(t, userId.String(), id)
}

func TestAuthLoginFailedToGetProvider(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	tokenString, err := authService.Login(ctx, "auth-code", account.Google, "")

	assert.EqualError(t, err, "provider for google not configured")
	assert.Empty(t, tokenString)
}

func TestAuthLoginFailedToAuthenticate(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	mockAuthProvider := NewMockAuthProvider(t)
	mockAuthProvider.EXPECT().Authenticate(mock.Anything, "invalid-code").
		Return(nil, errors.New("exchange failed"))

	authService, err := NewAuthService(ctx, mockUserService, "", "", withMockAuthProvider(t, mockAuthProvider, account.Google))
	assert.NoError(t, err)

	tokenString, err := authService.Login(ctx, "invalid-code", account.Google, "")

	assert.EqualError(t, err, "exchange failed")
	assert.Empty(t, tokenString)
}

func TestAuthLoginInvalidPostForm(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	mockAuthProvider := NewMockAuthProvider(t)
	mockAuthProvider.EXPECT().Authenticate(mock.Anything, "auth-code").
		Return(&UserInformation{
			Provider: account.Apple,
			Ident:    "apple-user-id",
		}, nil)

	authService, err := NewAuthService(ctx, mockUserService, "", "", withMockAuthProvider(t, mockAuthProvider, account.Apple))
	assert.NoError(t, err)

	tokenString, err := authService.Login(ctx, "auth-code", account.Apple, "{invalid")

	assert.Error(t, err)
	assert.ErrorContains(t, err, "failed to extract user")
	assert.Empty(t, tokenString)
}

func TestAuthLoginEmptyPostForm(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().Create(mock.Anything, "apple-user-id", "", "", account.Apple).
		Return(&users.User{ID: userId, Name: "", AccountType: account.Apple}, nil)

	mockAuthProvider := NewMockAuthProvider(t)
	mockAuthProvider.EXPECT().Authenticate(mock.Anything, "auth-code").
		Return(&UserInformation{
			Provider: account.Apple,
			Ident:    "apple-user-id",
			Name:     "",
		}, nil)

	authService, err := NewAuthService(ctx, mockUserService, "", "", withMockAuthProvider(t, mockAuthProvider, account.Apple))
	assert.NoError(t, err)

	tokenString, err := authService.Login(ctx, "auth-code", account.Apple, "")

	assert.NoError(t, err)
	assert.NotEmpty(t, tokenString)

	token, err := authService.VerifyToken(ctx, tokenString)
	assert.NoError(t, err)

	var id string
	err = token.Get("id", &id)
	assert.NoError(t, err)
	assert.Equal(t, userId.String(), id)
}

func TestAuthFailedToCreateUser(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().Create(mock.Anything, "google-user-id", "Stan", "https://example.com/avatar.png", account.Google).
		Return(nil, errors.New("db error"))

	mockAuthProvider := NewMockAuthProvider(t)
	mockAuthProvider.EXPECT().Authenticate(mock.Anything, "auth-code").
		Return(&UserInformation{
			Provider:  account.Google,
			Ident:     "google-user-id",
			Name:      "Stan",
			AvatarURL: "https://example.com/avatar.png",
		}, nil)

	authService, err := NewAuthService(ctx, mockUserService, "", "", withMockAuthProvider(t, mockAuthProvider, account.Google))
	assert.NoError(t, err)

	tokenString, err := authService.Login(ctx, "auth-code", account.Google, "")

	assert.EqualError(t, err, "db error")
	assert.Empty(t, tokenString)
}

func TestAuthHasUnsafeKey(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", devkeys.PrivateKey)
	assert.NoError(t, err)

	assert.True(t, authService.HasUnsafeKey())
}

func TestAuthHasNoUnsafeKey(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	assert.False(t, authService.HasUnsafeKey())
}

func TestAuthAuthenticator(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	tokenString, err := authService.(*Service).signTokenClaims(map[string]any{"id": userId})
	assert.NoError(t, err)

	verifiedToken, err := authService.VerifyToken(ctx, tokenString)
	assert.NoError(t, err)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/", nil)
	reqCtx := jwtauth.NewContext(req.Req.Context(), verifiedToken, nil)

	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	handler := authService.Authenticator()
	handler(next).ServeHTTP(rr, req.Req.WithContext(reqCtx))

	assert.Equal(t, http.StatusOK, rr.Result().StatusCode)
}

func TestAuthVerifyToken(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	tokenString, err := authService.(*Service).signTokenClaims(map[string]any{"id": userId})
	assert.NoError(t, err)

	token, err := authService.VerifyToken(ctx, tokenString)

	assert.NoError(t, err)
	assert.NotNil(t, token)

	var id string
	err = token.Get("id", &id)
	assert.NoError(t, err)
	assert.Equal(t, userId.String(), id)
}

func TestAuthFailedToVerifyToken(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	token, err := authService.VerifyToken(ctx, "invalid.jwt.token")

	assert.Error(t, err)
	assert.Nil(t, token)
}

func TestAuthFailToVerifyUnsafeToken(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)

	unsafeKey, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	assert.NoError(t, err)
	unsafeBlock, err := ssh.MarshalPrivateKey(unsafeKey, "")
	assert.NoError(t, err)
	unsafePem := string(pem.EncodeToMemory(unsafeBlock))

	authService, err := NewAuthService(ctx, mockUserService, devkeys.PrivateKey, unsafePem)
	assert.NoError(t, err)

	_, unsafeTokenString, err := authService.(*Service).unsafeAuth.Encode(map[string]any{"id": userId})
	assert.NoError(t, err)

	token, err := authService.VerifyToken(ctx, unsafeTokenString)

	assert.Error(t, err)
	assert.Nil(t, token)
}

func TestAuthMigrateUnsafeKey(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().IsUserAvailableForKeyMigration(mock.Anything, userId).
		Return(true, nil)
	mockUserService.EXPECT().SetKeyMigration(mock.Anything, userId).
		Return(&users.User{ID: userId}, nil)

	unsafeKey, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	assert.NoError(t, err)
	unsafeBlock, err := ssh.MarshalPrivateKey(unsafeKey, "")
	assert.NoError(t, err)
	unsafePem := string(pem.EncodeToMemory(unsafeBlock))

	authService, err := NewAuthService(ctx, mockUserService, devkeys.PrivateKey, unsafePem)
	assert.NoError(t, err)

	_, unsafeTokenString, err := authService.(*Service).unsafeAuth.Encode(map[string]any{"id": userId})
	assert.NoError(t, err)

	token, newTokenString, err := authService.MigrateUnsafeKey(ctx, unsafeTokenString)

	assert.NoError(t, err)
	assert.NotNil(t, token)
	assert.NotEmpty(t, newTokenString)

	verifiedToken, err := authService.VerifyToken(ctx, newTokenString)
	assert.NoError(t, err)

	var id string
	err = verifiedToken.Get("id", &id)
	assert.NoError(t, err)
	assert.Equal(t, userId.String(), id)
}

func TestAuthMigrateUnsafeKeyNoUnsafeKeyConfigured(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	token, newTokenString, err := authService.MigrateUnsafeKey(ctx, "token")

	assert.EqualError(t, err, "unsafe key not configured")
	assert.Nil(t, token)
	assert.Empty(t, newTokenString)
}

func TestAuthMigrateUnsafeKeyFailedToCheckAvailableForKeyMigration(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().IsUserAvailableForKeyMigration(mock.Anything, userId).
		Return(false, errors.New("db error"))

	unsafeKey, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	assert.NoError(t, err)
	unsafeBlock, err := ssh.MarshalPrivateKey(unsafeKey, "")
	assert.NoError(t, err)
	unsafePem := string(pem.EncodeToMemory(unsafeBlock))

	authService, err := NewAuthService(ctx, mockUserService, devkeys.PrivateKey, unsafePem)
	assert.NoError(t, err)

	_, unsafeTokenString, err := authService.(*Service).unsafeAuth.Encode(map[string]any{"id": userId})
	assert.NoError(t, err)

	token, newTokenString, err := authService.MigrateUnsafeKey(ctx, unsafeTokenString)

	assert.EqualError(t, err, "db error")
	assert.Nil(t, token)
	assert.Empty(t, newTokenString)
}

func TestAuthMigrateUnsafeKeyCannotMigrateKey(t *testing.T) {
	ctx := t.Context()
	userId := uuid.New()

	mockUserService := users.NewMockUserService(t)
	mockUserService.EXPECT().IsUserAvailableForKeyMigration(mock.Anything, userId).
		Return(false, nil)

	unsafeKey, err := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	assert.NoError(t, err)
	unsafeBlock, err := ssh.MarshalPrivateKey(unsafeKey, "")
	assert.NoError(t, err)
	unsafePem := string(pem.EncodeToMemory(unsafeBlock))

	authService, err := NewAuthService(ctx, mockUserService, devkeys.PrivateKey, unsafePem)
	assert.NoError(t, err)

	_, unsafeTokenString, err := authService.(*Service).unsafeAuth.Encode(map[string]any{"id": userId})
	assert.NoError(t, err)

	token, newTokenString, err := authService.MigrateUnsafeKey(ctx, unsafeTokenString)

	assert.EqualError(t, err, "not permitted to access key rotation")
	assert.Nil(t, token)
	assert.Empty(t, newTokenString)
}

func TestAuthConfiguredProvider(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(
		ctx,
		mockUserService,
		"",
		"",
		withMockAuthProvider(t, NewMockAuthProvider(t), account.Apple),
		withMockAuthProvider(t, NewMockAuthProvider(t), account.AzureAd),
		withMockAuthProvider(t, NewMockAuthProvider(t), account.GitHub),
		withMockAuthProvider(t, NewMockAuthProvider(t), account.Google),
		withMockAuthProvider(t, NewMockAuthProvider(t), account.Microsoft),
		withMockAuthProvider(t, NewMockAuthProvider(t), account.OIDC),
	)
	assert.NoError(t, err)

	providers := authService.ConfiguredProvider()
	assert.Len(t, providers, 6)
}

func TestAuthConfiguredProviderNoProvider(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	providers := authService.ConfiguredProvider()
	assert.Len(t, providers, 0)
}

func TestAuthGetProvider(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "", withMockAuthProvider(t, NewMockAuthProvider(t), account.Google))
	assert.NoError(t, err)

	provider, err := authService.GetProvider(account.Google)

	assert.NoError(t, err)
	assert.NotNil(t, provider)
}

func TestAuthGetProviderNoConfigured(t *testing.T) {
	ctx := t.Context()

	mockUserService := users.NewMockUserService(t)

	authService, err := NewAuthService(ctx, mockUserService, "", "")
	assert.NoError(t, err)

	provider, err := authService.GetProvider(account.Google)

	assert.Nil(t, provider)
	assert.Error(t, err)
	assert.ErrorContains(t, err, fmt.Sprintf("provider for %s not configured", strings.ToLower(string(account.Google))))
}
