package boardtemplates

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/common"
)

func instanceTemplate(id uuid.UUID, name string, createdAt time.Time, columns ...columntemplates.DatabaseColumnTemplate) DatabaseBoardTemplateFull {
	return DatabaseBoardTemplateFull{
		Template:        DatabaseBoardTemplate{ID: id, Creator: nil, Name: new(name), Description: new(name + ".description"), Favourite: new(false), CreatedAt: createdAt},
		ColumnTemplates: columns,
	}
}

func validInstanceTemplateRequest() InstanceTemplateRequest {
	return InstanceTemplateRequest{
		Template: InstanceTemplateDetails{Name: "Team health check", Description: "How are we doing?"},
		Columns: []*columntemplates.ColumnTemplateRequest{
			{Name: "Good", Description: "What works", Color: common.ColorGoalGreen, Visible: new(true)},
			{Name: "Bad", Description: "What hurts", Color: common.ColorPlanningPink, Visible: new(true)},
			{Name: "Actions", Description: "What we do next", Color: common.ColorBacklogBlue, Visible: new(false)},
		},
	}
}

func expectedDatabaseInstanceTemplate(req InstanceTemplateRequest) DatabaseInstanceTemplate {
	columns := make([]columntemplates.DatabaseColumnTemplateInsert, len(req.Columns))
	for i, c := range req.Columns {
		columns[i] = columntemplates.DatabaseColumnTemplateInsert{Name: c.Name, Description: c.Description, Color: c.Color, Visible: c.Visible, Index: new(i)}
	}
	return DatabaseInstanceTemplate{Name: req.Template.Name, Description: req.Template.Description, Columns: columns}
}

func TestGetRecommended_ReturnsInstanceTemplatesWithColumnsAndNoCreator(t *testing.T) {
	id := uuid.New()
	column := columntemplates.DatabaseColumnTemplate{ID: uuid.New(), BoardTemplate: id, Name: "template.lean_coffee.column.lean_coffee.name", Color: common.ColorBacklogBlue, Visible: true, Index: 0}
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().GetInstanceTemplates(mock.Anything).Return([]DatabaseBoardTemplateFull{
		instanceTemplate(id, "template.lean_coffee.name", time.Unix(100, 0), column),
	}, nil)

	templates, err := NewInstanceTemplateService(db).GetRecommended(context.Background())

	require.NoError(t, err)
	require.Len(t, templates, 1)
	assert.Equal(t, id, templates[0].Template.ID)
	assert.Nil(t, templates[0].Template.Creator)
	assert.Equal(t, "template.lean_coffee.name", *templates[0].Template.Name)
	require.Len(t, templates[0].ColumnTemplates, 1)
	assert.Equal(t, column.ID, templates[0].ColumnTemplates[0].ID)
	assert.Equal(t, column.Name, templates[0].ColumnTemplates[0].Name)
}

func TestGetRecommended_SortedByCreationTimeThenName(t *testing.T) {
	early := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	late := early.Add(time.Hour)
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().GetInstanceTemplates(mock.Anything).Return([]DatabaseBoardTemplateFull{
		instanceTemplate(uuid.New(), "c-late", late),
		instanceTemplate(uuid.New(), "b-early", early),
		instanceTemplate(uuid.New(), "a-early", early),
	}, nil)

	templates, err := NewInstanceTemplateService(db).GetRecommended(context.Background())

	require.NoError(t, err)
	require.Len(t, templates, 3)
	assert.Equal(t, []string{"a-early", "b-early", "c-late"}, []string{*templates[0].Template.Name, *templates[1].Template.Name, *templates[2].Template.Name})
}

func TestGetRecommended_FavouriteIsAlwaysFalse(t *testing.T) {
	favourite := instanceTemplate(uuid.New(), "marked", time.Unix(1, 0))
	favourite.Template.Favourite = new(true)
	unset := instanceTemplate(uuid.New(), "unset", time.Unix(2, 0))
	unset.Template.Favourite = nil
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().GetInstanceTemplates(mock.Anything).Return([]DatabaseBoardTemplateFull{favourite, unset}, nil)

	templates, err := NewInstanceTemplateService(db).GetRecommended(context.Background())

	require.NoError(t, err)
	for _, template := range templates {
		require.NotNil(t, template.Template.Favourite, *template.Template.Name)
		assert.False(t, *template.Template.Favourite, *template.Template.Name)
	}
}

func TestGetRecommended_NoInstanceTemplates_ReturnsEmptyList(t *testing.T) {
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().GetInstanceTemplates(mock.Anything).Return(nil, nil)

	templates, err := NewInstanceTemplateService(db).GetRecommended(context.Background())

	require.NoError(t, err)
	assert.NotNil(t, templates, "an empty list must render as [] and not null")
	assert.Empty(t, templates)
}

func TestGetRecommended_DatabaseError_IsInternalError(t *testing.T) {
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().GetInstanceTemplates(mock.Anything).Return(nil, errors.New("connection lost"))

	_, err := NewInstanceTemplateService(db).GetRecommended(context.Background())

	assert.Equal(t, common.InternalServerError, MapBoardTemplateError(err))
}

func TestCreateInstanceTemplate_HasNoCreatorAndKeepsColumnOrder(t *testing.T) {
	req := validInstanceTemplateRequest()
	id := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().CreateInstanceTemplate(mock.Anything, expectedDatabaseInstanceTemplate(req)).Return(
		instanceTemplate(id, req.Template.Name, time.Unix(1, 0),
			columntemplates.DatabaseColumnTemplate{ID: uuid.New(), BoardTemplate: id, Name: "Good", Color: common.ColorGoalGreen, Index: 0},
			columntemplates.DatabaseColumnTemplate{ID: uuid.New(), BoardTemplate: id, Name: "Bad", Color: common.ColorPlanningPink, Index: 1},
			columntemplates.DatabaseColumnTemplate{ID: uuid.New(), BoardTemplate: id, Name: "Actions", Color: common.ColorBacklogBlue, Index: 2},
		), nil)

	created, err := NewInstanceTemplateService(db).CreateInstanceTemplate(context.Background(), req)

	require.NoError(t, err)
	assert.Equal(t, id, created.Template.ID)
	assert.Nil(t, created.Template.Creator)
	require.NotNil(t, created.Template.Favourite)
	assert.False(t, *created.Template.Favourite)
	assert.Len(t, created.ColumnTemplates, 3)
}

func TestCreateInstanceTemplate_DatabaseError_IsInternalError(t *testing.T) {
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().CreateInstanceTemplate(mock.Anything, mock.Anything).Return(DatabaseBoardTemplateFull{}, errors.New("connection lost"))

	_, err := NewInstanceTemplateService(db).CreateInstanceTemplate(context.Background(), validInstanceTemplateRequest())

	assert.Equal(t, common.InternalServerError, MapBoardTemplateError(err))
}

func invalidInstanceTemplateRequests() map[string]InstanceTemplateRequest {
	emptyName := validInstanceTemplateRequest()
	emptyName.Template.Name = ""
	blankName := validInstanceTemplateRequest()
	blankName.Template.Name = "   "
	noColumns := validInstanceTemplateRequest()
	noColumns.Columns = []*columntemplates.ColumnTemplateRequest{}
	nilColumns := validInstanceTemplateRequest()
	nilColumns.Columns = nil
	nilColumn := validInstanceTemplateRequest()
	nilColumn.Columns = append(nilColumn.Columns, nil)
	unnamedColumn := validInstanceTemplateRequest()
	unnamedColumn.Columns[1].Name = ""
	missingColor := validInstanceTemplateRequest()
	missingColor.Columns[0].Color = ""
	unknownColor := validInstanceTemplateRequest()
	unknownColor.Columns[2].Color = common.Color("rainbow")

	return map[string]InstanceTemplateRequest{
		"empty template name":     emptyName,
		"blank template name":     blankName,
		"empty column list":       noColumns,
		"missing column list":     nilColumns,
		"null column entry":       nilColumn,
		"column without name":     unnamedColumn,
		"column without color":    missingColor,
		"column with other color": unknownColor,
	}
}

func TestCreateInstanceTemplate_InvalidRequest_IsBadRequestAndNothingIsStored(t *testing.T) {
	for name, req := range invalidInstanceTemplateRequests() {
		t.Run(name, func(t *testing.T) {
			db := NewMockBoardTemplateDatabase(t)

			created, err := NewInstanceTemplateService(db).CreateInstanceTemplate(context.Background(), req)

			assert.Nil(t, created)
			assert.Equal(t, http.StatusBadRequest, statusOf(MapBoardTemplateError(err)))
		})
	}
}

func TestReplaceInstanceTemplate_ReplacesTemplateAndAllColumns(t *testing.T) {
	id := uuid.New()
	req := validInstanceTemplateRequest()
	req.Columns = req.Columns[:1]
	newColumn := columntemplates.DatabaseColumnTemplate{ID: uuid.New(), BoardTemplate: id, Name: "Good", Color: common.ColorGoalGreen, Index: 0}
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseBoardTemplate{ID: id, Creator: nil, Name: new("template.mood.name")}, nil).Maybe()
	db.EXPECT().ReplaceInstanceTemplate(mock.Anything, id, expectedDatabaseInstanceTemplate(req)).
		Return(instanceTemplate(id, req.Template.Name, time.Unix(1, 0), newColumn), nil)

	replaced, err := NewInstanceTemplateService(db).ReplaceInstanceTemplate(context.Background(), id, req)

	require.NoError(t, err)
	assert.Equal(t, id, replaced.Template.ID)
	assert.Equal(t, req.Template.Name, *replaced.Template.Name)
	assert.Nil(t, replaced.Template.Creator)
	require.Len(t, replaced.ColumnTemplates, 1, "old columns must be gone after a replacement")
	assert.Equal(t, newColumn.ID, replaced.ColumnTemplates[0].ID)
}

func TestReplaceInstanceTemplate_TemplateOfUser_IsNotFoundAndUnchanged(t *testing.T) {
	id := uuid.New()
	owner := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseBoardTemplate{ID: id, Creator: &owner, Name: new("My template")}, nil)

	replaced, err := NewInstanceTemplateService(db).ReplaceInstanceTemplate(context.Background(), id, validInstanceTemplateRequest())

	assert.Nil(t, replaced)
	assert.Equal(t, common.NotFoundError, MapBoardTemplateError(err))
}

func TestReplaceInstanceTemplate_UnknownTemplate_IsNotFound(t *testing.T) {
	id := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseBoardTemplate{}, sql.ErrNoRows)

	replaced, err := NewInstanceTemplateService(db).ReplaceInstanceTemplate(context.Background(), id, validInstanceTemplateRequest())

	assert.Nil(t, replaced)
	assert.Equal(t, common.NotFoundError, MapBoardTemplateError(err))
}

func TestReplaceInstanceTemplate_InvalidRequest_IsBadRequestAndNothingIsStored(t *testing.T) {
	id := uuid.New()
	for name, req := range invalidInstanceTemplateRequests() {
		t.Run(name, func(t *testing.T) {
			db := NewMockBoardTemplateDatabase(t)
			db.EXPECT().Get(mock.Anything, id).Return(DatabaseBoardTemplate{ID: id, Creator: nil}, nil).Maybe()

			replaced, err := NewInstanceTemplateService(db).ReplaceInstanceTemplate(context.Background(), id, req)

			assert.Nil(t, replaced)
			assert.Equal(t, http.StatusBadRequest, statusOf(MapBoardTemplateError(err)))
		})
	}
}

func TestDeleteInstanceTemplate_DeletesInstanceTemplate(t *testing.T) {
	id := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseBoardTemplate{ID: id, Creator: nil}, nil)
	db.EXPECT().Delete(mock.Anything, id).Return(nil)

	err := NewInstanceTemplateService(db).DeleteInstanceTemplate(context.Background(), id)

	assert.NoError(t, err)
}

func TestDeleteInstanceTemplate_TemplateOfUser_IsNotFoundAndKept(t *testing.T) {
	id := uuid.New()
	owner := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseBoardTemplate{ID: id, Creator: &owner}, nil)

	err := NewInstanceTemplateService(db).DeleteInstanceTemplate(context.Background(), id)

	assert.Equal(t, common.NotFoundError, MapBoardTemplateError(err))
}

func TestDeleteInstanceTemplate_UnknownTemplate_IsNotFound(t *testing.T) {
	id := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseBoardTemplate{}, sql.ErrNoRows)

	err := NewInstanceTemplateService(db).DeleteInstanceTemplate(context.Background(), id)

	assert.Equal(t, common.NotFoundError, MapBoardTemplateError(err))
}

func TestDeleteInstanceTemplate_DatabaseError_IsInternalError(t *testing.T) {
	id := uuid.New()
	db := NewMockBoardTemplateDatabase(t)
	db.EXPECT().Get(mock.Anything, id).Return(DatabaseBoardTemplate{ID: id, Creator: nil}, nil)
	db.EXPECT().Delete(mock.Anything, id).Return(errors.New("connection lost"))

	err := NewInstanceTemplateService(db).DeleteInstanceTemplate(context.Background(), id)

	assert.Equal(t, common.InternalServerError, MapBoardTemplateError(err))
}

func statusOf(err error) int {
	var apiErr *common.APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}
