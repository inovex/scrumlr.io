package auth

import (
	"context"
	"errors"
	"math"
	"net/http"

	"uuid"

	"github.com/go-chi/jwtauth/v5"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
)

func AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log := logger.FromContext(r.Context())

		_, claims, err := jwtauth.FromContext(r.Context())
		if err != nil {
			log.Errorw("failed to get claims from context", "err", err)
			http.Error(w, "failed to get claims from context", http.StatusUnauthorized)
			return
		}

		id, ok := claims["id"].(string)
		if !ok {
			log.Error("failed to get user id")
			http.Error(w, "failed to get user id", http.StatusUnauthorized)
			return
		}

		userId, err := uuid.Parse(id)
		if err != nil {
			log.Errorw("invalid user id", "err", err)
			http.Error(w, "invalid user id", http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), identifiers.UserIdentifier, userId)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (api *API) AnonymousLoginDisabledContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log := logger.FromRequest(r)

		if api.anonymousLoginDisabled {
			log.Errorw("not allowed to login anonymously")
			common.Throw(w, r, common.ForbiddenError(errors.New("not authorized to login anonymously")))
			return
		}

		next.ServeHTTP(w, r)
	})
}

func (api *API) Authenticator() func(http.Handler) http.Handler {
	return api.service.Authenticator()
}

func (api *API) Verifier() func(http.Handler) http.Handler {
	if !api.service.HasUnsafeKey() {
		return func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				tokenString := extractToken(r)
				if tokenString == "" {
					ctx = jwtauth.NewContext(ctx, nil, jwtauth.ErrNoTokenFound)
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}

				token, err := api.service.VerifyToken(ctx, tokenString)
				ctx = jwtauth.NewContext(ctx, token, err)
				next.ServeHTTP(w, r.WithContext(ctx))
			})
		}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			log := logger.FromContext(ctx)

			tokenString := extractToken(r)
			if tokenString == "" {
				ctx = jwtauth.NewContext(ctx, nil, jwtauth.ErrNoTokenFound)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			token, err := api.service.VerifyToken(ctx, tokenString)
			if err == nil {
				// token is valid against the current auth
				ctx = jwtauth.NewContext(ctx, token, err)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			log.Debug("check if user tries to authenticate by a prior authentication key and attempt to migrate JWT to new key")
			token, newToken, err := api.service.MigrateUnsafeKey(ctx, tokenString)
			if err != nil {
				ctx = jwtauth.NewContext(ctx, nil, err)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			cookie := http.Cookie{
				Name:     "jwt",
				Value:    newToken,
				Domain:   getTopLevelHost(r),
				Path:     "/",
				HttpOnly: true,
				Secure:   isHttps(r),
				SameSite: http.SameSiteStrictMode,
				MaxAge:   math.MaxInt32,
			}
			http.SetCookie(w, &cookie)

			ctx = jwtauth.NewContext(ctx, token, err)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func extractToken(r *http.Request) string {
	var token string
	for _, fn := range []func(r *http.Request) string{jwtauth.TokenFromHeader, jwtauth.TokenFromCookie} {
		token = fn(r)
		if token != "" {
			break
		}
	}

	return token
}
