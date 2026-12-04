package users

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/otel"
)

// Machine readable error codes of the admin management endpoints.
const (
	codeUserNotFound  = "USER_NOT_FOUND"
	codeAnonymousUser = "ANONYMOUS_USER"
	codeSelfDemotion  = "SELF_DEMOTION"
	codeLastAdmin     = "LAST_ADMIN"
	codeNotAnAdmin    = "NOT_AN_ADMIN"
)

// GrantInstanceAdminRequest is the body of POST /admin/admins.
type GrantInstanceAdminRequest struct {
	UserID string `json:"userId"`
}

type instanceAdminAPI struct {
	service InstanceAdminService
	audit   auditlog.Writer
}

// AdminsRouterOption configures optional dependencies of the admins router.
type AdminsRouterOption func(*instanceAdminAPI)

// WithAuditWriter records granted and revoked admin roles in the audit log after the change (best effort).
func WithAuditWriter(writer auditlog.Writer) AdminsRouterOption {
	return func(api *instanceAdminAPI) {
		api.audit = writer
	}
}

// NewAdminsRouter returns the router mounted at /admin/admins:
// GET / lists the admins, POST / grants the admin role, DELETE /{id} removes it.
// Authorization (instance admin) is expected to happen before; the acting admin is read from identifiers.UserIdentifier.
func NewAdminsRouter(service InstanceAdminService, options ...AdminsRouterOption) chi.Router {
	api := &instanceAdminAPI{service: service}
	for _, option := range options {
		option(api)
	}
	router := chi.NewRouter()
	router.Use(requireActingUser)
	router.Get("/", api.listAdmins)
	router.Post("/", api.grantAdmin)
	router.Delete("/{id}", api.revokeAdmin)
	return router
}

// NewAdminUsersRouter returns the router mounted at /admin/users: GET /{id} previews a user before granting the admin role.
func NewAdminUsersRouter(service InstanceAdminService) chi.Router {
	api := &instanceAdminAPI{service: service}
	router := chi.NewRouter()
	router.Use(requireActingUser)
	router.Get("/{id}", api.previewUser)
	return router
}

// requireActingUser rejects requests without a signed-in user.
func requireActingUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := actingUser(r); !ok {
			common.Throw(w, r, &common.APIError{StatusCode: http.StatusUnauthorized, StatusText: "Unauthorized."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func actingUser(r *http.Request) (uuid.UUID, bool) {
	id, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
	return id, ok
}

// listAdmins returns all instance admins sorted by name
//
//	@Summary		Get instance admins
//	@Description	Get all instance admins sorted by name; current marks the requesting admin
//	@Tags			admin
//	@Produce		json
//	@Success		200	{object}	InstanceAdminList
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/admins [get]
func (api *instanceAdminAPI) listAdmins(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.admin.list_admins")
	defer span.End()

	actor, _ := actingUser(r)

	users, err := api.service.ListAdmins(ctx)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to list admins"))
		common.Throw(w, r, mapInstanceAdminError(err))
		return
	}

	admins := make([]InstanceAdmin, 0, len(users))
	for _, user := range users {
		admins = append(admins, instanceAdminFrom(user, actor))
	}
	slices.SortStableFunc(admins, func(a, b InstanceAdmin) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})

	render.Status(r, http.StatusOK)
	render.Respond(w, r, InstanceAdminList{Admins: admins})
}

// previewUser returns what an admin needs to know about a user before granting the admin role
//
//	@Summary		Preview a user
//	@Description	Get name, account type, instance role and number of boards of a user
//	@Tags			admin
//	@Param			id	path	string	true	"Id of the user"
//	@Produce		json
//	@Success		200	{object}	AdminUserPreview
//	@Failure		400	{object}	common.APIError
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/users/{id} [get]
func (api *instanceAdminAPI) previewUser(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.admin.preview_user")
	defer span.End()

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		otel.RecordErrorSpan(span, err, new("invalid user id"))
		common.Throw(w, r, common.BadRequestError(errors.New("invalid user id")))
		return
	}

	preview, err := api.service.GetUserPreview(ctx, id)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to preview user"))
		common.Throw(w, r, mapInstanceAdminError(err))
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, preview)
}

// grantAdmin makes a user an instance admin
//
//	@Summary		Grant the instance admin role
//	@Description	Make an existing, non-anonymous user an instance admin; granting it to an admin changes nothing
//	@Tags			admin
//	@Accept			json
//	@Param			body	body	GrantInstanceAdminRequest	true	"User to make an instance admin"
//	@Produce		json
//	@Success		200	{object}	InstanceAdmin	"the user already was an admin"
//	@Success		201	{object}	InstanceAdmin
//	@Failure		400	{object}	common.APIError
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Failure		422	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/admins [post]
func (api *instanceAdminAPI) grantAdmin(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.admin.grant_admin")
	defer span.End()

	actor, _ := actingUser(r)

	var body GrantInstanceAdminRequest
	if err := render.DecodeJSON(r.Body, &body); err != nil {
		otel.RecordErrorSpan(span, err, new("failed to decode body"))
		common.Throw(w, r, common.BadRequestError(err))
		return
	}

	id, err := uuid.Parse(body.UserID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("invalid user id"))
		common.Throw(w, r, common.BadRequestError(errors.New("invalid user id")))
		return
	}

	user, granted, err := api.service.GrantInstanceAdmin(ctx, id)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to grant instance admin"))
		common.Throw(w, r, mapInstanceAdminError(err))
		return
	}

	status := http.StatusOK
	if granted {
		status = http.StatusCreated
		auditlog.WriteBestEffort(ctx, api.audit, auditlog.AdminGranted(auditlog.AdminActor(actor), id))
	}
	render.Status(r, status)
	render.Respond(w, r, instanceAdminFrom(user, actor))
}

// revokeAdmin removes the instance admin role from another admin
//
//	@Summary		Revoke the instance admin role
//	@Description	Remove the instance admin role; admins cannot remove their own role and the last admin is always kept
//	@Tags			admin
//	@Param			id	path	string	true	"Id of the admin"
//	@Success		204
//	@Failure		400	{object}	common.APIError
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Failure		422	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/admins/{id} [delete]
func (api *instanceAdminAPI) revokeAdmin(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.admin.revoke_admin")
	defer span.End()

	actor, _ := actingUser(r)

	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		otel.RecordErrorSpan(span, err, new("invalid user id"))
		common.Throw(w, r, common.BadRequestError(errors.New("invalid user id")))
		return
	}

	if id == actor {
		otel.RecordErrorSpan(span, ErrSelfDemotion, new("self demotion"))
		common.Throw(w, r, common.UnprocessableEntityErrorWithCode(ErrSelfDemotion, codeSelfDemotion))
		return
	}

	if _, err := api.service.RevokeInstanceAdmin(ctx, id); err != nil {
		otel.RecordErrorSpan(span, err, new("failed to revoke instance admin"))
		common.Throw(w, r, mapInstanceAdminError(err))
		return
	}
	auditlog.WriteBestEffort(ctx, api.audit, auditlog.AdminRevoked(auditlog.AdminActor(actor), id))

	w.WriteHeader(http.StatusNoContent)
}

func instanceAdminFrom(user *User, actor uuid.UUID) InstanceAdmin {
	return InstanceAdmin{
		ID:          user.ID,
		Name:        user.Name,
		AccountType: user.AccountType,
		Avatar:      user.Avatar,
		Current:     user.ID == actor,
	}
}

// mapInstanceAdminError maps service errors to responses with a machine readable code.
func mapInstanceAdminError(err error) error {
	switch {
	case errors.Is(err, ErrLastInstanceAdmin):
		return common.UnprocessableEntityErrorWithCode(ErrLastInstanceAdmin, codeLastAdmin)
	case errors.Is(err, ErrAnonymousInstanceAdmin):
		return common.UnprocessableEntityErrorWithCode(ErrAnonymousInstanceAdmin, codeAnonymousUser)
	case errors.Is(err, ErrNotInstanceAdmin):
		return notFoundErrorWithCode(ErrNotInstanceAdmin, codeNotAnAdmin)
	}

	var userErr UserError
	if errors.As(err, &userErr) && userErr.Category == NotFound {
		return notFoundErrorWithCode(errors.New(userNotFoundMessage), codeUserNotFound)
	}
	return common.InternalServerError
}

// notFoundErrorWithCode returns a 404 error carrying a machine readable code.
func notFoundErrorWithCode(err error, code string) *common.APIError {
	return &common.APIError{
		Err:        err,
		StatusCode: http.StatusNotFound,
		StatusText: "Resource not found.",
		ErrorText:  err.Error(),
		Code:       code,
	}
}
