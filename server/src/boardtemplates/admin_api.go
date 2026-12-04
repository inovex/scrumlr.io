package boardtemplates

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
)

// InstanceTemplateService manages instance templates: templates without a creator that every user can read
// and only administrators can change.
type InstanceTemplateService interface {
	GetRecommended(ctx context.Context) ([]*BoardTemplateFull, error)
	CreateInstanceTemplate(ctx context.Context, body InstanceTemplateRequest) (*BoardTemplateFull, error)
	ReplaceInstanceTemplate(ctx context.Context, id uuid.UUID, body InstanceTemplateRequest) (*BoardTemplateFull, error)
	DeleteInstanceTemplate(ctx context.Context, id uuid.UUID) error
}

func NewInstanceTemplateService(db BoardTemplateDatabase) InstanceTemplateService {
	service := new(Service)
	service.database = db
	return service
}

// GetRecommended returns all instance templates with their columns, ordered by creation time and then by name.
func (service *Service) GetRecommended(ctx context.Context) ([]*BoardTemplateFull, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.get.recommended")
	defer span.End()

	templates, err := service.database.GetInstanceTemplates(ctx)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get instance templates"))
		logger.FromContext(ctx).Errorw("unable to list instance templates", "err", err)
		return nil, CreateBoardTemplateError(Internal, "failed to get instance templates", err)
	}

	slices.SortStableFunc(templates, func(a, b DatabaseBoardTemplateFull) int {
		if c := a.Template.CreatedAt.Compare(b.Template.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(valueOrEmpty(a.Template.Name), valueOrEmpty(b.Template.Name))
	})

	result := make([]*BoardTemplateFull, 0, len(templates))
	for _, template := range templates {
		result = append(result, instanceTemplateFrom(template))
	}
	return result, nil
}

// CreateInstanceTemplate validates the request and stores a new instance template with its columns.
func (service *Service) CreateInstanceTemplate(ctx context.Context, body InstanceTemplateRequest) (*BoardTemplateFull, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.create.instance")
	defer span.End()

	if err := validateInstanceTemplate(body); err != nil {
		otel.RecordErrorSpan(span, err, new("invalid instance template"))
		return nil, err
	}

	created, err := service.database.CreateInstanceTemplate(ctx, toDatabaseInstanceTemplate(body))
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create instance template"))
		logger.FromContext(ctx).Errorw("unable to create instance template", "err", err)
		return nil, CreateBoardTemplateError(Internal, "failed to create instance template", err)
	}

	boardTemplatesCreatedCounter.Add(ctx, 1)
	return instanceTemplateFrom(created), nil
}

// ReplaceInstanceTemplate replaces name, description and all columns of an instance template.
// Templates of users are reported as not found.
func (service *Service) ReplaceInstanceTemplate(ctx context.Context, id uuid.UUID, body InstanceTemplateRequest) (*BoardTemplateFull, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.replace.instance")
	defer span.End()

	if err := validateInstanceTemplate(body); err != nil {
		otel.RecordErrorSpan(span, err, new("invalid instance template"))
		return nil, err
	}

	if err := service.ensureInstanceTemplate(ctx, id); err != nil {
		otel.RecordErrorSpan(span, err, new("instance template not accessible"))
		return nil, err
	}

	replaced, err := service.database.ReplaceInstanceTemplate(ctx, id, toDatabaseInstanceTemplate(body))
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to replace instance template"))
		if errors.Is(err, sql.ErrNoRows) {
			return nil, CreateBoardTemplateError(NotFound, "no instance template found", err)
		}
		logger.FromContext(ctx).Errorw("unable to replace instance template", "template", id, "err", err)
		return nil, CreateBoardTemplateError(Internal, "failed to replace instance template", err)
	}

	return instanceTemplateFrom(replaced), nil
}

// DeleteInstanceTemplate deletes an instance template with its columns. Templates of users are reported as not found.
func (service *Service) DeleteInstanceTemplate(ctx context.Context, id uuid.UUID) error {
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.delete.instance")
	defer span.End()

	if err := service.ensureInstanceTemplate(ctx, id); err != nil {
		otel.RecordErrorSpan(span, err, new("instance template not accessible"))
		return err
	}

	if err := service.database.Delete(ctx, id); err != nil {
		otel.RecordErrorSpan(span, err, new("failed to delete instance template"))
		logger.FromContext(ctx).Errorw("unable to delete instance template", "template", id, "err", err)
		return CreateBoardTemplateError(Internal, "failed to delete instance template", err)
	}

	boardTemplatesDeletedCounter.Add(ctx, 1)
	return nil
}

// ensureInstanceTemplate returns a not found error unless the template exists and has no creator.
func (service *Service) ensureInstanceTemplate(ctx context.Context, id uuid.UUID) error {
	template, err := service.database.Get(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return CreateBoardTemplateError(NotFound, "no instance template found", err)
		}
		logger.FromContext(ctx).Errorw("unable to get instance template", "template", id, "err", err)
		return CreateBoardTemplateError(Internal, "failed to get instance template", err)
	}
	if template.Creator != nil {
		return CreateBoardTemplateError(NotFound, "no instance template found", sql.ErrNoRows)
	}
	return nil
}

func validateInstanceTemplate(body InstanceTemplateRequest) error {
	invalid := func(message string) error {
		return CreateBoardTemplateError(BadRequest, message, errors.New(message))
	}

	if strings.TrimSpace(body.Template.Name) == "" {
		return invalid("template name must not be empty")
	}
	if len(body.Columns) == 0 {
		return invalid("at least one column is required")
	}
	for _, column := range body.Columns {
		if column == nil {
			return invalid("columns must not be null")
		}
		if strings.TrimSpace(column.Name) == "" {
			return invalid("column name must not be empty")
		}
		if !isAllowedColor(column.Color) {
			return invalid("column color is not allowed")
		}
	}
	return nil
}

// isAllowedColor reuses the color validation applied when colors are decoded from requests.
func isAllowedColor(color common.Color) bool {
	raw, err := json.Marshal(string(color))
	if err != nil {
		return false
	}
	var decoded common.Color
	return decoded.UnmarshalJSON(raw) == nil
}

// toDatabaseInstanceTemplate maps the request; the column order is given by the position in the list.
func toDatabaseInstanceTemplate(body InstanceTemplateRequest) DatabaseInstanceTemplate {
	columns := make([]columntemplates.DatabaseColumnTemplateInsert, len(body.Columns))
	for i, column := range body.Columns {
		columns[i] = columntemplates.DatabaseColumnTemplateInsert{
			Name:        column.Name,
			Description: column.Description,
			Color:       column.Color,
			Visible:     column.Visible,
			Index:       new(i),
		}
	}
	return DatabaseInstanceTemplate{Name: body.Template.Name, Description: body.Template.Description, Columns: columns}
}

// instanceTemplateFrom maps an instance template; favourites are personal and never apply to instance templates.
func instanceTemplateFrom(template DatabaseBoardTemplateFull) *BoardTemplateFull {
	dto := new(BoardTemplateFull).From(template)
	dto.Template.Favourite = new(false)
	return dto
}

func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

type instanceTemplateAPI struct {
	service InstanceTemplateService
	audit   auditlog.Writer
}

// NewRecommendedTemplatesRouter serves the instance templates read-only (GET /) for every signed-in user.
func NewRecommendedTemplatesRouter(service InstanceTemplateService) chi.Router {
	api := &instanceTemplateAPI{service: service}
	router := chi.NewRouter()
	router.Get("/", api.list)
	return router
}

// AdminTemplatesOption configures optional dependencies of the admin templates router.
type AdminTemplatesOption func(*instanceTemplateAPI)

// WithAuditWriter records created, replaced and deleted instance templates in the audit log after the change
// (best effort). Template names and texts are never recorded.
func WithAuditWriter(writer auditlog.Writer) AdminTemplatesOption {
	return func(api *instanceTemplateAPI) {
		api.audit = writer
	}
}

// NewAdminTemplatesRouter serves create, list, replace and delete of instance templates. Authorization is added by the caller.
func NewAdminTemplatesRouter(service InstanceTemplateService, options ...AdminTemplatesOption) chi.Router {
	api := &instanceTemplateAPI{service: service}
	for _, option := range options {
		option(api)
	}
	router := chi.NewRouter()
	router.Get("/", api.list)
	router.Post("/", api.create)
	router.Route("/{id}", func(sub chi.Router) {
		sub.Use(BoardTemplateContext)
		sub.Put("/", api.replace)
		sub.Delete("/", api.delete)
	})
	return router
}

// list returns all instance templates
//
//	@Summary		Get recommended templates
//	@Description	Get all instance templates with their columns
//	@Tags			board templates
//	@Produce		json
//	@Success		200	{object}	[]BoardTemplateFull
//	@Failure		500	{object}	common.APIError
//	@Router			/templates/recommended [get]
func (api *instanceTemplateAPI) list(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.board_templates.api.get.recommended")
	defer span.End()

	templates, err := api.service.GetRecommended(ctx)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get instance templates"))
		common.Throw(w, r, MapBoardTemplateError(err))
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, templates)
}

// create stores a new instance template
//
//	@Summary		Create an instance template
//	@Description	Create an instance template with its columns
//	@Tags			admin
//	@Accept			json
//	@Param			template	body	InstanceTemplateRequest	true	"Instance template to create"
//	@Produce		json
//	@Success		201	{object}	BoardTemplateFull
//	@Failure		400	{object}	common.APIError
//	@Router			/admin/templates [post]
func (api *instanceTemplateAPI) create(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.board_templates.api.create.instance")
	defer span.End()

	var body InstanceTemplateRequest
	if err := render.Decode(r, &body); err != nil {
		otel.RecordErrorSpan(span, err, new("failed to decode body"))
		common.Throw(w, r, common.BadRequestError(err))
		return
	}

	created, err := api.service.CreateInstanceTemplate(ctx, body)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create instance template"))
		common.Throw(w, r, MapBoardTemplateError(err))
		return
	}

	if actor, ok := actingAdmin(r); ok && created.Template != nil {
		auditlog.WriteBestEffort(ctx, api.audit, auditlog.TemplateCreated(actor, created.Template.ID, len(created.ColumnTemplates)))
	}

	render.Status(r, http.StatusCreated)
	render.Respond(w, r, created)
}

// replace replaces an instance template completely, including its columns
//
//	@Summary		Replace an instance template
//	@Description	Replace name, description and all columns of an instance template
//	@Tags			admin
//	@Accept			json
//	@Param			id			path	string					true	"Id of the instance template"
//	@Param			template	body	InstanceTemplateRequest	true	"New content of the instance template"
//	@Produce		json
//	@Success		200	{object}	BoardTemplateFull
//	@Failure		400	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Router			/admin/templates/{id} [put]
func (api *instanceTemplateAPI) replace(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.board_templates.api.replace.instance")
	defer span.End()

	id := ctx.Value(identifiers.BoardTemplateIdentifier).(uuid.UUID)

	var body InstanceTemplateRequest
	if err := render.Decode(r, &body); err != nil {
		otel.RecordErrorSpan(span, err, new("failed to decode body"))
		common.Throw(w, r, common.BadRequestError(err))
		return
	}

	replaced, err := api.service.ReplaceInstanceTemplate(ctx, id, body)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to replace instance template"))
		common.Throw(w, r, MapBoardTemplateError(err))
		return
	}

	if actor, ok := actingAdmin(r); ok {
		auditlog.WriteBestEffort(ctx, api.audit, auditlog.TemplateUpdated(actor, id, len(replaced.ColumnTemplates)))
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, replaced)
}

// delete removes an instance template with its columns
//
//	@Summary		Delete an instance template
//	@Description	Delete an instance template with its columns
//	@Tags			admin
//	@Param			id	path	string	true	"Id of the instance template"
//	@Success		204
//	@Failure		400	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Router			/admin/templates/{id} [delete]
func (api *instanceTemplateAPI) delete(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.board_templates.api.delete.instance")
	defer span.End()

	id := ctx.Value(identifiers.BoardTemplateIdentifier).(uuid.UUID)
	columnCount := api.columnCountBeforeDeletion(ctx, id)

	if err := api.service.DeleteInstanceTemplate(ctx, id); err != nil {
		otel.RecordErrorSpan(span, err, new("failed to delete instance template"))
		common.Throw(w, r, MapBoardTemplateError(err))
		return
	}

	if actor, ok := actingAdmin(r); ok {
		auditlog.WriteBestEffort(ctx, api.audit, auditlog.TemplateDeleted(actor, id, columnCount))
	}

	w.WriteHeader(http.StatusNoContent)
}

// columnCountBeforeDeletion reads the number of columns of an instance template for the audit log. Without audit
// writer nothing is read; if the template cannot be read, 0 records the deletion without column count.
func (api *instanceTemplateAPI) columnCountBeforeDeletion(ctx context.Context, id uuid.UUID) int {
	if api.audit == nil {
		return 0
	}
	templates, err := api.service.GetRecommended(ctx)
	if err != nil {
		logger.FromContext(ctx).Warnw("unable to read the instance template before deleting it", "template", id, "err", err)
		return 0
	}
	for _, template := range templates {
		if template != nil && template.Template != nil && template.Template.ID == id {
			return len(template.ColumnTemplates)
		}
	}
	return 0
}

// actingAdmin returns the signed-in admin; changes without one are not recorded.
func actingAdmin(r *http.Request) (uuid.UUID, bool) {
	actor, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
	return actor, ok
}
