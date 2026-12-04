package authproviders

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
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
	audit   auditlog.Writer
}

// APIOption configures optional dependencies of the API.
type APIOption func(*API)

// WithAuditWriter records created, deleted, enabled and disabled providers in the audit log after the change
// (best effort). Client ids and secrets are never recorded.
func WithAuditWriter(writer auditlog.Writer) APIOption {
	return func(a *API) {
		a.audit = writer
	}
}

func NewAPI(service *Service, options ...APIOption) *API {
	api := &API{service: service}
	for _, option := range options {
		option(api)
	}
	return api
}

// GetProviders answers GET / with the Overview.
func (a *API) GetProviders(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	overview, err := a.service.Overview(r.Context(), actor)
	if err != nil {
		a.throw(w, r, err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, overview)
}

// CreateProvider answers POST / with 201 and the created provider.
func (a *API) CreateProvider(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var request CreateRequest
	if err := decodeBody(r, &request); err != nil {
		common.Throw(w, r, common.BadRequestError(errors.New("unable to read the request body")))
		return
	}
	provider, err := a.service.Create(r.Context(), actor, request)
	if err != nil {
		a.throw(w, r, err)
		return
	}
	if created, ok := a.registered(provider.ID); ok {
		auditlog.WriteBestEffort(r.Context(), a.audit, auditlog.ProviderCreated(actor, created.ID, created.Slug, string(created.Type)))
	}
	render.Status(r, http.StatusCreated)
	render.Respond(w, r, provider)
}

// SetEnabled answers PUT /{id}/enabled with 200 and the changed provider.
func (a *API) SetEnabled(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	var request SetEnabledRequest
	if err := decodeBody(r, &request); err != nil || request.Enabled == nil {
		common.Throw(w, r, common.BadRequestError(errors.New(`the body must be {"enabled": true|false}`)))
		return
	}
	slug := chi.URLParam(r, "id")
	before, known := a.registered(slug)
	provider, err := a.service.SetEnabled(r.Context(), actor, slug, *request.Enabled)
	if err != nil {
		a.throw(w, r, err)
		return
	}
	if known && before.Enabled != provider.Enabled {
		a.recordToggle(r.Context(), actor, before, provider.Enabled)
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, provider)
}

// DeleteProvider answers DELETE /{id} with 204.
func (a *API) DeleteProvider(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(w, r)
	if !ok {
		return
	}
	slug := chi.URLParam(r, "id")
	before, known := a.registered(slug)
	if err := a.service.Delete(r.Context(), actor, slug); err != nil {
		a.throw(w, r, err)
		return
	}
	if known {
		auditlog.WriteBestEffort(r.Context(), a.audit, auditlog.ProviderDeleted(actor, before.ID, before.Slug, string(before.Type)))
	}
	w.WriteHeader(http.StatusNoContent)
}

// registered returns the provider with the given slug as currently known, including its UUID that the admin
// view does not show. Without audit writer nothing needs to be looked up.
func (a *API) registered(slug string) (Provider, bool) {
	if a.audit == nil {
		return Provider{}, false
	}
	return a.service.config.Registry.Get(slug)
}

// recordToggle records enabling or disabling a provider. Custom providers are identified by their UUID,
// providers of the deployment by their slug. Client ids and secrets are never recorded.
func (a *API) recordToggle(ctx context.Context, actor uuid.UUID, provider Provider, enabled bool) {
	target := provider.Slug
	if provider.Source == SourceDatabase {
		target = provider.ID.String()
	}
	entry := auditlog.ProviderDisabled(actor, target, provider.Slug)
	if enabled {
		entry = auditlog.ProviderEnabled(actor, target, provider.Slug)
	}
	auditlog.WriteBestEffort(ctx, a.audit, entry)
}

// TestProvider answers POST /test with 200 and a TestResult.
func (a *API) TestProvider(w http.ResponseWriter, r *http.Request) {
	if _, ok := actorFrom(w, r); !ok {
		return
	}
	var request TestRequest
	if err := decodeBody(r, &request); err != nil || strings.TrimSpace(request.DiscoveryURL) == "" {
		common.Throw(w, r, common.BadRequestError(errors.New("the discovery url is missing")))
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, a.service.Test(r.Context(), request.DiscoveryURL))
}

// maxBodyBytes limits request bodies; a provider configuration is small.
const maxBodyBytes = 64 << 10

// decodeBody decodes a JSON body regardless of the content type header.
func decodeBody(r *http.Request, target any) error {
	if r.Body == nil {
		return errors.New("missing body")
	}
	return json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes)).Decode(target)
}

// actorFrom reads the signed-in user; without one the request is answered with 401.
func actorFrom(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	actor, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
	if !ok {
		common.Throw(w, r, &common.APIError{StatusCode: http.StatusUnauthorized, StatusText: "Unauthorized."})
		return uuid.UUID{}, false
	}
	return actor, true
}

// throw answers with the status and code of a rejected change, 404 for unknown providers and 500 otherwise.
func (a *API) throw(w http.ResponseWriter, r *http.Request, err error) {
	var providerErr *ProviderError
	switch {
	case errors.As(err, &providerErr):
		common.Throw(w, r, &common.APIError{
			Err:        err,
			StatusCode: providerErr.HTTPStatus,
			StatusText: http.StatusText(providerErr.HTTPStatus),
			ErrorText:  providerErr.Message,
			Code:       string(providerErr.Code),
		})
	case errors.Is(err, ErrNotFound):
		common.Throw(w, r, common.NotFoundError)
	default:
		logger.FromRequest(r).Errorw("login provider request failed", "err", err)
		common.Throw(w, r, common.InternalServerError)
	}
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
