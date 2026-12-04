package instancesettings

import (
	"encoding/json"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// SettingsResponse is the body of GET and PUT /admin/settings.
type SettingsResponse struct {
	Settings Effective `json:"settings"`
}

// UpdateRequest is the body of PUT /admin/settings.
type UpdateRequest struct {
	Settings map[string]json.RawMessage `json:"settings"`
}

// ErrorResponse is the error body for rejected settings changes.
type ErrorResponse struct {
	Status string    `json:"status"`
	Error  string    `json:"error"`
	Code   ErrorCode `json:"code,omitempty"`
}

type API struct{}

func NewAPI(service SettingsService) *API {
	panic("not implemented")
}

func (a *API) GetSettings(w http.ResponseWriter, r *http.Request) {
	panic("not implemented")
}

func (a *API) PutSettings(w http.ResponseWriter, r *http.Request) {
	panic("not implemented")
}

// NewRouter returns a router serving GET and PUT on "/". Authorization is expected to happen before.
func NewRouter(api *API) chi.Router {
	panic("not implemented")
}
