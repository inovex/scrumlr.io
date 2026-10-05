package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/lestrrat-go/jwx/v3/jwt"
	"github.com/weppos/publicsuffix-go/publicsuffix"
	"scrumlr.io/server/account"
	"scrumlr.io/server/common"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/users"
)

type AuthService interface {
	LoginAnonymous(ctx context.Context, userName string) (*users.User, string, error)
	Login(ctx context.Context, code string, accountType account.Type, postUserInfo string) (string, error)

	HasUnsafeKey() bool
	VerifyToken(ctx context.Context, token string) (jwt.Token, error)
	MigrateUnsafeKey(ctx context.Context, tokenString string) (jwt.Token, string, error)
	Authenticator() func(http.Handler) http.Handler

	ConfiguredProvider() []account.Type
	GetProvider(accountType account.Type) (AuthProvider, error)
}

type API struct {
	service AuthService
	clock   timeprovider.TimeProvider

	frontendUrl            string
	anonymousLoginDisabled bool
}

func NewAuthApi(service AuthService, clock timeprovider.TimeProvider, frontendUrl string, anonymousLoginDisabled bool) AuthApi {
	api := new(API)
	api.service = service
	api.clock = clock

	api.frontendUrl = frontendUrl
	api.anonymousLoginDisabled = anonymousLoginDisabled

	return api
}

// Create a new anonymous user
//
//	@Summary		Create a new anonymous user
//	@Description	Create a new anonymous user
//	@Tags			auth
//	@Accept			json
//	@Param			user	body	AnonymousSignUpRequest	true	"user to create"
//	@Produce		json
//	@Header			201	{string}	Cookie	"jwt token to sign in"
//	@Success		201	{object}	users.User
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/login/anonymous [post]
func (api *API) LoginAnonymous(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.auth.api.login_anonymous")
	defer span.End()
	log := logger.FromContext(ctx)

	var body AnonymousSignUpRequest
	if err := render.Decode(r, &body); err != nil {
		otel.RecordErrorSpan(span, err, new("unable to decode body"))
		log.Errorw("unable to decode body", "err", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	user, token, err := api.service.LoginAnonymous(ctx, body.Name)
	if err != nil {
		common.Throw(w, r, err)
		return
	}

	cookie := http.Cookie{
		Name:     "jwt",
		Value:    token,
		Domain:   getTopLevelHost(r),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHttps(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   math.MaxInt32,
	}
	http.SetCookie(w, &cookie)

	render.Status(r, http.StatusCreated)
	render.Respond(w, r, user)
}

// Log the current user out
//
//	@Summary		Log the current user out
//	@Description	Log the current user out
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Success		204
//	@Router			/login [delete]
func (api *API) Logout(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "scrumlr.auth.api.logout")
	defer span.End()

	cookie := http.Cookie{
		Name:     "jwt",
		Value:    "deleted",
		Domain:   getTopLevelHost(r),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHttps(r),
		MaxAge:   -1,
		Expires:  time.UnixMilli(0),
	}
	http.SetCookie(w, &cookie)

	render.Status(r, http.StatusNoContent)
	render.Respond(w, r, nil)
}

// Redirect the user to the specified auth provider consent page
//
//	@Summary		Redirect the user to the specified auth provider consent page
//	@Description	Redirect the user to the specified auth provider consent page
//	@Tags			auth
//	@Accept			json
//	@Param			provider	path	string	true	"provider to use to login"	Enums(GOOGLE, MICROSOFT, AZURE_AD, GITHUB, APPLE, OIDC)
//	@Produce		json
//	@Success		307
//	@Failure		400	{object}	common.APIError
//	@Router			/login/{provider} [get]
func (api *API) BeginAuthProviderVerification(w http.ResponseWriter, r *http.Request) {
	providerName := chi.URLParam(r, "provider")
	accountType, err := account.NewAccountType(providerName)
	if err != nil {
		http.Error(w, "unsupported auth provider", http.StatusBadRequest)
		return
	}

	provider, err := api.service.GetProvider(accountType)
	if err != nil {
		http.Error(w, "auth provider not configured", http.StatusBadRequest)
		return
	}

	nonce, err := generateNonce(32)
	if err != nil {
		http.Error(w, "failed to generate state nonce", http.StatusInternalServerError)
		return
	}

	state := strings.ToLower(providerName) + "__" + nonce
	returnUrl := r.URL.Query().Get("state")
	if returnUrl != "" {
		if isSafeRelativeUrl(returnUrl) {
			state = fmt.Sprintf("%s__%s", state, returnUrl)
		}
	}

	sameSite := http.SameSiteLaxMode
	if accountType == account.Apple {
		// apple auth is a cross site post request which
		// requires the none state for the auth_state cookie
		sameSite = http.SameSiteNoneMode
	}

	stateCookie := http.Cookie{
		Name:     "auth_state",
		Value:    state,
		Domain:   getTopLevelHost(r),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHttps(r),
		SameSite: sameSite,
		MaxAge:   int(time.Minute.Seconds() * 5),
	}
	http.SetCookie(w, &stateCookie)

	authUrl := provider.AuthUrl(state)
	http.Redirect(w, r, authUrl, http.StatusTemporaryRedirect)
}

// Verify the auth provider call with the query response mode and create or update a user
// Redirect to the page provider with the state
//
//	@Summary		Verify the auth provider call and create or update a user
//	@Description	Verify the auth provider call and create or update a user. Redirect to the page provider with the state
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Header			303	{string}	Cookie		"jwt token to sign in"
//	@Header			303	{string}	Location	"Redirect url"
//	@Success		303	{object}	users.User
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/login/{provider}/callback [get]
func (api *API) VerifyQueryAuthProviderCallback(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.login.api.verify_query_auth_provider")
	defer span.End()
	log := logger.FromContext(ctx)

	state, err := r.Cookie("auth_state")
	if err != nil {
		otel.RecordErrorSpan(span, err, new("auth state not found"))
		http.Error(w, "auth state not found", http.StatusBadRequest)
		return
	}

	queryState := r.URL.Query().Get("state")
	if queryState != state.Value {
		otel.RecordErrorSpan(span, errors.New("auth state does not match"), new("failed to verify auth state"))
		http.Error(w, "auth state did not match", http.StatusBadRequest)
		return
	}

	clearCookie := http.Cookie{
		Name:     "auth_state",
		Value:    "",
		Domain:   getTopLevelHost(r),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHttps(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
		Expires:  time.UnixMilli(0),
	}
	http.SetCookie(w, &clearCookie)

	providerName := chi.URLParam(r, "provider")
	accountType, err := account.NewAccountType(providerName)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("user provider not supported"))
		http.Error(w, "unsupported auth provider", http.StatusBadRequest)
		return
	}

	providerError := r.URL.Query().Get("error")
	if providerError != "" {
		errorDescription := r.URL.Query().Get("error_description")
		log.Errorw("auth provider returned an error", "error", providerError, "description", errorDescription)
		http.Error(w, fmt.Sprintf("authentication failed: %s", providerError), http.StatusBadRequest)
		return
	}

	stateProvider, _, redirectPath := splitState(queryState)
	if !strings.EqualFold(stateProvider, providerName) {
		http.Error(w, "provider of state does not match", http.StatusBadRequest)
		return
	}

	code := r.URL.Query().Get("code")
	token, err := api.service.Login(ctx, code, accountType, "")
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to login"))
		common.Throw(w, r, err)
		return
	}

	cookie := http.Cookie{
		Name:     "jwt",
		Value:    token,
		Domain:   getTopLevelHost(r),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHttps(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  api.clock.Now().AddDate(0, 0, 3*7),
	}
	http.SetCookie(w, &cookie)

	redirectUrl := api.buildRedirectUrl(redirectPath)

	w.Header().Set("Location", redirectUrl)
	w.WriteHeader(http.StatusSeeOther)
}

// Verify the auth provider call with the form post response mode and create or update a user
// Redirect to the page provider with the state
//
//	@Summary		Verify the auth provider call and create or update a user
//	@Description	Verify the auth provider call and create or update a user. Redirect to the page provider with the state
//	@Tags			auth
//	@Accept			json
//	@Produce		json
//	@Header			303	{string}	Cookie		"jwt token to sign in"
//	@Header			303	{string}	Location	"Redirect url"
//	@Success		303	{object}	users.User
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/login/{provider}/callback [post]
func (api *API) VerifyPostAuthProviderCallback(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.login.api.verify_form_post_auth_provider")
	defer span.End()
	log := logger.FromContext(ctx)

	err := r.ParseForm()
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to parse form"))
		http.Error(w, "failed to parse form", http.StatusBadRequest)
		return
	}

	providerError := r.PostFormValue("error")
	if providerError != "" {
		errorDescription := r.PostFormValue("error_description")
		log.Errorw("auth provider returned an error", "error", providerError, "description", errorDescription)
		http.Error(w, fmt.Sprintf("authentication failed: %s", providerError), http.StatusBadRequest)
		return
	}

	formState := r.PostFormValue("state")
	code := r.PostFormValue("code")

	state, err := r.Cookie("auth_state")
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get auth state"))
		http.Error(w, "auth state not found", http.StatusBadRequest)
		return
	}

	if formState != state.Value {
		otel.RecordErrorSpan(span, errors.New("failed to verify auth state"), new("failed to verify auth state"))
		http.Error(w, "auth state did not match", http.StatusBadRequest)
		return
	}

	clearCookie := http.Cookie{
		Name:     "auth_state",
		Value:    "",
		Domain:   getTopLevelHost(r),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHttps(r),
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
		Expires:  time.UnixMilli(0),
	}
	http.SetCookie(w, &clearCookie)

	providerName := chi.URLParam(r, "provider")
	accountType, err := account.NewAccountType(providerName)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("user provider not supported"))
		http.Error(w, "unsupported auth provider", http.StatusBadRequest)
		return
	}

	stateProvider, _, redirectPath := splitState(formState)
	if !strings.EqualFold(stateProvider, providerName) {
		http.Error(w, "provider of state does not match", http.StatusBadRequest)
		return
	}

	userValue := r.PostFormValue("user")
	token, err := api.service.Login(ctx, code, accountType, userValue)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to login"))
		common.Throw(w, r, err)
		return
	}

	cookie := http.Cookie{
		Name:     "jwt",
		Value:    token,
		Domain:   getTopLevelHost(r),
		Path:     "/",
		HttpOnly: true,
		Secure:   isHttps(r),
		SameSite: http.SameSiteStrictMode,
		Expires:  api.clock.Now().AddDate(0, 0, 3*7),
	}
	http.SetCookie(w, &cookie)

	redirectUrl := api.buildRedirectUrl(redirectPath)

	w.Header().Set("Location", redirectUrl)
	w.WriteHeader(http.StatusSeeOther)
}

func (api *API) buildRedirectUrl(returnPath string) string {
	baseUrl := strings.TrimRight(api.frontendUrl, "/")
	path := "/"

	if returnPath != "" && isSafeRelativeUrl(returnPath) {
		path = returnPath
	}

	return baseUrl + path
}

func generateNonce(length int) (string, error) {
	nonce := make([]byte, length)
	_, err := rand.Read(nonce)
	if err != nil {
		return "", err
	}

	return base64.RawURLEncoding.EncodeToString(nonce), nil
}

func splitState(state string) (string, string, string) {
	provider, rest, _ := strings.Cut(state, "__")
	nonce, redirectPath, _ := strings.Cut(rest, "__")

	return provider, nonce, redirectPath
}

func isSafeRelativeUrl(relativeUrl string) bool {
	if !strings.HasPrefix(relativeUrl, "/") || strings.HasPrefix(relativeUrl, "//") || strings.HasPrefix(relativeUrl, "/\\") {
		return false
	}

	u, err := url.Parse(relativeUrl)
	if err != nil {
		return false
	}

	return u.Scheme == "" && u.Host == ""
}

func isHttps(r *http.Request) bool {
	return r.TLS != nil ||
		strings.HasPrefix(r.Header.Get("Origin"), "https") ||
		strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func getTopLevelHost(r *http.Request) string {
	hostname := r.Host
	if strings.Contains(hostname, ":") {
		hostname, _, _ = net.SplitHostPort(hostname)
	}

	if hostname == "localhost" || net.ParseIP(hostname) != nil {
		return ""
	}

	domain, err := publicsuffix.Domain(hostname)
	if err != nil {
		logger.Get().Warnw("Error getting domain", "hostname", hostname, "err", err)
		return ""
	}
	return domain
}
