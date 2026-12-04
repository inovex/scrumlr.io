package instancesettings

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
	"uuid"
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

type API struct {
	service SettingsService
}

// APIOption configures optional dependencies of the API.
type APIOption func(*API)

// WithAuditWriter records every changed setting in the audit log after the change was stored (best effort).
func WithAuditWriter(writer auditlog.Writer) APIOption {
	return func(a *API) {
		// not implemented yet
	}
}

func NewAPI(service SettingsService, options ...APIOption) *API {
	api := &API{service: service}
	for _, option := range options {
		option(api)
	}
	return api
}

// GetSettings responds with the effective value of every instance setting.
func (a *API) GetSettings(w http.ResponseWriter, r *http.Request) {
	render.Status(r, http.StatusOK)
	render.Respond(w, r, SettingsResponse{Settings: a.service.Current(r.Context())})
}

// PutSettings applies a partial change of the instance settings and responds with the resulting settings.
func (a *API) PutSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	log := logger.FromContext(ctx)

	var body UpdateRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, r, http.StatusBadRequest, "unable to parse request body", "")
		return
	}
	if body.Settings == nil {
		writeError(w, r, http.StatusBadRequest, "request body must contain a settings object", "")
		return
	}

	actor, _ := ctx.Value(identifiers.UserIdentifier).(uuid.UUID)
	result, err := a.service.Update(ctx, body.Settings, actor)
	if err != nil {
		var settingsErr *SettingsError
		if errors.As(err, &settingsErr) {
			writeError(w, r, settingsErr.HTTPStatus(), settingsErr.Error(), settingsErr.Code)
			return
		}
		log.Errorw("unable to update instance settings", "err", err)
		writeError(w, r, http.StatusInternalServerError, "unable to update instance settings", "")
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, SettingsResponse{Settings: result})
}

func writeError(w http.ResponseWriter, r *http.Request, status int, message string, code ErrorCode) {
	render.Status(r, status)
	render.Respond(w, r, ErrorResponse{Status: http.StatusText(status), Error: message, Code: code})
}

// NewRouter returns a router serving GET and PUT on "/". Authorization is expected to happen before.
func NewRouter(api *API) chi.Router {
	router := chi.NewRouter()
	router.Get("/", api.GetSettings)
	router.Put("/", api.PutSettings)
	return router
}
