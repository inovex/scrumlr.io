package boardtemplates

import (
	"context"
	"database/sql"
	"errors"

	"uuid"

	"go.opentelemetry.io/otel/attribute"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
	"scrumlr.io/server/timeprovider"
)

type BoardTemplateDatabase interface {
	Create(ctx context.Context, board DatabaseBoardTemplateInsert) (DatabaseBoardTemplate, error)
	Get(ctx context.Context, id uuid.UUID) (DatabaseBoardTemplate, error)
	GetAll(ctx context.Context, user uuid.UUID) ([]DatabaseBoardTemplateFull, error)
	Update(ctx context.Context, board DatabaseBoardTemplateUpdate) (DatabaseBoardTemplate, error)
	Delete(ctx context.Context, templateId uuid.UUID) error
	GetInstanceTemplates(ctx context.Context) ([]DatabaseBoardTemplateFull, error)
	CreateInstanceTemplate(ctx context.Context, template DatabaseInstanceTemplate) (DatabaseBoardTemplateFull, error)
	ReplaceInstanceTemplate(ctx context.Context, id uuid.UUID, template DatabaseInstanceTemplate) (DatabaseBoardTemplateFull, error)
}

type Service struct {
	database              BoardTemplateDatabase
	columnTemplateService columntemplates.ColumnTemplateService
	clock                 timeprovider.TimeProvider
}

func NewBoardTemplateService(db BoardTemplateDatabase, columnTempalteService columntemplates.ColumnTemplateService, clockService timeprovider.TimeProvider) BoardTemplateService {
	service := new(Service)
	service.database = db
	service.columnTemplateService = columnTempalteService
	service.clock = clockService

	return service
}

func (service *Service) Create(ctx context.Context, body CreateBoardTemplateRequest) (*BoardTemplate, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.create")
	defer span.End()

	// map request on board object to insert into database
	board := DatabaseBoardTemplateInsert{
		Creator:     body.Creator,
		Name:        body.Name,
		Description: body.Description,
		Favourite:   body.Favourite,
	}

	span.SetAttributes(
		attribute.String("scrumlr.board_templates.service.create.user", board.Creator.String()),
		attribute.Int("scrumlr.board_templates.service.create.columns.count", len(body.Columns)),
	)

	// create the board template
	b, err := service.database.Create(ctx, board)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create board template"))
		log.Errorw("unable to create board template", "creator", body.Creator, "policy", "err", err)
		return nil, CreateBoardTemplateError(Internal, "failed to create board template", err)
	}

	for index, value := range body.Columns {
		column := columntemplates.ColumnTemplateRequest{BoardTemplate: b.ID, Name: value.Name, Description: value.Description, Color: value.Color, Visible: value.Visible, Index: &index, User: body.Creator}
		_, err := service.columnTemplateService.Create(ctx, column)
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to create column template"))
			return nil, err
		}
	}

	boardTemplatesCreatedCounter.Add(ctx, 1)
	return new(BoardTemplate).From(b), nil
}

func (service *Service) Get(ctx context.Context, id uuid.UUID, _ uuid.UUID) (*BoardTemplate, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.get")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.board_templates.service.get.board", id.String()),
	)

	boardTemplate, err := service.database.Get(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			otel.RecordErrorSpan(span, err, new("no board template found"))
			return nil, CreateBoardTemplateError(NotFound, "no board template found", err)
		}

		otel.RecordErrorSpan(span, err, new("failed to get board template"))
		log.Errorw("unable to get board template", "board", id, "err", err)
		return nil, CreateBoardTemplateError(Internal, "failed to get board template", err)
	}

	return new(BoardTemplate).From(boardTemplate), err
}

func (service *Service) GetAll(ctx context.Context, user uuid.UUID) ([]*BoardTemplateFull, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.get.all")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.board_templates.service.get.all.user", user.String()),
	)

	templates, err := service.database.GetAll(ctx, user)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get board templates"))
		log.Errorw("unable to list board templates", "user", user, "err", err)
		return nil, CreateBoardTemplateError(Internal, "failed to get board templates", err)
	}

	var templatesDto []*BoardTemplateFull
	for _, template := range templates {
		templatesDto = append(templatesDto, new(BoardTemplateFull).From(template))
	}

	return templatesDto, err
}

func (service *Service) Update(ctx context.Context, body BoardTemplateUpdateRequest) (*BoardTemplate, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.update")
	defer span.End()

	// parse req update to db update
	updateBoard := DatabaseBoardTemplateUpdate{
		ID:          body.ID,
		Name:        body.Name,
		Description: body.Description,
		Favourite:   body.Favourite,
		ModifiedAt:  service.clock.Now(),
	}

	span.SetAttributes(
		attribute.String("scrumlr.board_templates.service.update.board", body.ID.String()),
	)

	updatedTemplate, err := service.database.Update(ctx, updateBoard)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to update board template"))
		log.Errorw("unable to update board template", "board", body.ID, "err", err)
		return nil, CreateBoardTemplateError(Internal, "failed to update board template", err)
	}

	return new(BoardTemplate).From(updatedTemplate), err
}

func (service *Service) Delete(ctx context.Context, templateId uuid.UUID, _ uuid.UUID) error {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.board_templates.service.delete")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.board_templates.service.delete.board", templateId.String()),
	)

	err := service.database.Delete(ctx, templateId)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to delete board template"))
		log.Errorw("unable to delete board template", "board", templateId, "err", err)
		return CreateBoardTemplateError(Internal, "failed to delete board template", err)
	}

	boardTemplatesDeletedCounter.Add(ctx, 1)
	return err
}
