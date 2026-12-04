package api

import (
	"net/http"

	"scrumlr.io/server/common"
)

// InstanceAdminContext lets only instance admins pass. Anonymous users and users without the admin role get 403.
func (s *Server) InstanceAdminContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		common.Throw(w, r, &common.APIError{StatusCode: http.StatusNotImplemented, StatusText: "not implemented"})
	})
}

// AnonymousHistoryContext rejects anonymous users with 403 ANONYMOUS_HISTORY_DISABLED while the board history is
// disabled for anonymous users.
func (s *Server) AnonymousHistoryContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		common.Throw(w, r, &common.APIError{StatusCode: http.StatusNotImplemented, StatusText: "not implemented"})
	})
}

// getAdminProviders lists the login providers configured for this deployment (read only).
func (s *Server) getAdminProviders(w http.ResponseWriter, r *http.Request) {
	common.Throw(w, r, &common.APIError{StatusCode: http.StatusNotImplemented, StatusText: "not implemented"})
}
