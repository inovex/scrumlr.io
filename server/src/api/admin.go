package api

import (
	"database/sql"
	"errors"
	"net/http"

	"uuid"

	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
)

var unauthorizedError = &common.APIError{StatusCode: http.StatusUnauthorized, StatusText: "Unauthorized."}

// InstanceAdminContext lets only instance admins pass. Anonymous users and users without the admin role get 403,
// which is recorded in the audit log as access.denied (best effort); unknown users get 401 and are not recorded.
func (s *Server) InstanceAdminContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log := logger.FromRequest(r)

		userID, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
		if !ok {
			common.Throw(w, r, unauthorizedError)
			return
		}

		isAdmin, err := s.users.IsInstanceAdmin(r.Context(), userID)
		if errors.Is(err, sql.ErrNoRows) {
			// the signed-in user does not exist (anymore)
			common.Throw(w, r, unauthorizedError)
			return
		}
		if err != nil {
			log.Errorw("unable to check the instance role", "user", userID, "err", err)
			common.Throw(w, r, common.InternalServerError)
			return
		}

		if !isAdmin {
			s.recordDeniedAccess(r, userID)
			common.Throw(w, r, common.ForbiddenError(errors.New("only instance admins are allowed to do this")))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// AnonymousHistoryContext rejects anonymous users with 403 ANONYMOUS_HISTORY_DISABLED while the board history is
// disabled for anonymous users.
func (s *Server) AnonymousHistoryContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log := logger.FromRequest(r)

		userID, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
		if !ok {
			log.Errorw("invalid or missing user identifier in context")
			common.Throw(w, r, common.InternalServerError)
			return
		}

		if s.settings.Current(r.Context()).AnonymousHistoryEnabled {
			next.ServeHTTP(w, r)
			return
		}

		user, err := s.users.Get(r.Context(), userID)
		if err != nil {
			log.Errorw("could not fetch user", "user", userID, "err", err)
			common.Throw(w, r, common.InternalServerError)
			return
		}

		if user.AccountType == common.Anonymous {
			common.Throw(w, r, common.ForbiddenErrorWithCode(errors.New("the board history is not available for anonymous users"), codeAnonymousHistoryDisabled))
			return
		}

		next.ServeHTTP(w, r)
	})
}
