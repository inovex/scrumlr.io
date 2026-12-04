package boardtemplates

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"os"
	"sort"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/common"
	"scrumlr.io/server/initialize/testDbTemplates"
)

type DatabaseBoardTemplateTestSuite struct {
	suite.Suite
	db        *bun.DB
	users     map[string]TestUser
	templates map[string]DatabaseBoardTemplate
}

func TestDatabaseBoardTemplateTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseBoardTemplateTestSuite))
}

func (suite *DatabaseBoardTemplateTestSuite) SetupTest() {
	suite.db = testDbTemplates.NewBaseTestDB(
		suite.T(),
		false,
		testDbTemplates.AdditionalSeed{
			Name: "boardtemplates_database_test_data",
			Func: suite.seedData,
		},
	)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_Create() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	userId := suite.users["Santa"].id
	name := "My Template"
	description := "This is a description"

	dbTemplate, err := database.Create(context.Background(),
		DatabaseBoardTemplateInsert{Creator: userId, Name: &name, Description: &description},
	)

	assert.Nil(t, err)
	assert.Equal(t, &userId, dbTemplate.Creator)
	assert.Equal(t, name, *dbTemplate.Name)
	assert.Equal(t, description, *dbTemplate.Description)
	assert.False(t, *dbTemplate.Favourite)
	assert.NotNil(t, dbTemplate.CreatedAt)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_Update() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	templateId := suite.templates["Update"].ID
	userId := suite.users["Santa"].id
	name := "Update Template"
	description := "This description was updated"

	dbTemplate, err := database.Update(context.Background(), DatabaseBoardTemplateUpdate{ID: templateId, Name: &name, Description: &description, Favourite: new(true)})

	assert.Nil(t, err)
	assert.Equal(t, templateId, dbTemplate.ID)
	assert.Equal(t, &userId, dbTemplate.Creator)
	assert.Equal(t, name, *dbTemplate.Name)
	assert.Equal(t, description, *dbTemplate.Description)
	assert.NotNil(t, dbTemplate.CreatedAt)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_Delete() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	templateId := suite.templates["Delete"].ID

	err := database.Delete(context.Background(), templateId)

	assert.Nil(t, err)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_Delete_NoTemplate() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	templateId := uuid.New()

	err := database.Delete(context.Background(), templateId)

	assert.Nil(t, err)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_Get() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	templateId := suite.templates["Read1"].ID
	dbTemplate, err := database.Get(context.Background(), templateId)

	assert.Nil(t, err)
	assert.Equal(t, templateId, dbTemplate.ID)
	assert.Equal(t, suite.templates["Read1"].Creator, dbTemplate.Creator)
	assert.Equal(t, suite.templates["Read1"].Name, dbTemplate.Name)
	assert.Equal(t, suite.templates["Read1"].Description, dbTemplate.Description)
	assert.Equal(t, suite.templates["Read1"].Favourite, dbTemplate.Favourite)
	assert.NotNil(t, dbTemplate.CreatedAt)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_Get_NotFound() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	dbTemplate, err := database.Get(context.Background(), uuid.New())

	assert.NotNil(t, err)
	assert.Equal(t, sql.ErrNoRows, err)
	assert.Equal(t, DatabaseBoardTemplate{}, dbTemplate)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_GetAll() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	userId := suite.users["Stan"].id

	dbTemplates, err := database.GetAll(context.Background(), userId)

	assert.Nil(t, err)
	assert.Len(t, dbTemplates, 2)

	firstTemplate := checkDatabaseBoardTemplateInList(dbTemplates, suite.templates["Read1"].ID)
	assert.NotNil(t, firstTemplate)
	assert.Equal(t, suite.templates["Read1"].ID, firstTemplate.Template.ID)
	assert.Equal(t, &userId, firstTemplate.Template.Creator)
	assert.Equal(t, suite.templates["Read1"].Name, firstTemplate.Template.Name)
	assert.Equal(t, suite.templates["Read1"].Description, firstTemplate.Template.Description)
	assert.NotNil(t, firstTemplate.Template.CreatedAt)

	secondTemplate := checkDatabaseBoardTemplateInList(dbTemplates, suite.templates["Read2"].ID)
	assert.NotNil(t, secondTemplate)
	assert.Equal(t, suite.templates["Read2"].ID, secondTemplate.Template.ID)
	assert.Equal(t, &userId, secondTemplate.Template.Creator)
	assert.Equal(t, suite.templates["Read2"].Name, secondTemplate.Template.Name)
	assert.Equal(t, suite.templates["Read2"].Description, secondTemplate.Template.Description)
	assert.NotNil(t, secondTemplate.Template.CreatedAt)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_GetAll_NoTemplates() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	userId := suite.users["Bob"].id

	dbTemplates, err := database.GetAll(context.Background(), userId)

	assert.Nil(t, err)
	assert.Len(t, dbTemplates, 0)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_GetInstanceTemplates_ContainsSeededRecommendedTemplates() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	raw, err := os.ReadFile("../../../src/constants/recommendedTemplates.json")
	require.NoError(t, err)
	var recommended []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Columns     []struct {
			Name        string       `json:"name"`
			Description string       `json:"description"`
			Color       common.Color `json:"color"`
			Visible     bool         `json:"visible"`
		} `json:"columns"`
	}
	require.NoError(t, json.Unmarshal(raw, &recommended))

	templates, err := database.GetInstanceTemplates(context.Background())

	require.NoError(t, err)
	require.Len(t, templates, len(recommended))
	for _, expected := range recommended {
		var found *DatabaseBoardTemplateFull
		for i := range templates {
			if templates[i].Template.Name != nil && *templates[i].Template.Name == expected.Name {
				found = &templates[i]
			}
		}
		require.NotNil(t, found, expected.Name)
		assert.Nil(t, found.Template.Creator, expected.Name)
		assert.Equal(t, expected.Description, *found.Template.Description)
		columns := found.ColumnTemplates
		sort.Slice(columns, func(i, j int) bool { return columns[i].Index < columns[j].Index })
		require.Len(t, columns, len(expected.Columns), expected.Name)
		for i, column := range expected.Columns {
			assert.Equal(t, column.Name, columns[i].Name)
			assert.Equal(t, column.Description, columns[i].Description)
			assert.Equal(t, column.Color, columns[i].Color)
			assert.Equal(t, column.Visible, columns[i].Visible)
		}
	}
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_GetAll_ExcludesInstanceTemplates() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	templates, err := database.GetAll(context.Background(), suite.users["Stan"].id)

	require.NoError(t, err)
	for _, template := range templates {
		assert.NotNil(t, template.Template.Creator)
	}
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_CreateInstanceTemplate_HasNoCreator() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)

	created, err := database.CreateInstanceTemplate(context.Background(), DatabaseInstanceTemplate{
		Name:        "Instance",
		Description: "For everyone",
		Columns: []columntemplates.DatabaseColumnTemplateInsert{
			{Name: "First", Color: common.ColorGoalGreen, Visible: new(true), Index: new(0)},
			{Name: "Second", Color: common.ColorPlanningPink, Visible: new(false), Index: new(1)},
		},
	})

	require.NoError(t, err)
	assert.Nil(t, created.Template.Creator)
	assert.Len(t, created.ColumnTemplates, 2)
	stored, err := database.Get(context.Background(), created.Template.ID)
	require.NoError(t, err)
	assert.Nil(t, stored.Creator)
}

func (suite *DatabaseBoardTemplateTestSuite) Test_Database_ReplaceInstanceTemplate_RemovesOldColumns() {
	t := suite.T()
	database := NewBoardTemplateDatabase(suite.db)
	created, err := database.CreateInstanceTemplate(context.Background(), DatabaseInstanceTemplate{
		Name: "Before",
		Columns: []columntemplates.DatabaseColumnTemplateInsert{
			{Name: "Old 1", Color: common.ColorGoalGreen, Index: new(0)},
			{Name: "Old 2", Color: common.ColorGoalGreen, Index: new(1)},
		},
	})
	require.NoError(t, err)

	replaced, err := database.ReplaceInstanceTemplate(context.Background(), created.Template.ID, DatabaseInstanceTemplate{
		Name:    "After",
		Columns: []columntemplates.DatabaseColumnTemplateInsert{{Name: "New", Color: common.ColorPokerPurple, Index: new(0)}},
	})

	require.NoError(t, err)
	assert.Equal(t, "After", *replaced.Template.Name)
	require.Len(t, replaced.ColumnTemplates, 1)
	assert.Equal(t, "New", replaced.ColumnTemplates[0].Name)
	var remaining []columntemplates.DatabaseColumnTemplate
	require.NoError(t, suite.db.NewSelect().Model(&remaining).Where("board_template = ?", created.Template.ID).Scan(context.Background()))
	assert.Len(t, remaining, 1)
}

type TestUser struct {
	id          uuid.UUID
	name        string
	accountType common.AccountType
}

func (suite *DatabaseBoardTemplateTestSuite) seedData(db *bun.DB) {
	log.Println("Seeding boardtemplates database test data")

	// tests users
	suite.users = make(map[string]TestUser, 2)
	suite.users["Stan"] = TestUser{id: uuid.New(), name: "Stan", accountType: common.Google}
	suite.users["Santa"] = TestUser{id: uuid.New(), name: "Santa", accountType: common.Anonymous}
	suite.users["Bob"] = TestUser{id: uuid.New(), name: "Bob", accountType: common.Anonymous}

	// test board templates
	suite.templates = make(map[string]DatabaseBoardTemplate, 4)
	// test board template to update
	suite.templates["Update"] = DatabaseBoardTemplate{ID: uuid.New(), Creator: new(suite.users["Santa"].id), Name: new("UpdateTemplate"), Description: new("This is a description"), Favourite: new(false)}
	// test board template to delete
	suite.templates["Delete"] = DatabaseBoardTemplate{ID: uuid.New(), Creator: new(suite.users["Santa"].id), Name: new("DeleteTemplate"), Description: new("This is a description"), Favourite: new(true)}
	// test board templates to get
	suite.templates["Read1"] = DatabaseBoardTemplate{ID: uuid.New(), Creator: new(suite.users["Stan"].id), Name: new("Template1"), Description: new("This is a description"), Favourite: new(true)}
	suite.templates["Read2"] = DatabaseBoardTemplate{ID: uuid.New(), Creator: new(suite.users["Stan"].id), Name: new("Template2"), Description: new("This is a description"), Favourite: new(true)}

	for _, user := range suite.users {
		err := testDbTemplates.InsertUser(db, user.id, user.name, string(user.accountType), nil)
		if err != nil {
			log.Fatalf("Failed to insert test user %s", err)
		}
	}

	for _, template := range suite.templates {
		err := testDbTemplates.InsertBoardTemplate(db, template.ID, *template.Creator, *template.Name, *template.Description, *template.Favourite)
		if err != nil {
			log.Fatalf("Failed to insert test board templates %s", err)
		}
	}
}

func checkDatabaseBoardTemplateInList(list []DatabaseBoardTemplateFull, id uuid.UUID) *DatabaseBoardTemplateFull {
	for _, template := range list {
		if template.Template.ID == id {
			return &template
		}
	}
	return nil
}
