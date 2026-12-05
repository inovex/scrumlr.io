package dataprotection

import (
	"github.com/go-chi/chi/v5"
)

// API serves the deletion and transfer routes below /admin/users and /admin/boards. Authorization (instance admin)
// is expected to happen before; the acting admin is read from identifiers.UserIdentifier (missing: 401).
type API struct {
	service Service
}

// NewAPI returns the API answering with the service.
func NewAPI(service Service) *API {
	return &API{service: service}
}

// RegisterUserRoutes adds POST /{id}/deletion-preview and DELETE /{id} to the router mounted at /admin/users.
func (a *API) RegisterUserRoutes(r chi.Router) {}

// RegisterBoardRoutes adds DELETE /{id} and PUT /{id}/owner to the router mounted at /admin/boards.
func (a *API) RegisterBoardRoutes(r chi.Router) {}
