package api

import (
	"github.com/go-chi/chi/v5"
	"scrumlr.io/server/auditlog"
)

// WithAuditWriter sets the writer used to record denied access to the admin area.
// Without a writer nothing is recorded.
func WithAuditWriter(writer auditlog.Writer) Option {
	return func(s *Server) {
		// not implemented yet
	}
}

// WithAdminAuditLogRoutes sets the router mounted at /admin/audit-log.
func WithAdminAuditLogRoutes(routes chi.Router) Option {
	return func(s *Server) {
		// not implemented yet
	}
}
