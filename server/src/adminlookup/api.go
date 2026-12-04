package adminlookup

import (
	"github.com/go-chi/chi/v5"
)

// API serves the lookup routes below /admin/users and /admin/boards. Authorization (instance admin) is expected to
// happen before; the acting admin is read from identifiers.UserIdentifier (missing: 401).
type API struct {
	service Service
}

// NewAPI returns the API answering with the service.
func NewAPI(service Service) *API {
	return &API{service: service}
}

// RegisterUserRoutes adds GET /, GET /{id} and GET /{id}/boards to the router mounted at /admin/users.
func (a *API) RegisterUserRoutes(r chi.Router) {}

// RegisterBoardRoutes adds GET /, GET /{id} and GET /{id}/participants to the router mounted at /admin/boards.
func (a *API) RegisterBoardRoutes(r chi.Router) {}
