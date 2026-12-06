package boards

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/stretchr/testify/mock"
	"log"
	"net/http"
	"scrumlr.io/server/contentkeys"
	"testing"
	"time"

	"scrumlr.io/server/cache"
	"scrumlr.io/server/encoder"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/role"
	"scrumlr.io/server/sessionrequests"
	"scrumlr.io/server/users"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"github.com/testcontainers/testcontainers-go/modules/nats"
	"github.com/uptrace/bun"
	"scrumlr.io/server/columns"
	"scrumlr.io/server/common"
	"scrumlr.io/server/initialize"
	"scrumlr.io/server/initialize/testDbTemplates"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/reactions"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/technical_helper"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/votings"
)

type testSession struct {
	board uuid.UUID
	user  uuid.UUID
}

type testColumn struct {
	id      uuid.UUID
	board   uuid.UUID
	name    string
	visible bool
	index   int
}

type BoardServiceIntegrationTestSuite struct {
	suite.Suite
	natsContainer        *nats.NATSContainer
	natsConnectionString string
	broker               *realtime.Broker
	service              BoardService

	// Additional test-specific data
	users    map[string]testDbTemplates.TestUser
	boards   map[string]Board
	columns  map[string]testColumn
	sessions map[string]testSession
}

func TestBoardServiceIntegrationTestSuite(t *testing.T) {
	suite.Run(t, new(BoardServiceIntegrationTestSuite))
}

func (suite *BoardServiceIntegrationTestSuite) SetupSuite() {
	natsContainer, connectionString := initialize.StartTestNats()

	suite.natsContainer = natsContainer
	suite.natsConnectionString = connectionString
	suite.initTestData()
}

func (suite *BoardServiceIntegrationTestSuite) TearDownSuite() {
	initialize.StopTestNats(suite.natsContainer)
}

func (suite *BoardServiceIntegrationTestSuite) SetupTest() {
	db := testDbTemplates.NewBaseTestDB(
		suite.T(),
		false,
		testDbTemplates.AdditionalSeed{
			Name: "boards_test",
			Func: suite.seedBoardsTestData,
		},
	)

	broker, err := realtime.NewNats(suite.natsConnectionString)
	require.NoError(suite.T(), err, "Failed to connect to nats server")
	suite.broker = broker

	clock := timeprovider.NewClock()
	passwordEncoder, _ := encoder.NewDelegatingPasswordEncoder("sha512", encoder.WithPasswordEncoder("sha512", encoder.NewSha512Encoder()))
	reactionDatabase := reactions.NewReactionsDatabase(db)
	reactionService := reactions.NewReactionService(reactionDatabase, broker)
	votingDatabase := votings.NewVotingDatabase(db)
	votingService := votings.NewVotingService(votingDatabase, broker)

	ch, err := cache.NewNats(suite.natsConnectionString, "scrumlr-test-boards")
	require.NoError(suite.T(), err, "Failed to connect to nats cache")

	database := NewBoardDatabase(db, clock)
	boardLastModifiedUpdater := NewLastModifiedUpdater(database, clock)
	noteCipher := notes.NewMockNoteTextCipher(suite.T())
	noteCipher.EXPECT().Mode().Return(contentkeys.ModeOff).Maybe()
	noteDatabase := notes.NewNotesDatabase(db, noteCipher)
	noteService := notes.NewNotesService(noteDatabase, broker, ch, boardLastModifiedUpdater)
	columnDatabase := columns.NewColumnsDatabase(db)
	columnService := columns.NewColumnService(columnDatabase, broker, noteService, boardLastModifiedUpdater)
	sessionDatabase := sessions.NewSessionDatabase(db)
	sessionService := sessions.NewSessionService(sessionDatabase, broker, columnService, noteService)
	sessionRequestDatabase := sessionrequests.NewSessionRequestDatabase(db)
	sessionRequestService := sessionrequests.NewSessionRequestService(sessionRequestDatabase, broker, sessionService)
	userDatabase := users.NewUserDatabase(db)
	userService := users.NewUserService(userDatabase, broker, sessionService, noteService)
	keyForgetter := NewMockBoardKeyForgetter(suite.T())
	keyForgetter.EXPECT().ForgetBoard(mock.Anything).Maybe()
	suite.service = NewBoardService(database, broker, sessionService, sessionRequestService, columnService, noteService, reactionService, votingService, userService, clock, passwordEncoder, newStaticSettings(instancesettings.Defaults()), keyForgetter)
}

func (suite *BoardServiceIntegrationTestSuite) initTestData() {
	suite.users = map[string]testDbTemplates.TestUser{
		"Stan":  {Name: "Stan", ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567001"), AccountType: common.Google},
		"Santa": {Name: "Santa", ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567002"), AccountType: common.Anonymous},
	}

	suite.boards = map[string]Board{
		"Read1":                    {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567101"), Name: new("Read1"), Description: new("This is a board"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"Read2":                    {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567102"), Name: new("Read2"), Description: new("This is also a board"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"OverviewParticipant":      {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef123456710c"), Name: new("OverviewParticipant"), Description: new("Board with hidden participant column"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"OverviewVisibleOnly":      {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef123456710d"), Name: new("OverviewVisibleOnly"), Description: new("Board with only visible columns"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"Timer":                    {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567103"), Name: new("TimerUpdate"), Description: new("This is a board to update the timer"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"Update":                   {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567104"), Name: new("Update"), Description: new("This is a board to update"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"UpdatePublicToPassphrase": {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567105"), Name: new("UpdateToPassphrase"), Description: new("This is a board to update"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"UpdatePublicToInvite":     {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567106"), Name: new("UpdateToInvite"), Description: new("This is a board to update"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"UpdatePassphraseToPublic": {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567107"), Name: new("UpdateToPublic"), Description: new("This is a board to update"), Passphrase: new("SuperStrongPassword"), Salt: new("SaltForPassphrase"), AccessPolicy: ByPassphrase, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"UpdatePassphraseToInvite": {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567108"), Name: new("UpdateToInvite"), Description: new("This is a board to update"), Passphrase: new("SuperStrongPassword"), Salt: new("SaltForPassphrase"), AccessPolicy: ByPassphrase, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"UpdateInviteToPublic":     {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef1234567109"), Name: new("UpdateToPublic"), Description: new("This is a board to update"), AccessPolicy: ByInvite, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"UpdateInviteToPassphrase": {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef123456710a"), Name: new("UpdateToPassphrase"), Description: new("This is a board to update"), AccessPolicy: ByInvite, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
		"Delete":                   {ID: uuid.MustParse("b1c2d3e4-f5a6-7890-abcd-ef123456710b"), Name: new("DeleteBoard"), Description: new("This is a board to delete"), AccessPolicy: Public, ShowAuthors: true, ShowNotesOfOtherUsers: true, ShowNoteReactions: true, AllowStacking: true, IsLocked: false},
	}

	suite.sessions = map[string]testSession{
		"Read1":               {board: suite.boards["Read1"].ID, user: suite.users["Stan"].ID},
		"Read2":               {board: suite.boards["Read2"].ID, user: suite.users["Stan"].ID},
		"OverviewParticipant": {board: suite.boards["OverviewParticipant"].ID, user: suite.users["Santa"].ID},
		"OverviewVisibleOnly": {board: suite.boards["OverviewVisibleOnly"].ID, user: suite.users["Santa"].ID},
	}

	suite.columns = map[string]testColumn{
		"OverviewParticipantVisible": {id: uuid.MustParse("d1e2f3a4-b5c6-7890-abcd-ef1234567101"), board: suite.boards["OverviewParticipant"].ID, name: "Visible Column", visible: true, index: 0},
		"OverviewParticipantHidden":  {id: uuid.MustParse("d1e2f3a4-b5c6-7890-abcd-ef1234567102"), board: suite.boards["OverviewParticipant"].ID, name: "Hidden Column", visible: false, index: 1},
		"OverviewVisibleOnly":        {id: uuid.MustParse("d1e2f3a4-b5c6-7890-abcd-ef1234567103"), board: suite.boards["OverviewVisibleOnly"].ID, name: "Only Visible Column", visible: true, index: 0},
	}
}

func (suite *BoardServiceIntegrationTestSuite) assertBoardEventAndData(events chan *realtime.BoardEvent, expectedName string, expectedAccessPolicy AccessPolicy) {
	t := suite.T()
	select {
	case boardMsg := <-events:
		assert.Equal(t, realtime.BoardEventBoardUpdated, boardMsg.Type)
		boardData, err := technical_helper.Unmarshal[Board](boardMsg.Data)
		assert.Nil(t, err)
		assert.Equal(t, expectedName, *boardData.Name)
		assert.Equal(t, "This is a board to update", *boardData.Description)
		assert.Equal(t, expectedAccessPolicy, boardData.AccessPolicy)
		assert.Equal(t, true, boardData.AllowStacking)
		assert.Equal(t, false, boardData.IsLocked)
		assert.Equal(t, true, boardData.ShowAuthors)
		assert.Equal(t, true, boardData.ShowNoteReactions)
		assert.Equal(t, true, boardData.ShowNotesOfOtherUsers)
	case <-time.After(10 * time.Second):
		assert.Fail(t, "timeout waiting for board event")
	}
}

func (suite *BoardServiceIntegrationTestSuite) assertBoardEventAndDataAndExpectFalse(events chan *realtime.BoardEvent, expectedName, expectedDescription string, expectedAccessPolicy AccessPolicy) {
	t := suite.T()
	select {
	case boardMsg := <-events:
		assert.Equal(t, realtime.BoardEventBoardUpdated, boardMsg.Type)
		boardData, err := technical_helper.Unmarshal[Board](boardMsg.Data)
		assert.Nil(t, err)
		assert.Equal(t, expectedName, *boardData.Name)
		assert.Equal(t, expectedDescription, *boardData.Description)
		assert.Equal(t, expectedAccessPolicy, boardData.AccessPolicy)
		assert.Equal(t, false, boardData.AllowStacking)
		assert.Equal(t, true, boardData.IsLocked)
		assert.Equal(t, false, boardData.ShowAuthors)
		assert.Equal(t, false, boardData.ShowNoteReactions)
		assert.Equal(t, false, boardData.ShowNotesOfOtherUsers)
	case <-time.After(10 * time.Second):
		assert.Fail(t, "timeout waiting for board event")
	}
}

func (suite *BoardServiceIntegrationTestSuite) assertNoteSyncEvent(events chan *realtime.BoardEvent) {
	t := suite.T()
	noteMsg := <-events
	assert.Equal(t, realtime.BoardEventNotesSync, noteMsg.Type)
	notesData, err := technical_helper.Unmarshal[[]notes.Note](noteMsg.Data)
	assert.Nil(t, err)
	assert.Nil(t, notesData)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Create_Public() {
	t := suite.T()
	ctx := context.Background()

	userId := suite.users["Santa"].ID
	name := "Insert Board"
	description := "This board was inserted"
	accessPolicy := Public

	board, err := suite.service.Create(ctx, CreateBoardRequest{
		Name:         &name,
		Description:  &description,
		Owner:        userId,
		AccessPolicy: accessPolicy,
		Columns: []columns.ColumnRequest{
			{Name: "Column 1", Description: "This is the first column", Color: common.ColorBacklogBlue},
			{Name: "Column 2", Description: "This is the second column", Color: common.ColorOnlineOrange},
		},
	})

	assert.Nil(t, err)
	assert.Equal(t, &name, board.Name)
	assert.Equal(t, &description, board.Description)
	assert.Equal(t, accessPolicy, board.AccessPolicy)
	assert.True(t, board.AllowStacking)
	assert.False(t, board.IsLocked)
	assert.True(t, board.ShowAuthors)
	assert.True(t, board.ShowNoteReactions)
	assert.True(t, board.ShowNotesOfOtherUsers)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Join_PublicBoard() {
	t := suite.T()
	ctx := context.Background()
	board := suite.boards["Read1"]
	userID := suite.users["Santa"].ID

	// non existing session
	shouldRedirect, location, status, err := suite.service.Join(ctx, &board, userID, JoinBoardRequest{})

	require.NoError(t, err)
	assert.False(t, shouldRedirect)
	assert.Equal(t, fmt.Sprintf("/boards/%s/participants/%s", board.ID, userID), location)
	assert.Equal(t, http.StatusCreated, status)

	// existing session
	shouldRedirect, location, status, err = suite.service.Join(ctx, &board, userID, JoinBoardRequest{})

	require.NoError(t, err)
	assert.True(t, shouldRedirect)
	assert.Equal(t, fmt.Sprintf("/boards/%s/participants/%s", board.ID, userID), location)
	assert.Equal(t, http.StatusSeeOther, status)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Create_Passphrase() {
	t := suite.T()
	ctx := context.Background()

	userId := suite.users["Santa"].ID
	name := "Insert Board"
	description := "This board was inserted"
	accessPolicy := ByPassphrase
	passphrase := "This is a super strong passphrase"

	board, err := suite.service.Create(ctx, CreateBoardRequest{
		Name:         &name,
		Description:  &description,
		Owner:        userId,
		AccessPolicy: accessPolicy,
		Passphrase:   &passphrase,
		Columns: []columns.ColumnRequest{
			{Name: "Column 1", Description: "This is the first column", Color: common.ColorBacklogBlue},
			{Name: "Column 2", Description: "This is the second column", Color: common.ColorOnlineOrange},
		},
	})

	assert.Nil(t, err)
	assert.Equal(t, &name, board.Name)
	assert.Equal(t, &description, board.Description)
	assert.Equal(t, accessPolicy, board.AccessPolicy)
	assert.NotNil(t, board.Passphrase)
	assert.NotNil(t, board.Salt)
	assert.True(t, board.AllowStacking)
	assert.False(t, board.IsLocked)
	assert.True(t, board.ShowAuthors)
	assert.True(t, board.ShowNoteReactions)
	assert.True(t, board.ShowNotesOfOtherUsers)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Update() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["Update"].ID
	name := "New Name"
	description := "This is a new description"

	events, err := suite.broker.GetBoardChannel(ctx, boardId)
	require.NoError(t, err, "Failed to subscribe to board channel")

	board, err := suite.service.Update(
		ctx,
		BoardUpdateRequest{
			ID:                    boardId,
			Name:                  &name,
			Description:           &description,
			AccessPolicy:          nil,
			ShowAuthors:           new(false),
			Passphrase:            nil,
			ShowNotesOfOtherUsers: new(false),
			ShowNoteReactions:     new(false),
			AllowStacking:         new(false),
			IsLocked:              new(true),
		})

	assert.Nil(t, err)
	assert.Equal(t, &name, board.Name)
	assert.Equal(t, &description, board.Description)
	assert.Equal(t, Public, board.AccessPolicy)
	assert.NotNil(t, board)
	assert.Nil(t, board.Salt)

	suite.assertBoardEventAndDataAndExpectFalse(events, name, description, Public)
	suite.assertNoteSyncEvent(events)
	suite.False(board.AllowStacking)
	suite.False(board.ShowAuthors)
	suite.False(board.ShowNoteReactions)
	suite.False(board.ShowNotesOfOtherUsers)
	suite.True(board.IsLocked)
}

func (suite *BoardServiceIntegrationTestSuite) Test_UpdatePublicToPassphrase() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["UpdatePublicToPassphrase"].ID
	accessPolicy := ByPassphrase

	events, err := suite.broker.GetBoardChannel(ctx, boardId)
	require.NoError(t, err, "Failed to subscribe to board channel")

	board, err := suite.service.Update(
		ctx,
		BoardUpdateRequest{
			ID:           boardId,
			AccessPolicy: &accessPolicy,
			Passphrase:   new("SuperSecret"),
		})

	assert.Nil(t, err)
	assert.Equal(t, "UpdateToPassphrase", *board.Name)
	assert.Equal(t, "This is a board to update", *board.Description)
	assert.Equal(t, accessPolicy, board.AccessPolicy)
	assert.NotNil(t, board.Passphrase)
	assert.NotNil(t, board.Salt)
	assert.True(t, board.AllowStacking)
	assert.False(t, board.IsLocked)
	assert.True(t, board.ShowAuthors)
	assert.True(t, board.ShowNoteReactions)
	assert.True(t, board.ShowNotesOfOtherUsers)

	suite.assertBoardEventAndData(events, "UpdateToPassphrase", accessPolicy)
	suite.assertNoteSyncEvent(events)
}

func (suite *BoardServiceIntegrationTestSuite) Test_UpdatePublicToInvite() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["UpdatePublicToInvite"].ID
	accessPolicy := ByInvite

	events, err := suite.broker.GetBoardChannel(ctx, boardId)
	require.NoError(t, err, "Failed to subscribe to board channel")

	board, err := suite.service.Update(
		ctx,
		BoardUpdateRequest{
			ID:           boardId,
			AccessPolicy: &accessPolicy,
		})

	assert.Nil(t, err)
	assert.Equal(t, "UpdateToInvite", *board.Name)
	assert.Equal(t, "This is a board to update", *board.Description)
	assert.Equal(t, accessPolicy, board.AccessPolicy)
	assert.Nil(t, board.Passphrase)
	assert.Nil(t, board.Salt)
	assert.True(t, board.AllowStacking)
	assert.False(t, board.IsLocked)
	assert.True(t, board.ShowAuthors)
	assert.True(t, board.ShowNoteReactions)
	assert.True(t, board.ShowNotesOfOtherUsers)

	suite.assertBoardEventAndData(events, "UpdateToInvite", accessPolicy)
	suite.assertNoteSyncEvent(events)
}

func (suite *BoardServiceIntegrationTestSuite) Test_UpdatePassphraseToPublic() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["UpdatePassphraseToPublic"].ID
	accessPolicy := Public

	events, err := suite.broker.GetBoardChannel(ctx, boardId)
	require.NoError(t, err, "Failed to subscribe to board channel")

	board, err := suite.service.Update(
		ctx,
		BoardUpdateRequest{
			ID:           boardId,
			AccessPolicy: &accessPolicy,
		})

	assert.Nil(t, err)
	assert.Equal(t, "UpdateToPublic", *board.Name)
	assert.Equal(t, "This is a board to update", *board.Description)
	assert.Equal(t, accessPolicy, board.AccessPolicy)
	assert.Nil(t, board.Passphrase)
	assert.Nil(t, board.Salt)
	assert.True(t, board.AllowStacking)
	assert.False(t, board.IsLocked)
	assert.True(t, board.ShowAuthors)
	assert.True(t, board.ShowNoteReactions)
	assert.True(t, board.ShowNotesOfOtherUsers)

	suite.assertBoardEventAndData(events, "UpdateToPublic", accessPolicy)
	suite.assertNoteSyncEvent(events)
}

func (suite *BoardServiceIntegrationTestSuite) Test_UpdatePassphraseToInvite() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["UpdatePassphraseToInvite"].ID
	accessPolicy := ByInvite

	events, err := suite.broker.GetBoardChannel(ctx, boardId)
	require.NoError(t, err, "Failed to subscribe to board channel")

	board, err := suite.service.Update(
		ctx,
		BoardUpdateRequest{
			ID:           boardId,
			AccessPolicy: &accessPolicy,
		})

	assert.Nil(t, err)
	assert.Equal(t, "UpdateToInvite", *board.Name)
	assert.Equal(t, "This is a board to update", *board.Description)
	assert.Equal(t, accessPolicy, board.AccessPolicy)
	assert.Nil(t, board.Passphrase)
	assert.Nil(t, board.Salt)
	assert.True(t, board.AllowStacking)
	assert.False(t, board.IsLocked)
	assert.True(t, board.ShowAuthors)
	assert.True(t, board.ShowNoteReactions)
	assert.True(t, board.ShowNotesOfOtherUsers)

	suite.assertBoardEventAndData(events, "UpdateToInvite", accessPolicy)
	suite.assertNoteSyncEvent(events)
}

func (suite *BoardServiceIntegrationTestSuite) Test_UpdateInviteToPublic() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["UpdateInviteToPublic"].ID
	accessPolicy := Public

	events, err := suite.broker.GetBoardChannel(ctx, boardId)
	require.NoError(t, err, "Failed to subscribe to board channel")

	board, err := suite.service.Update(
		ctx,
		BoardUpdateRequest{
			ID:           boardId,
			AccessPolicy: &accessPolicy,
		})

	assert.Nil(t, err)
	assert.Equal(t, "UpdateToPublic", *board.Name)
	assert.Equal(t, "This is a board to update", *board.Description)
	assert.Equal(t, accessPolicy, board.AccessPolicy)
	assert.Nil(t, board.Passphrase)
	assert.Nil(t, board.Salt)
	assert.True(t, board.AllowStacking)
	assert.False(t, board.IsLocked)
	assert.True(t, board.ShowAuthors)
	assert.True(t, board.ShowNoteReactions)
	assert.True(t, board.ShowNotesOfOtherUsers)

	suite.assertBoardEventAndData(events, "UpdateToPublic", accessPolicy)
	suite.assertNoteSyncEvent(events)
}

func (suite *BoardServiceIntegrationTestSuite) Test_UpdateInviteToPassphrase() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["UpdateInviteToPassphrase"].ID
	accessPolicy := ByPassphrase

	events, err := suite.broker.GetBoardChannel(ctx, boardId)
	require.NoError(t, err, "Failed to subscribe to board channel")

	board, err := suite.service.Update(
		ctx,
		BoardUpdateRequest{
			ID:           boardId,
			AccessPolicy: &accessPolicy,
			Passphrase:   new("SuperStrongPassword"),
		})

	assert.Nil(t, err)
	assert.Equal(t, "UpdateToPassphrase", *board.Name)
	assert.Equal(t, "This is a board to update", *board.Description)
	assert.Equal(t, accessPolicy, board.AccessPolicy)
	assert.NotNil(t, board.Passphrase)
	assert.NotNil(t, board.Salt)
	assert.True(t, board.AllowStacking)
	assert.False(t, board.IsLocked)
	assert.True(t, board.ShowAuthors)
	assert.True(t, board.ShowNoteReactions)
	assert.True(t, board.ShowNotesOfOtherUsers)

	suite.assertBoardEventAndData(events, "UpdateToPassphrase", accessPolicy)
	suite.assertNoteSyncEvent(events)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Delete() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["Delete"].ID

	err := suite.service.Delete(ctx, boardId)

	assert.Nil(t, err)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Get() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["Read1"].ID

	board, err := suite.service.Get(ctx, boardId)

	assert.Nil(t, err)
	assert.Equal(t, boardId, board.ID)
	assert.Equal(t, suite.boards["Read1"].Name, board.Name)
	assert.Equal(t, suite.boards["Read1"].Description, board.Description)
	assert.Equal(t, suite.boards["Read1"].AccessPolicy, board.AccessPolicy)
	assert.Equal(t, suite.boards["Read1"].ShowAuthors, board.ShowAuthors)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Get_NotFound() {
	t := suite.T()
	ctx := context.Background()

	boardId := uuid.New()

	board, err := suite.service.Get(ctx, boardId)

	assert.Nil(t, board)
	assert.NotNil(t, err)
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func (suite *BoardServiceIntegrationTestSuite) Test_GetAll() {
	t := suite.T()
	ctx := context.Background()

	userId := suite.users["Stan"].ID

	boards, err := suite.service.GetBoards(ctx, userId)

	assert.Nil(t, err)
	assert.Len(t, boards, 2)

	firstBoard := checkBoardInList(boards, suite.boards["Read1"].ID)
	require.NotNil(t, firstBoard)
	assert.Equal(t, suite.boards["Read1"].ID, *firstBoard)
	secondBoard := checkBoardInList(boards, suite.boards["Read2"].ID)
	require.NotNil(t, secondBoard)
	assert.Equal(t, suite.boards["Read2"].ID, *secondBoard)
}

func (suite *BoardServiceIntegrationTestSuite) Test_GetFullBoard() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["Read1"].ID

	board, err := suite.service.FullBoard(ctx, boardId)

	assert.Nil(t, err)
	assert.NotNil(t, board.Board)
	assert.Equal(t, boardId, board.Board.ID)
	assert.Equal(t, suite.boards["Read1"].Name, board.Board.Name)
	assert.Equal(t, suite.boards["Read1"].Description, board.Board.Description)
	assert.Equal(t, suite.boards["Read1"].AccessPolicy, board.Board.AccessPolicy)
	assert.Equal(t, suite.boards["Read1"].ShowAuthors, board.Board.ShowAuthors)
	assert.Nil(t, board.Columns)
	assert.Nil(t, board.Notes)
	assert.Nil(t, board.Votes)
	assert.Nil(t, board.Votings)
	assert.Len(t, board.BoardSessions, 1)
}

func (suite *BoardServiceIntegrationTestSuite) Test_GetFullBoard_NotFound() {
	t := suite.T()
	ctx := context.Background()

	boardId := uuid.New()

	board, err := suite.service.FullBoard(ctx, boardId)

	assert.Nil(t, board)
	assert.NotNil(t, err)
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Export() {
	t := suite.T()
	ctx := context.Background()
	board := suite.boards["Read1"]

	export, err := suite.service.Export(ctx, board.ID, "application/json")

	require.NoError(t, err)
	require.NotNil(t, export)
	assert.Equal(t, board.ID, export.Board.ID)
	assert.Equal(t, board.Name, export.Board.Name)
	require.Len(t, export.Participants, 1)
	assert.Equal(t, suite.users["Stan"].ID, export.Participants[0].UserID)
	assert.Empty(t, export.Columns)
	assert.Empty(t, export.Notes)
	assert.Empty(t, export.Votings)
}

func (suite *BoardServiceIntegrationTestSuite) Test_GetBoardOverview() {
	t := suite.T()
	ctx := context.Background()

	boardIds := []uuid.UUID{suite.boards["OverviewParticipant"].ID, suite.boards["OverviewVisibleOnly"].ID}
	userId := suite.users["Santa"].ID

	boards, err := suite.service.BoardOverview(ctx, boardIds, userId)

	assert.Nil(t, err)
	assert.Len(t, boards, 2)

	// OverviewParticipant has one hidden and one visible column so user Santa (Participant) should only see one.
	assert.Equal(t, suite.boards["OverviewParticipant"].ID, boards[0].Board.ID)
	assert.Len(t, boards[0].Columns, 1)
	assert.True(t, boards[0].Columns[0].Visible)
	// ensure ONLY visible columns can be seen by user Santa
	for _, column := range boards[0].Columns {
		assert.True(t, column.Visible)
	}

	assert.Equal(t, suite.boards["OverviewVisibleOnly"].ID, boards[1].Board.ID)
	assert.Len(t, boards[1].Columns, 1)
	assert.True(t, boards[1].Columns[0].Visible)
}

func (suite *BoardServiceIntegrationTestSuite) Test_SetTimer() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["Read1"].ID
	minutes := uint8(2)

	board, err := suite.service.SetTimer(ctx, boardId, minutes)

	assert.Nil(t, err)
	assert.Equal(t, boardId, board.ID)
	assert.Equal(t, minutes, uint8(board.TimerEnd.Sub(*board.TimerStart).Minutes()))
}

func (suite *BoardServiceIntegrationTestSuite) Test_DeleteTimer() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["Read1"].ID

	board, err := suite.service.DeleteTimer(ctx, boardId)

	assert.Nil(t, err)
	assert.Equal(t, boardId, board.ID)
	assert.Nil(t, board.TimerStart)
	assert.Nil(t, board.TimerEnd)
}

func (suite *BoardServiceIntegrationTestSuite) Test_IncrementTimer() {
	t := suite.T()
	ctx := context.Background()

	boardId := suite.boards["Timer"].ID
	minutes := uint8(2)

	_, err := suite.service.SetTimer(ctx, boardId, minutes)
	assert.Nil(t, err)
	board, err := suite.service.IncrementTimer(ctx, boardId)

	assert.Nil(t, err)
	assert.Equal(t, boardId, board.ID)
	assert.Equal(t, minutes+1, uint8(board.TimerEnd.Sub(*board.TimerStart).Minutes()))
}

func (suite *BoardServiceIntegrationTestSuite) Test_CreateImportedBoard() {
	t := suite.T()
	ctx := context.Background()

	owner := suite.users["Santa"].ID
	name := "Imported Board via createImportedBoard"
	description := "Board created directly through import helper"

	sourceFirstColumnID := uuid.New()
	sourceSecondColumnID := uuid.New()

	service, ok := suite.service.(*Service)
	require.True(t, ok)

	board, columnMap, err := service.createImportedBoard(ctx, owner, ImportBoardRequest{
		Board: &CreateBoardRequest{
			Name:         &name,
			Description:  &description,
			AccessPolicy: Public,
		},
		Columns: []columns.Column{
			{
				ID:          sourceFirstColumnID,
				Name:        "Imported First",
				Description: "First imported column",
				Color:       common.ColorBacklogBlue,
				Visible:     true,
				Index:       0,
			},
			{
				ID:          sourceSecondColumnID,
				Name:        "Imported Second",
				Description: "Second imported column",
				Color:       common.ColorOnlineOrange,
				Visible:     false,
				Index:       1,
			},
		},
	})

	require.NoError(t, err)
	require.NotNil(t, board)
	require.Len(t, columnMap, 2)
	assert.Equal(t, name, *board.Name)
	assert.Equal(t, description, *board.Description)
	assert.Equal(t, Public, board.AccessPolicy)

	createdFirstColumnID, firstMapped := columnMap[sourceFirstColumnID]
	require.True(t, firstMapped)
	createdSecondColumnID, secondMapped := columnMap[sourceSecondColumnID]
	require.True(t, secondMapped)
	assert.NotEqual(t, createdFirstColumnID, createdSecondColumnID)

	fullBoard, err := suite.service.FullBoard(ctx, board.ID)
	require.NoError(t, err)
	require.Len(t, fullBoard.Columns, 2)
	require.Len(t, fullBoard.BoardSessions, 1)

	assert.Equal(t, owner, fullBoard.BoardSessions[0].UserID)
	assert.Equal(t, role.OwnerRole, fullBoard.BoardSessions[0].Role)

	columnsByID := make(map[uuid.UUID]*columns.Column, len(fullBoard.Columns))
	for _, column := range fullBoard.Columns {
		columnsByID[column.ID] = column
	}

	firstColumn, exists := columnsByID[createdFirstColumnID]
	require.True(t, exists)
	assert.Equal(t, "Imported First", firstColumn.Name)
	assert.Equal(t, "First imported column", firstColumn.Description)
	assert.Equal(t, common.ColorBacklogBlue, firstColumn.Color)
	assert.True(t, firstColumn.Visible)
	assert.Equal(t, 0, firstColumn.Index)

	secondColumn, exists := columnsByID[createdSecondColumnID]
	require.True(t, exists)
	assert.Equal(t, "Imported Second", secondColumn.Name)
	assert.Equal(t, "Second imported column", secondColumn.Description)
	assert.Equal(t, common.ColorOnlineOrange, secondColumn.Color)
	assert.False(t, secondColumn.Visible)
	assert.Equal(t, 1, secondColumn.Index)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Import() {
	t := suite.T()
	ctx := context.Background()

	owner := suite.users["Santa"].ID
	authorRoot := suite.users["Stan"].ID
	authorChild := suite.users["Santa"].ID

	name := "Imported Board"
	description := "Imported via service.Import"

	sourceColumnIdeasID := uuid.New()
	sourceColumnActionsID := uuid.New()
	sourceRootNoteID := uuid.New()

	importResponse, err := suite.service.Import(ctx, owner, ImportBoardRequest{
		Board: &CreateBoardRequest{
			Name:         &name,
			Description:  &description,
			AccessPolicy: Public,
		},
		Columns: []columns.Column{
			{
				ID:          sourceColumnIdeasID,
				Name:        "Ideas",
				Description: "Imported ideas",
				Color:       common.ColorGoalGreen,
				Visible:     true,
				Index:       0,
			},
			{
				ID:          sourceColumnActionsID,
				Name:        "Actions",
				Description: "Imported actions",
				Color:       common.ColorBacklogBlue,
				Visible:     true,
				Index:       1,
			},
		},
		Notes: []notes.Note{
			{
				ID:     sourceRootNoteID,
				Author: authorRoot,
				Text:   "Root note",
				Position: notes.NotePosition{
					Column: sourceColumnIdeasID,
					Stack:  nil,
					Rank:   0,
				},
			},
			{
				ID:     uuid.New(),
				Author: authorChild,
				Text:   "Child note",
				Position: notes.NotePosition{
					Column: sourceColumnIdeasID,
					Stack:  new(sourceRootNoteID),
					Rank:   0,
				},
			},
			{
				ID:     uuid.New(),
				Author: authorChild,
				Text:   "Action note",
				Position: notes.NotePosition{
					Column: sourceColumnActionsID,
					Stack:  nil,
					Rank:   0,
				},
			},
		},
	})

	require.NoError(t, err)
	require.NotNil(t, importResponse)
	assert.Nil(t, importResponse.ImportWarnings)
	assert.Equal(t, name, *importResponse.Name)
	assert.Equal(t, description, *importResponse.Description)

	fullBoard, err := suite.service.FullBoard(ctx, importResponse.ID)
	require.NoError(t, err)
	require.Len(t, fullBoard.Columns, 2)
	require.Len(t, fullBoard.Notes, 3)
	require.Len(t, fullBoard.BoardSessions, 1)

	assert.Equal(t, owner, fullBoard.BoardSessions[0].UserID)
	assert.Equal(t, role.OwnerRole, fullBoard.BoardSessions[0].Role)

	columnIDByName := make(map[string]uuid.UUID, len(fullBoard.Columns))
	for _, column := range fullBoard.Columns {
		columnIDByName[column.Name] = column.ID
	}

	rootColumnID, found := columnIDByName["Ideas"]
	require.True(t, found)
	actionsColumnID, found := columnIDByName["Actions"]
	require.True(t, found)

	notesByText := make(map[string]*notes.Note, len(fullBoard.Notes))
	for _, note := range fullBoard.Notes {
		notesByText[note.Text] = note
	}

	rootNote, found := notesByText["Root note"]
	require.True(t, found)
	assert.Equal(t, rootColumnID, rootNote.Position.Column)
	assert.Nil(t, rootNote.Position.Stack)
	assert.Equal(t, 0, rootNote.Position.Rank)

	childNote, found := notesByText["Child note"]
	require.True(t, found)
	assert.Equal(t, rootColumnID, childNote.Position.Column)
	assert.NotNil(t, childNote.Position.Stack)
	assert.Equal(t, rootNote.ID, *childNote.Position.Stack)
	assert.Equal(t, 0, childNote.Position.Rank)

	actionNote, found := notesByText["Action note"]
	require.True(t, found)
	assert.Equal(t, actionsColumnID, actionNote.Position.Column)
	assert.Nil(t, actionNote.Position.Stack)
	assert.Equal(t, 0, actionNote.Position.Rank)
}

func (suite *BoardServiceIntegrationTestSuite) Test_Import_WithMissingAuthorWarning() {
	t := suite.T()
	ctx := context.Background()

	owner := suite.users["Santa"].ID
	existingAuthor := suite.users["Stan"].ID
	missingAuthor := uuid.New()

	name := "Imported Board With Warnings"
	description := "Imported board that contains notes with missing authors"

	sourceColumnID := uuid.New()

	importResponse, err := suite.service.Import(ctx, owner, ImportBoardRequest{
		Board: &CreateBoardRequest{
			Name:         &name,
			Description:  &description,
			AccessPolicy: Public,
		},
		Columns: []columns.Column{
			{
				ID:          sourceColumnID,
				Name:        "Warnings",
				Description: "Column for warning checks",
				Color:       common.ColorBacklogBlue,
				Visible:     true,
				Index:       0,
			},
		},
		Notes: []notes.Note{
			{
				ID:     uuid.New(),
				Author: existingAuthor,
				Text:   "Kept note",
				Position: notes.NotePosition{
					Column: sourceColumnID,
					Stack:  nil,
					Rank:   0,
				},
			},
			{
				ID:     uuid.New(),
				Author: missingAuthor,
				Text:   "Removed note",
				Position: notes.NotePosition{
					Column: sourceColumnID,
					Stack:  nil,
					Rank:   1,
				},
			},
		},
	})

	require.NoError(t, err)
	require.NotNil(t, importResponse)
	require.NotNil(t, importResponse.ImportWarnings)
	assert.Equal(t, 1, importResponse.ImportWarnings.RemovedNotesMissingAuthorCount)

	fullBoard, err := suite.service.FullBoard(ctx, importResponse.ID)
	require.NoError(t, err)
	require.Len(t, fullBoard.Notes, 1)
	assert.Equal(t, "Kept note", fullBoard.Notes[0].Text)
	assert.Equal(t, existingAuthor, fullBoard.Notes[0].Author)
}

func (suite *BoardServiceIntegrationTestSuite) seedBoardsTestData(db *bun.DB) {
	log.Println("Seeding boards test data")

	for _, user := range suite.users {
		if err := testDbTemplates.InsertUser(db, user.ID, user.Name, string(user.AccountType), nil); err != nil {
			log.Fatalf("Failed to insert user %s: %s", user.Name, err)
		}
	}

	for _, board := range suite.boards {
		if err := testDbTemplates.InsertBoard(db, board.ID, *board.Name, *board.Description, board.Passphrase, board.Salt, string(board.AccessPolicy), board.ShowAuthors, board.ShowNotesOfOtherUsers, board.ShowNoteReactions, board.AllowStacking, board.IsLocked); err != nil {
			log.Fatalf("Failed to insert board %s: %s", *board.Name, err)
		}
	}

	for _, column := range suite.columns {
		if err := testDbTemplates.InsertColumn(db, column.id, column.board, column.name, "", string(common.ColorBacklogBlue), column.visible, column.index); err != nil {
			log.Fatalf("Failed to insert column %s: %s", column.name, err)
		}
	}

	for _, session := range suite.sessions {
		if err := testDbTemplates.InsertSession(db, session.user, session.board, string(role.ParticipantRole), false, true, true, false); err != nil {
			log.Fatalf("Failed to insert session: %s", err)
		}
	}
}

func checkBoardInList(list []uuid.UUID, id uuid.UUID) *uuid.UUID {
	for _, boardId := range list {
		if boardId == id {
			return &boardId
		}
	}
	return nil
}
