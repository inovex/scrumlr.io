package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/account"
	"scrumlr.io/server/common"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/users"
)

func TestAuthApiLoginAnonymous(t *testing.T) {
	userId := uuid.New()
	expectedUser := &users.User{
		ID:          userId,
		Name:        "Stan",
		AccountType: account.Anonymous,
	}

	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().LoginAnonymous(mock.Anything, "Stan").
		Return(expectedUser, "test-jwt-token", nil)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	body, err := json.Marshal(AnonymousSignUpRequest{Name: "Stan"})
	assert.NoError(t, err)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/anonymous", bytes.NewReader(body))

	authApi.LoginAnonymous(rr, req.Request())

	assert.Equal(t, http.StatusCreated, rr.Result().StatusCode)

	var response users.User
	err = json.Unmarshal(rr.Body.Bytes(), &response)
	assert.NoError(t, err)
	assert.Equal(t, *expectedUser, response)

	cookies := rr.Result().Cookies()
	assert.Len(t, cookies, 1)
	assert.Equal(t, "jwt", cookies[0].Name)
	assert.Equal(t, "test-jwt-token", cookies[0].Value)
	assert.Equal(t, "/", cookies[0].Path)
	assert.True(t, cookies[0].HttpOnly)
	assert.False(t, cookies[0].Secure)
}

func TestAuthApiLoginAnonymousFailedToDecode(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/anonymous", strings.NewReader("{invalid"))

	authApi.LoginAnonymous(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
	assert.Len(t, rr.Result().Cookies(), 0)
}

func TestAuthApiLoginAnonymousFailedToLogin(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().LoginAnonymous(mock.Anything, "Stan").
		Return(nil, "", common.InternalServerError)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	body, err := json.Marshal(AnonymousSignUpRequest{Name: "Stan"})
	assert.NoError(t, err)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/anonymous", bytes.NewReader(body))

	authApi.LoginAnonymous(rr, req.Request())

	assert.Equal(t, http.StatusInternalServerError, rr.Result().StatusCode)
	assert.Len(t, rr.Result().Cookies(), 0)
}

func TestAuthApiLogout(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodDelete, "/login", nil)

	authApi.Logout(rr, req.Request())

	assert.Equal(t, http.StatusNoContent, rr.Result().StatusCode)

	cookies := rr.Result().Cookies()
	assert.Len(t, cookies, 1)
	assert.Equal(t, "jwt", cookies[0].Name)
	assert.Equal(t, "deleted", cookies[0].Value)
	assert.Equal(t, "/", cookies[0].Path)
	assert.Equal(t, -1, cookies[0].MaxAge)
}

func TestAuthApiBeginProviderVerification(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthProvider := NewMockAuthProvider(t)

	mockAuthService.EXPECT().GetProvider(account.Google).
		Return(mockAuthProvider, nil)
	mockAuthProvider.EXPECT().AuthUrl(mock.Anything).
		RunAndReturn(func(state string) string {
			return "https://accounts.google.com/o/oauth2/auth?state=" + state
		})

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.BeginAuthProviderVerification(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)

	cookies := rr.Result().Cookies()
	assert.Len(t, cookies, 1)
	assert.Equal(t, "auth_state", cookies[0].Name)
	assert.True(t, strings.HasPrefix(cookies[0].Value, "google__"))
	assert.Equal(t, "/", cookies[0].Path)
	assert.True(t, cookies[0].HttpOnly)
	assert.False(t, cookies[0].Secure)
	assert.Equal(t, "https://accounts.google.com/o/oauth2/auth?state="+cookies[0].Value, rr.Result().Header.Get("Location"))
}

func TestAuthApiBeginProviderVerificationUnsupportedProvider(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/unknown", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "unknown")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.BeginAuthProviderVerification(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiBeginProviderVerificationFailedToGetProvider(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().GetProvider(account.Google).
		Return(nil, errors.New("provider not configured"))

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.BeginAuthProviderVerification(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiBeginProviderVerificationSafeRelativeUrl(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthProvider := NewMockAuthProvider(t)

	mockAuthService.EXPECT().GetProvider(account.Google).
		Return(mockAuthProvider, nil)
	mockAuthProvider.EXPECT().AuthUrl(mock.Anything).
		RunAndReturn(func(state string) string {
			return "https://accounts.google.com/o/oauth2/auth?state=" + state
		})

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	stateUrl := fmt.Sprintf("/boards/%s", uuid.New())
	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, fmt.Sprintf("/login/google?state=%s", stateUrl), nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.BeginAuthProviderVerification(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)

	cookies := rr.Result().Cookies()
	assert.Len(t, cookies, 1)
	assert.Equal(t, "auth_state", cookies[0].Name)
	assert.True(t, strings.HasPrefix(cookies[0].Value, "google__"))
	assert.True(t, strings.HasSuffix(cookies[0].Value, fmt.Sprintf("__%s", stateUrl)))
}

func TestAuthApiBeginProviderVerificationUnsafeRelativeUrl(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthProvider := NewMockAuthProvider(t)

	mockAuthService.EXPECT().GetProvider(account.Google).
		Return(mockAuthProvider, nil)
	mockAuthProvider.EXPECT().AuthUrl(mock.Anything).
		RunAndReturn(func(state string) string {
			return "https://accounts.google.com/o/oauth2/auth?state=" + state
		})

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google?state=https://evil.com", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.BeginAuthProviderVerification(rr, req.Request())

	assert.Equal(t, http.StatusTemporaryRedirect, rr.Result().StatusCode)

	cookies := rr.Result().Cookies()
	assert.Len(t, cookies, 1)
	assert.Equal(t, "auth_state", cookies[0].Name)
	assert.True(t, strings.HasPrefix(cookies[0].Value, "google__"))
	assert.NotContains(t, cookies[0].Value, "evil.com")
}

func TestAuthApiVerifyQueryCallback(t *testing.T) {
	currentTime := time.Now()
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockClock.EXPECT().Now().Return(currentTime)

	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().Login(mock.Anything, "auth-code", account.Google, "").
		Return("test-jwt-token", nil)

	authApi := NewAuthApi(mockAuthService, mockClock, "http://localhost:5173", false)

	stateUrl := fmt.Sprintf("/boards/%s", uuid.New())
	stateValue := fmt.Sprintf("google__test-nonce__%s", stateUrl)
	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google/callback?code=auth-code&state="+url.QueryEscape(stateValue), nil)
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyQueryAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
	assert.Equal(t, fmt.Sprintf("http://localhost:5173%s", stateUrl), rr.Result().Header.Get("Location"))

	cookies := rr.Result().Cookies()
	assert.Len(t, cookies, 2)
	assert.Equal(t, "auth_state", cookies[0].Name)
	assert.Equal(t, "", cookies[0].Value)
	assert.Equal(t, -1, cookies[0].MaxAge)

	assert.Equal(t, "jwt", cookies[1].Name)
	assert.Equal(t, "test-jwt-token", cookies[1].Value)
	assert.Equal(t, "/", cookies[1].Path)
	assert.False(t, cookies[1].Secure)
}

func TestAuthApiVerifyQueryCallbackFailedToGetCookie(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google/callback?code=auth-code&state=google__nonce", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyQueryAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiVerifyQueryCallbackFailedToGetQueryState(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google/callback?code=auth-code", nil)
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: "google__nonce"})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyQueryAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiVerifyQueryCallbackUnsupportedProvider(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	stateValue := "unknown__nonce"
	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/unknown/callback?code=auth-code&state="+stateValue, nil)
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "unknown")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyQueryAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiVerifyQueryCallbackProviderError(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	stateValue := "google__nonce"
	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google/callback?state="+stateValue+"&error=access_denied&error_description=denied", nil)
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyQueryAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiVerifyQueryCallbackProviderStateDoesNotMatch(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	stateValue := "github__nonce"
	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google/callback?code=auth-code&state="+stateValue, nil)
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyQueryAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)

	body, err := io.ReadAll(rr.Result().Body)
	assert.NoError(t, err)
	assert.Equal(t, "provider of state does not match", strings.TrimSpace(string(body)))
}

func TestAuthApiVerifyQueryCallbackFailedToLogin(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().Login(mock.Anything, "auth-code", account.Google, "").
		Return("", common.InternalServerError)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	stateValue := "google__nonce"
	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodGet, "/login/google/callback?code=auth-code&state="+stateValue, nil)
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "google")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyQueryAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusInternalServerError, rr.Result().StatusCode)
}

func TestAuthApiVerifyPostCallback(t *testing.T) {
	userPayload := `{"name":{"firstName":"Stan","lastName":"Marsh"}}`
	stateUrl := fmt.Sprintf("/boards/%s", uuid.New())
	stateValue := fmt.Sprintf("apple__test-nonce__%s", stateUrl)

	currentTime := time.Now()
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockClock.EXPECT().Now().Return(currentTime)

	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().Login(mock.Anything, "auth-code", account.Apple, userPayload).
		Return("test-jwt-token", nil)

	authApi := NewAuthApi(mockAuthService, mockClock, "http://localhost:5173", false)

	form := url.Values{}
	form.Set("state", stateValue)
	form.Set("code", "auth-code")
	form.Set("user", userPayload)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/apple/callback", strings.NewReader(form.Encode()))
	req.Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "apple")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyPostAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusSeeOther, rr.Result().StatusCode)
	assert.Equal(t, fmt.Sprintf("http://localhost:5173%s", stateUrl), rr.Result().Header.Get("Location"))

	cookies := rr.Result().Cookies()
	assert.Len(t, cookies, 2)
	assert.Equal(t, "auth_state", cookies[0].Name)
	assert.Equal(t, "", cookies[0].Value)
	assert.Equal(t, -1, cookies[0].MaxAge)
	assert.Equal(t, "jwt", cookies[1].Name)
	assert.Equal(t, "test-jwt-token", cookies[1].Value)
	assert.Equal(t, "/", cookies[1].Path)
	assert.False(t, cookies[1].Secure)
}

func TestAuthApiVerifyQueryCallbackFailedToParseForm(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/apple/callback", strings.NewReader("state=%zz"))
	req.Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "apple")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyPostAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiVerifyPostCallbackProviderError(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	form := url.Values{}
	form.Set("error", "access_denied")
	form.Set("error_description", "denied")

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/apple/callback", strings.NewReader(form.Encode()))
	req.Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "apple")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyPostAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiVerifyPostCallbackFailedToGetCookie(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	form := url.Values{}
	form.Set("state", "apple__nonce")
	form.Set("code", "auth-code")

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/apple/callback", strings.NewReader(form.Encode()))
	req.Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "apple")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyPostAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiVerifyPostCallbackProviderStateDoesNotMatch(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	stateValue := "google__nonce"
	form := url.Values{}
	form.Set("state", stateValue)
	form.Set("code", "auth-code")

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/apple/callback", strings.NewReader(form.Encode()))
	req.Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "apple")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyPostAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)

	body, err := io.ReadAll(rr.Result().Body)
	assert.NoError(t, err)
	assert.Equal(t, "provider of state does not match", strings.TrimSpace(string(body)))
}

func TestAuthApiVerifyPostCallbackUnsupportedProvider(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	stateValue := "unknown__nonce"
	form := url.Values{}
	form.Set("state", stateValue)
	form.Set("code", "auth-code")

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/unknown/callback", strings.NewReader(form.Encode()))
	req.Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "unknown")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyPostAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusBadRequest, rr.Result().StatusCode)
}

func TestAuthApiVerifyPostCallbackFailedToLogin(t *testing.T) {
	mockClock := timeprovider.NewMockTimeProvider(t)
	mockAuthService := NewMockAuthService(t)
	mockAuthService.EXPECT().Login(mock.Anything, "auth-code", account.Apple, "").
		Return("", common.InternalServerError)

	authApi := NewAuthApi(mockAuthService, mockClock, "", false)

	stateValue := "apple__nonce"
	form := url.Values{}
	form.Set("state", stateValue)
	form.Set("code", "auth-code")

	rr := httptest.NewRecorder()
	req := technical_helper.NewTestRequestBuilder(http.MethodPost, "/login/apple/callback", strings.NewReader(form.Encode()))
	req.Req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Req.AddCookie(&http.Cookie{Name: "auth_state", Value: stateValue})
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("provider", "apple")
	req.AddToContext(chi.RouteCtxKey, rctx)

	authApi.VerifyPostAuthProviderCallback(rr, req.Request())

	assert.Equal(t, http.StatusInternalServerError, rr.Result().StatusCode)
}

func TestBuildRedirectUrl(t *testing.T) {
	api := API{frontendUrl: ""}

	redirectUrl := api.buildRedirectUrl("/boards")

	assert.Equal(t, "/boards", redirectUrl)
}

func TestBuildRedirectUrlIsNotSafePath(t *testing.T) {
	api := API{frontendUrl: ""}

	redirectUrl := api.buildRedirectUrl("//file:")

	assert.Equal(t, "/", redirectUrl)
}

func TestBuildRedirectUrlWithFrontendUrl(t *testing.T) {
	api := API{frontendUrl: "http://localhost:5173"}

	redirectUrl := api.buildRedirectUrl("/boards")

	assert.Equal(t, "http://localhost:5173/boards", redirectUrl)
}

func TestGenerateNonce(t *testing.T) {
	nonce, err := generateNonce(32)

	assert.NoError(t, err)
	// test greater or equal because the string is url encoded
	assert.GreaterOrEqual(t, len(nonce), 32)
}

func TestSplitState(t *testing.T) {
	provider := string(account.GitHub)
	nonce, err := generateNonce(32)
	redirectPath := fmt.Sprintf("/boards/%s", uuid.New())

	assert.NoError(t, err)

	state := fmt.Sprintf("%s__%s__%s", provider, nonce, redirectPath)

	stateProvider, stateNonce, stateRedirectPath := splitState(state)

	assert.Equal(t, provider, stateProvider)
	assert.Equal(t, nonce, stateNonce)
	assert.Equal(t, redirectPath, stateRedirectPath)
}

func TestIsSafeRedirectUrl(t *testing.T) {
	testCases := []struct {
		Name   string
		Url    string
		IsSafe bool
	}{
		{"Relative url", fmt.Sprintf("/boards/%s", uuid.New()), true},
		{"Relative url with params", fmt.Sprintf("/boards/%s?param=hallo", uuid.New()), true},
		{"Url", fmt.Sprintf("https://scrumlr.io/boards/%s", uuid.New()), false},
		{"File", "file://scrumlr.png", false},
		{"Protocol redirect", "//evil.com", false},
		{"Escaped redirect", "/\\evil.com", false},
	}

	for _, test := range testCases {
		t.Run(test.Name, func(t *testing.T) {
			t.Parallel()

			isSafe := isSafeRelativeUrl(test.Url)

			assert.Equal(t, test.IsSafe, isSafe)
		})
	}
}

func TestGetTopLevelHostname(t *testing.T) {
	testCases := []struct {
		Name     string
		Host     string
		Expected string
	}{
		{"With subdomain", "beta.scrumlr.io", "scrumlr.io"},
		{"Without subdomain", "scrumlr.io", "scrumlr.io"},
		{"With subdomain and port", "beta.scrumlr.io:3000", "scrumlr.io"},
		{"With public suffix", "example.stackit.rocks", "example.stackit.rocks"},
		{"With public suffic without subdomain", "stackit.rocks", ""},
		{"With localhost", "localhost", ""},
		{"With IPv4 address", "127.0.0.1", ""},
		{"With IPv6 address", "[::1]", ""},
	}
	for _, test := range testCases {
		t.Run(test.Name, func(t *testing.T) {
			t.Parallel()

			req := http.Request{Host: test.Host}
			host := getTopLevelHost(&req)

			assert.Equal(t, test.Expected, host)
		})
	}

}
