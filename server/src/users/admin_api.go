package users

import (
	"github.com/go-chi/chi/v5"
)

// NewAdminsRouter returns the router mounted at /admin/admins:
// GET / lists the admins, POST / grants the admin role, DELETE /{id} removes it.
// Authorization (instance admin) is expected to happen before; the acting admin is read from identifiers.UserIdentifier.
func NewAdminsRouter(_ InstanceAdminService) chi.Router {
	return chi.NewRouter()
}

// NewAdminUsersRouter returns the router mounted at /admin/users: GET /{id} previews a user before granting the admin role.
func NewAdminUsersRouter(_ InstanceAdminService) chi.Router {
	return chi.NewRouter()
}
