package auditlog

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"scrumlr.io/server/common"
)

// Machine readable error codes of GET /admin/audit-log.
const (
	CodeInvalidFilter = "INVALID_FILTER"
	CodeInvalidCursor = "INVALID_CURSOR"
	CodeInvalidLimit  = "INVALID_LIMIT"
	CodeInvalidID     = "INVALID_ID"
	CodeEntryNotFound = "AUDIT_ENTRY_NOT_FOUND"
)

// API serves /admin/audit-log. Authorization (instance admin) is expected to happen before.
type API struct {
	service Service
}

func NewAPI(service Service) *API {
	return &API{service: service}
}

// List answers GET / with a Page.
func (a *API) List(w http.ResponseWriter, r *http.Request) {
	common.Throw(w, r, &common.APIError{Err: errNotImplemented, StatusCode: http.StatusNotImplemented, StatusText: "Not implemented."})
}

// Get answers GET /{id} with a single entry.
func (a *API) Get(w http.ResponseWriter, r *http.Request) {
	common.Throw(w, r, &common.APIError{Err: errNotImplemented, StatusCode: http.StatusNotImplemented, StatusText: "Not implemented."})
}

// NewRouter returns the router mounted at /admin/audit-log.
func NewRouter(api *API) chi.Router {
	router := chi.NewRouter()
	router.Get("/", api.List)
	router.Get("/{id}", api.Get)
	return router
}
