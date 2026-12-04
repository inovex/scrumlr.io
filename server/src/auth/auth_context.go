package auth

import (
	"context"
	"net/http"
	"time"

	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"

	"github.com/go-chi/jwtauth/v5"
	"scrumlr.io/server/logger"
	"uuid"
)

// CodeUserDeleted is the error code of requests of signed-in users that do not exist anymore.
const CodeUserDeleted = "USER_DELETED"

var userDeletedError = &common.APIError{
	StatusCode: http.StatusUnauthorized,
	StatusText: "Unauthorized.",
	ErrorText:  "user does not exist",
	Code:       CodeUserDeleted,
}

// NewAuthContext returns a middleware that puts the id of the signed-in user into the request context. Users that do
// not exist anymore get 401 USER_DELETED and their jwt cookie is deleted.
func NewAuthContext(checker UserExistenceChecker) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log := logger.FromRequest(r)

			_, claims, _ := jwtauth.FromContext(r.Context())
			userID, _ := claims["id"].(string)
			user, err := uuid.Parse(userID)
			if err != nil {
				log.Errorw("invalid user id", "user", userID, "err", err)
				http.Error(w, "invalid user id", http.StatusBadRequest)
				return
			}

			exists, err := checker.UserExists(r.Context(), user)
			if err != nil {
				log.Errorw("unable to check whether the user exists", "user", user, "err", err)
				common.Throw(w, r, common.InternalServerError)
				return
			}
			if !exists {
				log.Infow("rejected request of a user that does not exist anymore", "user", user)
				deleteJWTCookie(w, r)
				common.Throw(w, r, userDeletedError)
				return
			}

			newContext := context.WithValue(r.Context(), identifiers.UserIdentifier, user)
			next.ServeHTTP(w, r.WithContext(newContext))
		})
	}
}

// deleteJWTCookie expires the jwt cookie like a logout, also the one of the subdomain.
func deleteJWTCookie(w http.ResponseWriter, r *http.Request) {
	cookie := http.Cookie{Name: "jwt", Value: "deleted", Path: "/", MaxAge: -1, Expires: time.UnixMilli(0)}
	common.SealCookie(r, &cookie)
	http.SetCookie(w, &cookie)

	if common.GetHostWithoutPort(r) != common.GetTopLevelHost(r) {
		cookieWithSubdomain := http.Cookie{Name: "jwt", Value: "deleted", Path: "/", MaxAge: -1, Expires: time.UnixMilli(0)}
		common.SealCookie(r, &cookieWithSubdomain)
		cookieWithSubdomain.Domain = common.GetHostWithoutPort(r)
		http.SetCookie(w, &cookieWithSubdomain)
	}
}
