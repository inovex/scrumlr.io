package auth

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

type AuthApi interface {
	Logout(w http.ResponseWriter, r *http.Request)
	LoginAnonymous(w http.ResponseWriter, r *http.Request)
	BeginAuthProviderVerification(w http.ResponseWriter, r *http.Request)
	VerifyQueryAuthProviderCallback(w http.ResponseWriter, r *http.Request)
	VerifyPostAuthProviderCallback(w http.ResponseWriter, r *http.Request)

	Verifier() func(http.Handler) http.Handler
	Authenticator() func(http.Handler) http.Handler
	AnonymousLoginDisabledContext(next http.Handler) http.Handler
}

type Router struct {
	authApi AuthApi
}

func (r *Router) RegisterRoutes() chi.Router {
	router := chi.NewRouter()
	router.Delete("/", r.authApi.Logout)
	router.With(r.authApi.AnonymousLoginDisabledContext).
		Post("/anonymous", r.authApi.LoginAnonymous)

	router.Route("/{provider}", func(router chi.Router) {
		router.Get("/", r.authApi.BeginAuthProviderVerification)
		router.Get("/callback", r.authApi.VerifyQueryAuthProviderCallback)
		router.Post("/callback", r.authApi.VerifyPostAuthProviderCallback)
	})

	return router
}

func NewAuthRouter(authApi AuthApi) *Router {
	r := new(Router)
	r.authApi = authApi
	return r
}
