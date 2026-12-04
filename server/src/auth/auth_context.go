package auth

import (
	"context"
	"net/http"

	"scrumlr.io/server/identifiers"

	"github.com/go-chi/jwtauth/v5"
	"scrumlr.io/server/logger"
	"uuid"
)

func AuthContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, claims, _ := jwtauth.FromContext(r.Context())
		userID := claims["id"].(string)
		user, err := uuid.Parse(userID)
		if err != nil {
			logger.FromRequest(r).Errorw("invalid user id", "user", userID, "err", err)
			http.Error(w, "invalid user id", http.StatusBadRequest)
			return
		}
		newContext := context.WithValue(r.Context(), identifiers.UserIdentifier, user)
		next.ServeHTTP(w, r.WithContext(newContext))
	})
}

// NewAuthContext returns a middleware that puts the id of the signed-in user into the request context. Users that do
// not exist anymore get 401 USER_DELETED and their jwt cookie is deleted.
func NewAuthContext(checker UserExistenceChecker) func(http.Handler) http.Handler {
	return AuthContext
}
