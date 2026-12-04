package api

import (
	"net/http"

	"uuid"

	"github.com/go-chi/chi/v5"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/timeprovider"
)

// WithAuditWriter sets the writer used to record denied access to the admin area. Repeated denials are recorded
// once per minute and the number of entries per minute is limited. Without a writer nothing is recorded.
func WithAuditWriter(writer auditlog.Writer) Option {
	return func(s *Server) {
		s.deniedAccess = auditlog.NewDeniedAccessRecorder(writer, timeprovider.NewClock())
	}
}

// WithAdminAuditLogRoutes sets the router mounted at /admin/audit-log.
func WithAdminAuditLogRoutes(routes chi.Router) Option {
	return func(s *Server) {
		s.adminAuditLogRoutes = routes
	}
}

// recordDeniedAccess writes access.denied for a signed-in user without the admin role (best effort). Only the
// method and the route pattern are recorded, never the requested path with its ids or the query.
func (s *Server) recordDeniedAccess(r *http.Request, userID uuid.UUID) {
	if s.deniedAccess == nil {
		return
	}
	s.deniedAccess.Record(r.Context(), userID, r.Method, routePattern(r))
}

// routePattern returns the full pattern of the route the request is for, e.g. /admin/users/{id}. Middlewares run
// before the sub routers have matched the rest of the path, so the pattern is looked up in the root router; if
// that fails, the pattern matched so far (e.g. /admin/*) is used.
func routePattern(r *http.Request) string {
	rctx := chi.RouteContext(r.Context())
	if rctx == nil {
		return ""
	}
	if rctx.Routes != nil {
		path := r.URL.RawPath
		if path == "" {
			path = r.URL.Path
		}
		if pattern := rctx.Routes.Find(chi.NewRouteContext(), r.Method, path); pattern != "" {
			return pattern
		}
	}
	return rctx.RoutePattern()
}
