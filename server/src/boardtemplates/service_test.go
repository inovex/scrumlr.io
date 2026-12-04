package boardtemplates

import (
	"context"
	"errors"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/timeprovider"
)

func TestCreateBoardTemplate(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()
	name := "Template"
	description := "This is a description"
	firstColumnName := "Column 1"
	firstColumnDescription := "This is Column 1"
	firstColumnIndex := 0
	visible := true

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockBoardTemplateDatabase.EXPECT().Create(mock.Anything, DatabaseBoardTemplateInsert{
		Creator:     userId,
		Name:        &name,
		Description: &description,
	}).
		Return(DatabaseBoardTemplate{
			ID:          boardId,
			Creator:     &userId,
			Name:        &name,
			Description: &description,
		}, nil)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)
	mockColumnTemplateService.EXPECT().Create(mock.Anything,
		columntemplates.ColumnTemplateRequest{
			BoardTemplate: boardId,
			User:          userId,
			Name:          firstColumnName,
			Description:   firstColumnDescription,
			Visible:       &visible,
			Index:         &firstColumnIndex,
		},
	).Return(&columntemplates.ColumnTemplate{
		BoardTemplate: boardId,
		Name:          firstColumnName,
		Description:   firstColumnDescription,
		Visible:       visible,
		Index:         firstColumnIndex,
	}, nil)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	board, err := boardTemplateService.Create(context.Background(), CreateBoardTemplateRequest{
		Creator:     userId,
		Name:        &name,
		Description: &description,
		Columns: []*columntemplates.ColumnTemplateRequest{
			{
				Name:        firstColumnName,
				Description: firstColumnDescription,
				Visible:     &visible,
			},
		},
	})

	assert.Nil(t, err)
	assert.NotNil(t, board)

	assert.Equal(t, boardId, board.ID)
	assert.Equal(t, &userId, board.Creator)
	assert.Equal(t, &name, board.Name)
	assert.Equal(t, &description, board.Description)
}

func TestCreateBoardTemplate_DatabaseError(t *testing.T) {
	dbError := errors.New("Database error")
	userId := uuid.New()
	name := "Template"
	description := "This is a description"
	firstColumnName := "Column 1"
	secondColumnName := "column 2"
	firstColumnDescription := "This is Column 1"
	secondColumnDescription := "This is Column 2"
	visible := true

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockBoardTemplateDatabase.EXPECT().Create(mock.Anything, DatabaseBoardTemplateInsert{
		Creator:     userId,
		Name:        &name,
		Description: &description,
	}).
		Return(DatabaseBoardTemplate{}, dbError)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	board, err := boardTemplateService.Create(context.Background(), CreateBoardTemplateRequest{
		Creator:     userId,
		Name:        &name,
		Description: &description,
		Columns: []*columntemplates.ColumnTemplateRequest{
			{
				Name:        firstColumnName,
				Description: firstColumnDescription,
				Visible:     &visible,
				Index:       new(0),
			},
			{
				Name:        secondColumnName,
				Description: secondColumnDescription,
				Visible:     &visible,
				Index:       new(1),
			},
		},
	})

	assert.Nil(t, board)
	assert.NotNil(t, err)
	assert.ErrorIs(t, err, dbError)
}

func TestGetBoardTemplate(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()
	name := "Template"
	description := "This is a description"

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockBoardTemplateDatabase.EXPECT().Get(mock.Anything, boardId).
		Return(DatabaseBoardTemplate{
			ID:          boardId,
			Creator:     &userId,
			Name:        &name,
			Description: &description,
		}, nil)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	board, err := boardTemplateService.Get(context.Background(), boardId, userId)

	assert.Nil(t, err)
	assert.NotNil(t, board)

	assert.Equal(t, boardId, board.ID)
	assert.Equal(t, &userId, board.Creator)
	assert.Equal(t, &name, board.Name)
	assert.Equal(t, &description, board.Description)
}

func TestGetBoardTemplate_DatabaseError(t *testing.T) {
	dbError := errors.New("Database error")
	id := uuid.New()

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockBoardTemplateDatabase.EXPECT().Get(mock.Anything, id).
		Return(DatabaseBoardTemplate{}, dbError)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	board, err := boardTemplateService.Get(context.Background(), id, uuid.New())

	assert.Nil(t, board)
	assert.NotNil(t, err)
	assert.ErrorIs(t, err, dbError)
}

func TestGetAllBoardTemplate(t *testing.T) {
	userId := uuid.New()
	firstBoardId := uuid.New()
	secondBoardId := uuid.New()
	firstBoardName := "Board 1"
	secondBoardName := "Board 2"
	firstColumnId := uuid.New()
	secondColumnId := uuid.New()
	firstColumnName := "Column 1"
	secondColumnName := "Column 2"

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockBoardTemplateDatabase.EXPECT().GetAll(mock.Anything, userId).
		Return([]DatabaseBoardTemplateFull{
			{
				Template: DatabaseBoardTemplate{
					ID:      firstBoardId,
					Creator: &userId,
					Name:    &firstBoardName,
				},
				ColumnTemplates: []columntemplates.DatabaseColumnTemplate{
					{
						ID:   firstColumnId,
						Name: firstColumnName,
					},
				},
			},
			{
				Template: DatabaseBoardTemplate{
					ID:      secondBoardId,
					Creator: &userId,
					Name:    &secondBoardName,
				},
				ColumnTemplates: []columntemplates.DatabaseColumnTemplate{
					{
						ID:   secondColumnId,
						Name: secondColumnName,
					},
				},
			},
		}, nil)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	boards, err := boardTemplateService.GetAll(context.Background(), userId)

	assert.Nil(t, err)
	assert.NotNil(t, boards)
	assert.Len(t, boards, 2)

	assert.Equal(t, firstBoardId, boards[0].Template.ID)
	assert.Equal(t, &firstBoardName, boards[0].Template.Name)
	assert.Equal(t, &userId, boards[0].Template.Creator)
	assert.Len(t, boards[0].ColumnTemplates, 1)
	assert.Equal(t, firstColumnId, boards[0].ColumnTemplates[0].ID)
	assert.Equal(t, firstColumnName, boards[0].ColumnTemplates[0].Name)

	assert.Equal(t, secondBoardId, boards[1].Template.ID)
	assert.Equal(t, &secondBoardName, boards[1].Template.Name)
	assert.Equal(t, &userId, boards[1].Template.Creator)
	assert.Len(t, boards[1].ColumnTemplates, 1)
	assert.Equal(t, secondColumnId, boards[1].ColumnTemplates[0].ID)
	assert.Equal(t, secondColumnName, boards[1].ColumnTemplates[0].Name)
}

func TestGetAllBoardTemplate_DatabaseError(t *testing.T) {
	dbError := errors.New("Database error")
	userId := uuid.New()

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockBoardTemplateDatabase.EXPECT().GetAll(mock.Anything, userId).
		Return([]DatabaseBoardTemplateFull{}, dbError)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	board, err := boardTemplateService.GetAll(context.Background(), userId)

	assert.Nil(t, board)
	assert.NotNil(t, err)
	assert.ErrorIs(t, err, dbError)
}

func TestUpdateBoardTemplate(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()
	name := "Template"
	description := "This is a description"
	fixedTime := time.Date(2026, time.August, 25, 12, 0, 0, 0, time.UTC)

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockClock.EXPECT().Now().Return(fixedTime)
	mockBoardTemplateDatabase.EXPECT().Get(mock.Anything, boardId).
		Return(DatabaseBoardTemplate{ID: boardId, Creator: &userId}, nil)
	mockBoardTemplateDatabase.EXPECT().Update(mock.Anything, DatabaseBoardTemplateUpdate{
		ID:          boardId,
		Name:        &name,
		Description: &description,
		ModifiedAt:  fixedTime,
	}).
		Return(DatabaseBoardTemplate{
			ID:          boardId,
			Creator:     &userId,
			Name:        &name,
			Description: &description,
			ModifiedAt:  fixedTime,
		}, nil)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	board, err := boardTemplateService.Update(context.Background(), BoardTemplateUpdateRequest{
		ID:          boardId,
		User:        userId,
		Name:        &name,
		Description: &description,
	})

	assert.Nil(t, err)
	assert.NotNil(t, board)
}

func TestUpdateBoardTemplate_DatabaseError(t *testing.T) {
	dbError := errors.New("Database error")
	boardId := uuid.New()
	userId := uuid.New()
	name := "Template"
	description := "This is a description"
	fixedTime := time.Date(2026, time.August, 25, 12, 0, 0, 0, time.UTC)

	mockClock := timeprovider.NewMockTimeProvider(t)
	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)

	mockClock.EXPECT().Now().Return(fixedTime)
	mockBoardTemplateDatabase.EXPECT().Get(mock.Anything, boardId).
		Return(DatabaseBoardTemplate{ID: boardId, Creator: &userId}, nil)
	mockBoardTemplateDatabase.EXPECT().Update(mock.Anything, DatabaseBoardTemplateUpdate{
		ID:          boardId,
		Name:        &name,
		Description: &description,
		ModifiedAt:  fixedTime,
	}).
		Return(DatabaseBoardTemplate{}, dbError)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	board, err := boardTemplateService.Update(context.Background(), BoardTemplateUpdateRequest{
		ID:          boardId,
		User:        userId,
		Name:        &name,
		Description: &description,
	})

	assert.Nil(t, board)
	assert.NotNil(t, err)
	assert.ErrorIs(t, err, dbError)
}

func TestDeleteBoardTemplate(t *testing.T) {
	id := uuid.New()
	userId := uuid.New()

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockBoardTemplateDatabase.EXPECT().Get(mock.Anything, id).
		Return(DatabaseBoardTemplate{ID: id, Creator: &userId}, nil)
	mockBoardTemplateDatabase.EXPECT().Delete(mock.Anything, id).Return(nil)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	err := boardTemplateService.Delete(context.Background(), id, userId)

	assert.Nil(t, err)
}

func TestDeleteBoardTemplate_DatabaseError(t *testing.T) {
	dbError := errors.New("Database error")
	id := uuid.New()
	userId := uuid.New()

	mockBoardTemplateDatabase := NewMockBoardTemplateDatabase(t)
	mockClock := timeprovider.NewMockTimeProvider(t)

	mockBoardTemplateDatabase.EXPECT().Get(mock.Anything, id).
		Return(DatabaseBoardTemplate{ID: id, Creator: &userId}, nil)
	mockBoardTemplateDatabase.EXPECT().Delete(mock.Anything, id).Return(dbError)

	mockColumnTemplateService := columntemplates.NewMockColumnTemplateService(t)

	boardTemplateService := NewBoardTemplateService(mockBoardTemplateDatabase, mockColumnTemplateService, mockClock)

	err := boardTemplateService.Delete(context.Background(), id, userId)

	assert.NotNil(t, err)
	assert.ErrorIs(t, err, dbError)
}
