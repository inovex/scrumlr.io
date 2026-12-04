package authproviders

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// SetEnabledRequest is the body of PUT /admin/providers/{id}/enabled.
type SetEnabledRequest struct {
	Enabled *bool `json:"enabled"`
}

// TestRequest is the body of POST /admin/providers/test.
type TestRequest struct {
	DiscoveryURL string `json:"discoveryUrl"`
}

// API serves /admin/providers. Authorization (instance admin) is expected to happen before;
// the acting user is read from identifiers.UserIdentifier. Errors use common.APIError with "code".
type API struct {
	service *Service
}

func NewAPI(service *Service) *API {
	return &API{service: service}
}

// GetProviders answers GET / with the Overview.
func (a *API) GetProviders(w http.ResponseWriter, r *http.Request) {
	panic("not implemented")
}

// CreateProvider answers POST / with 201 and the created provider.
func (a *API) CreateProvider(w http.ResponseWriter, r *http.Request) {
	panic("not implemented")
}

// SetEnabled answers PUT /{id}/enabled with 200 and the changed provider.
func (a *API) SetEnabled(w http.ResponseWriter, r *http.Request) {
	panic("not implemented")
}

// DeleteProvider answers DELETE /{id} with 204.
func (a *API) DeleteProvider(w http.ResponseWriter, r *http.Request) {
	panic("not implemented")
}

// TestProvider answers POST /test with 200 and a TestResult.
func (a *API) TestProvider(w http.ResponseWriter, r *http.Request) {
	panic("not implemented")
}

// NewRouter returns the router mounted at /admin/providers.
func NewRouter(api *API) chi.Router {
	router := chi.NewRouter()
	router.Get("/", api.GetProviders)
	router.Post("/", api.CreateProvider)
	router.Post("/test", api.TestProvider)
	router.Put("/{id}/enabled", api.SetEnabled)
	router.Delete("/{id}", api.DeleteProvider)
	return router
}
