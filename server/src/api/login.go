package api

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"scrumlr.io/server/auth"
	"scrumlr.io/server/authproviders"
	"scrumlr.io/server/otel"
	"scrumlr.io/server/users"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"github.com/markbates/goth/gothic"
	"scrumlr.io/server/common"
	"scrumlr.io/server/logger"
)

var errUnknownLoginProvider = errors.New("the login provider is unknown")

//var tracer trace.Tracer = otel.Tracer("scrumlr.io/server/api")

// LoginProviderResolver tells which login provider can be used right now. *authproviders.Registry implements it.
type LoginProviderResolver interface {
	// Resolve returns the provider if it exists, is enabled and its status is OK.
	Resolve(slug string) (authproviders.Provider, bool)
}

// LoginProviderContext answers 404 for /login/{provider} and its callback if the provider is unknown, disabled or
// not usable (status ERROR). The provider is looked up on every request.
func (s *Server) LoginProviderContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.loginProviders == nil {
			common.Throw(w, r, common.NotFoundError)
			return
		}
		provider, ok := s.loginProviders.Resolve(chi.URLParam(r, "provider"))
		if !ok {
			common.Throw(w, r, common.NotFoundError)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), loginProviderKey{}, provider)))
	})
}

// loginProviderKey stores the provider resolved by LoginProviderContext in the request context.
type loginProviderKey struct{}

// createExternalUser creates or updates the user who signed in with the provider. OIDC users are stored per
// provider id, so that the same subject at two providers results in two users.
func (s *Server) createExternalUser(ctx context.Context, provider authproviders.Provider, userInfo *auth.UserInformation) (*users.User, error) {
	if provider.Type == common.TypeOIDC {
		providerID := provider.ID
		if provider.Source == authproviders.SourceDeployment {
			providerID = users.DeploymentOIDCProviderID
		}
		return s.users.CreateOIDCUser(ctx, providerID, userInfo.Ident, userInfo.Name, userInfo.AvatarURL)
	}
	return s.users.Create(ctx, userInfo.Ident, userInfo.Name, userInfo.AvatarURL, provider.Type)
}

// AnonymousSignUpRequest represents the request to create a new anonymous user.
type AnonymousSignUpRequest struct {
	// The display name of the user.
	Name string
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
func (s *Server) signInAnonymously(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.login.api.signin.anonymous")
	defer span.End()
	log := logger.FromContext(ctx)

	var body AnonymousSignUpRequest
	if err := render.Decode(r, &body); err != nil {
		otel.RecordErrorSpan(span, err, new("unable to decode body"))
		log.Errorw("unable to decode body", "err", err)
		w.WriteHeader(http.StatusBadRequest)
		return
	}

	user, err := s.users.Create(ctx, "", body.Name, "", common.Anonymous)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create anonyoums user"))
		common.Throw(w, r, mapError(err))
		return
	}

	tokenString, err := s.auth.Sign(map[string]any{"id": user.ID})
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to generate token string"))
		log.Errorw("unable to generate token string", "err", err)
		common.Throw(w, r, common.InternalServerError)
		return
	}

	cookie := http.Cookie{Name: "jwt", Value: tokenString, Path: "/", HttpOnly: true, MaxAge: math.MaxInt32}
	common.SealCookie(r, &cookie)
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
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	_, span := tracer.Start(r.Context(), "scrumlr.login.api.logout")
	defer span.End()

	cookie := http.Cookie{Name: "jwt", Value: "deleted", Path: "/", MaxAge: -1, Expires: time.UnixMilli(0)}
	common.SealCookie(r, &cookie)
	http.SetCookie(w, &cookie)

	if common.GetHostWithoutPort(r) != common.GetTopLevelHost(r) {
		cookieWithSubdomain := http.Cookie{Name: "jwt", Value: "deleted", Path: "/", MaxAge: -1, Expires: time.UnixMilli(0)}
		common.SealCookie(r, &cookieWithSubdomain)
		cookieWithSubdomain.Domain = common.GetHostWithoutPort(r)
		http.SetCookie(w, &cookieWithSubdomain)
	}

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
func (s *Server) beginAuthProviderVerification(w http.ResponseWriter, r *http.Request) {
	gothic.BeginAuthHandler(w, r)
}

// Verify the auth provider call and create or update a user
// Redirect to the page provider with the state
//
//	@Summary		Verify the auth provider call and create or update a user
//	@Description	Verify the auth provider call and create or update a user. Redirect to the page provider with the state
//	@Tags			auth
//	@Accept			json
//	@Param			user	body	AnonymousSignUpRequest	true	"user to create"
//	@Produce		json
//	@Header			303	{string}	Cookie		"jwt token to sign in"
//	@Header			303	{string}	Location	"Redirect url"
//	@Success		303	{object}	users.User
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/login/{provider}/callback [get]
func (s *Server) verifyAuthProviderCallback(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.login.api.verify_auth_provider")
	defer span.End()
	log := logger.FromContext(ctx)

	externalUser, err := gothic.CompleteUserAuth(w, r)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to complete user auth"))
		w.WriteHeader(http.StatusInternalServerError)
		log.Errorw("could not complete user auth", "err", err)
		return
	}

	// the provider was resolved by LoginProviderContext; it is not derived from the goth provider name,
	// because custom providers are named after their slug
	provider, ok := r.Context().Value(loginProviderKey{}).(authproviders.Provider)
	if !ok || provider.Slug != externalUser.Provider {
		otel.RecordErrorSpan(span, errUnknownLoginProvider, new("user provider not supported"))
		w.WriteHeader(http.StatusInternalServerError)
		log.Errorw("unsupported user provider", "provider", externalUser.Provider)
		return
	}

	userInfo, err := s.auth.ExtractUserInformation(provider.Type, &externalUser)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("insufficient user information from external auth source"))
		w.WriteHeader(http.StatusInternalServerError)
		log.Errorw("insufficient user information from external auth source", "err", err)
		return
	}

	var internalUser *users.User
	internalUser, err = s.createExternalUser(ctx, provider, userInfo)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create user"))
		w.WriteHeader(http.StatusInternalServerError)
		log.Errorw("could not create user", "err", err)
		return
	}

	tokenString, _ := s.auth.Sign(map[string]any{"id": internalUser.ID})
	cookie := http.Cookie{Name: "jwt", Value: tokenString, Path: "/", Expires: time.Now().AddDate(0, 0, 3*7)}
	common.SealCookie(r, &cookie)
	http.SetCookie(w, &cookie)

	state := gothic.GetState(r)
	stateSplit := strings.Split(state, "__")
	if len(stateSplit) > 1 {
		w.Header().Set("Location", stateSplit[1])
		w.WriteHeader(http.StatusSeeOther)
		return
	}
	w.Header().Set("Location", s.buildRelativeURL("/"))
	w.WriteHeader(http.StatusSeeOther)
}
