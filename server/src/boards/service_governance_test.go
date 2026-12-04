package boards

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/common"
	"scrumlr.io/server/instancesettings"
	"scrumlr.io/server/role"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/users"
)

func (suite *BoardServiceTestSuite) disableAnonymousJoin() {
	suite.settings.update(func(e *instancesettings.Effective) { e.AnonymousJoinEnabled = false })
}

func (suite *BoardServiceTestSuite) allowOnlyAccessPolicies(policies ...string) {
	suite.settings.update(func(e *instancesettings.Effective) {
		e.AllowedAccessPolicies = policies
		e.BoardDefaultAccessPolicy = policies[0]
	})
}

func (suite *BoardServiceTestSuite) userWithAccountType(accountType common.AccountType) *users.User {
	return &users.User{ID: suite.userID, Name: "Someone", AccountType: accountType}
}

// --- joining boards ---

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_NewAnonymousUserIsRejected() {
	suite.disableAnonymousJoin()
	board := &Board{ID: suite.boardID, AccessPolicy: Public}

	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.userService.EXPECT().Get(mock.Anything, suite.userID).Return(suite.userWithAccountType(common.Anonymous), nil)

	shouldRedirect, location, status, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	suite.ErrorIs(err, ErrAnonymousJoinDisabled)
	var boardErr BoardError
	suite.Require().ErrorAs(err, &boardErr)
	suite.Equal(Forbidden, boardErr.Category)
	suite.False(shouldRedirect)
	suite.Empty(location)
	suite.Zero(status)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_ExistingAnonymousSessionMayRejoin() {
	suite.disableAnonymousJoin()
	board := &Board{ID: suite.boardID, AccessPolicy: Public}

	// no user lookup is expected: an existing session is always allowed to rejoin
	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(true, nil)
	suite.sessionsMock.EXPECT().IsParticipantBanned(mock.Anything, suite.boardID, suite.userID).Return(false, nil)

	shouldRedirect, location, status, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	suite.NoError(err)
	suite.True(shouldRedirect)
	suite.Equal(fmt.Sprintf("/boards/%s/participants/%s", suite.boardID, suite.userID), location)
	suite.Equal(http.StatusSeeOther, status)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_BannedParticipantStaysForbiddenWithoutJoinError() {
	suite.disableAnonymousJoin()
	board := &Board{ID: suite.boardID, AccessPolicy: Public}

	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(true, nil)
	suite.sessionsMock.EXPECT().IsParticipantBanned(mock.Anything, suite.boardID, suite.userID).Return(true, nil)

	_, _, _, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	var boardErr BoardError
	suite.Require().ErrorAs(err, &boardErr)
	suite.Equal(Forbidden, boardErr.Category)
	suite.NotErrorIs(err, ErrAnonymousJoinDisabled)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_ByInviteRequestOfAnonymousUserIsRejected() {
	suite.disableAnonymousJoin()
	board := &Board{ID: suite.boardID, AccessPolicy: ByInvite}

	// no session request may be created
	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.sessionRequestMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.userService.EXPECT().Get(mock.Anything, suite.userID).Return(suite.userWithAccountType(common.Anonymous), nil)

	_, _, _, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	suite.ErrorIs(err, ErrAnonymousJoinDisabled)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_OpenByInviteRequestOfAnonymousUserIsStillRedirected() {
	suite.disableAnonymousJoin()
	board := &Board{ID: suite.boardID, AccessPolicy: ByInvite}

	// neither a user lookup nor a new session request is expected
	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.sessionRequestMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(true, nil)

	shouldRedirect, location, status, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	suite.NoError(err)
	suite.False(shouldRedirect)
	suite.Equal(fmt.Sprintf("/boards/%s/requests/%s", suite.boardID, suite.userID), location)
	suite.Equal(http.StatusSeeOther, status)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_SessionRequestLookupErrorIsReturned() {
	suite.disableAnonymousJoin()
	board := &Board{ID: suite.boardID, AccessPolicy: ByInvite}
	lookupErr := errors.New("database unavailable")

	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.sessionRequestMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, lookupErr)

	_, _, _, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	suite.ErrorIs(err, lookupErr)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_ByPassphraseIsRejectedBeforePassphraseCheck() {
	suite.disableAnonymousJoin()
	passphrase, salt := "hash", "salt"
	board := &Board{ID: suite.boardID, AccessPolicy: ByPassphrase, Passphrase: &passphrase, Salt: &salt}

	// no passphrase comparison may happen
	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.userService.EXPECT().Get(mock.Anything, suite.userID).Return(suite.userWithAccountType(common.Anonymous), nil)

	_, _, _, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{Passphrase: "secret"})

	suite.ErrorIs(err, ErrAnonymousJoinDisabled)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_SignedInUserJoins() {
	suite.disableAnonymousJoin()
	board := &Board{ID: suite.boardID, AccessPolicy: Public}

	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.userService.EXPECT().Get(mock.Anything, suite.userID).Return(suite.userWithAccountType(common.Google), nil)
	suite.sessionsMock.EXPECT().Create(mock.Anything, sessions.BoardSessionCreateRequest{
		Board: suite.boardID,
		User:  suite.userID,
		Role:  role.ParticipantRole,
	}).Return(&sessions.BoardSession{}, nil)

	shouldRedirect, location, status, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	suite.NoError(err)
	suite.False(shouldRedirect)
	suite.Equal(fmt.Sprintf("/boards/%s/participants/%s", suite.boardID, suite.userID), location)
	suite.Equal(http.StatusCreated, status)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinDisabled_UserLookupErrorIsNotTreatedAsAllowed() {
	suite.disableAnonymousJoin()
	board := &Board{ID: suite.boardID, AccessPolicy: Public}
	lookupErr := errors.New("database unavailable")

	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.userService.EXPECT().Get(mock.Anything, suite.userID).Return(nil, lookupErr)

	_, _, _, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	suite.Error(err)
	suite.NotErrorIs(err, ErrAnonymousJoinDisabled)
}

func (suite *BoardServiceTestSuite) TestJoin_AnonymousJoinEnabled_DoesNotLoadUser() {
	board := &Board{ID: suite.boardID, AccessPolicy: Public}

	// the user service mock has no expectation: a lookup would fail the test
	suite.sessionsMock.EXPECT().Exists(mock.Anything, suite.boardID, suite.userID).Return(false, nil)
	suite.sessionsMock.EXPECT().Create(mock.Anything, sessions.BoardSessionCreateRequest{
		Board: suite.boardID,
		User:  suite.userID,
		Role:  role.ParticipantRole,
	}).Return(&sessions.BoardSession{}, nil)

	_, _, status, err := suite.service.Join(context.Background(), board, suite.userID, JoinBoardRequest{})

	suite.NoError(err)
	suite.Equal(http.StatusCreated, status)
}

// --- creating boards ---

var errStopAfterInsert = errors.New("stop after insert")

func (suite *BoardServiceTestSuite) TestCreate_AppliesInstanceBoardDefaults() {
	suite.settings.update(func(e *instancesettings.Effective) {
		e.BoardDefaultShowAuthors = false
		e.BoardDefaultShowNotesOfOtherUsers = true
		e.BoardDefaultShowNoteReactions = false
		e.BoardDefaultAllowStacking = true
	})

	suite.mockBoardDatabase.EXPECT().CreateBoard(mock.Anything, DatabaseBoardInsert{
		Name:                  &suite.boardName,
		AccessPolicy:          Public,
		ShowAuthors:           false,
		ShowNotesOfOtherUsers: true,
		ShowNoteReactions:     false,
		AllowStacking:         true,
	}).Return(DatabaseBoard{}, errStopAfterInsert)

	_, err := suite.service.Create(context.Background(), CreateBoardRequest{Name: &suite.boardName, AccessPolicy: Public, Owner: suite.userID})

	suite.Error(err)
}

func (suite *BoardServiceTestSuite) TestCreate_MissingAccessPolicyUsesInstanceDefault() {
	suite.settings.update(func(e *instancesettings.Effective) {
		e.BoardDefaultAccessPolicy = instancesettings.AccessPolicyByInvite
	})

	suite.mockBoardDatabase.EXPECT().CreateBoard(mock.Anything, DatabaseBoardInsert{
		Name:                  &suite.boardName,
		Description:           &suite.boardDescription,
		AccessPolicy:          ByInvite,
		ShowAuthors:           true,
		ShowNotesOfOtherUsers: true,
		ShowNoteReactions:     true,
		AllowStacking:         true,
	}).Return(DatabaseBoard{}, errStopAfterInsert)

	_, err := suite.service.Create(context.Background(), CreateBoardRequest{Name: &suite.boardName, Description: &suite.boardDescription, Owner: suite.userID})

	suite.Error(err)
}

func (suite *BoardServiceTestSuite) TestCreate_DisallowedAccessPolicyIsRejected() {
	suite.allowOnlyAccessPolicies(instancesettings.AccessPolicyPublic, instancesettings.AccessPolicyByInvite)
	passphrase := "secret"

	// neither the passphrase is encoded nor the board stored
	board, err := suite.service.Create(context.Background(), CreateBoardRequest{
		Name:         &suite.boardName,
		AccessPolicy: ByPassphrase,
		Passphrase:   &passphrase,
		Owner:        suite.userID,
	})

	suite.Nil(board)
	suite.ErrorIs(err, ErrAccessPolicyNotAllowed)
	var boardErr BoardError
	suite.Require().ErrorAs(err, &boardErr)
	suite.Equal(BadRequest, boardErr.Category)
}

func (suite *BoardServiceTestSuite) TestCreate_AllowedNonDefaultAccessPolicyIsKept() {
	suite.allowOnlyAccessPolicies(instancesettings.AccessPolicyPublic, instancesettings.AccessPolicyByInvite)

	suite.mockBoardDatabase.EXPECT().CreateBoard(mock.Anything, mock.MatchedBy(func(insert DatabaseBoardInsert) bool {
		return insert.AccessPolicy == ByInvite
	})).Return(DatabaseBoard{}, errStopAfterInsert)

	_, err := suite.service.Create(context.Background(), CreateBoardRequest{Name: &suite.boardName, AccessPolicy: ByInvite, Owner: suite.userID})

	suite.NotErrorIs(err, ErrAccessPolicyNotAllowed)
}

// --- importing boards ---

func (suite *BoardServiceTestSuite) TestImport_DisallowedAccessPolicyIsRejected() {
	suite.allowOnlyAccessPolicies(instancesettings.AccessPolicyPublic)

	// the board must not be stored
	response, err := suite.service.Import(context.Background(), suite.userID, ImportBoardRequest{
		Board: &CreateBoardRequest{Name: &suite.boardName, AccessPolicy: ByInvite},
	})

	suite.Nil(response)
	suite.ErrorIs(err, ErrAccessPolicyNotAllowed)
}

func (suite *BoardServiceTestSuite) TestImport_AllowedImportedAccessPolicyIsNotReplacedByDefault() {
	suite.allowOnlyAccessPolicies(instancesettings.AccessPolicyPublic, instancesettings.AccessPolicyByInvite)

	suite.mockBoardDatabase.EXPECT().CreateBoard(mock.Anything, mock.MatchedBy(func(insert DatabaseBoardInsert) bool {
		return insert.AccessPolicy == ByInvite
	})).Return(DatabaseBoard{}, errStopAfterInsert)

	_, err := suite.service.Import(context.Background(), suite.userID, ImportBoardRequest{
		Board: &CreateBoardRequest{Name: &suite.boardName, AccessPolicy: ByInvite},
	})

	suite.Error(err)
	suite.NotErrorIs(err, ErrAccessPolicyNotAllowed)
}

// --- updating boards ---

func (suite *BoardServiceTestSuite) TestUpdate_ChangeToDisallowedAccessPolicyIsRejected() {
	suite.allowOnlyAccessPolicies(instancesettings.AccessPolicyPublic, instancesettings.AccessPolicyByPassphrase)
	newPolicy := ByInvite

	suite.mockBoardDatabase.EXPECT().GetBoard(mock.Anything, suite.boardID).
		Return(DatabaseBoard{ID: suite.boardID, AccessPolicy: Public}, nil).Maybe()

	// the board must not be updated
	board, err := suite.service.Update(context.Background(), BoardUpdateRequest{ID: suite.boardID, AccessPolicy: &newPolicy})

	suite.Nil(board)
	suite.ErrorIs(err, ErrAccessPolicyNotAllowed)
	var boardErr BoardError
	suite.Require().ErrorAs(err, &boardErr)
	suite.Equal(BadRequest, boardErr.Category)
}

func (suite *BoardServiceTestSuite) TestUpdate_UnchangedDisallowedAccessPolicyIsAllowed() {
	suite.allowOnlyAccessPolicies(instancesettings.AccessPolicyPublic)
	samePolicy := ByInvite
	updatedName := "Renamed"
	updateErr := errors.New("stop after update")

	suite.mockBoardDatabase.EXPECT().GetBoard(mock.Anything, suite.boardID).
		Return(DatabaseBoard{ID: suite.boardID, AccessPolicy: ByInvite}, nil)
	suite.mockBoardDatabase.EXPECT().UpdateBoard(mock.Anything, DatabaseBoardUpdate{ID: suite.boardID, Name: &updatedName, AccessPolicy: &samePolicy}).
		Return(DatabaseBoard{}, updateErr)

	_, err := suite.service.Update(context.Background(), BoardUpdateRequest{ID: suite.boardID, Name: &updatedName, AccessPolicy: &samePolicy})

	suite.NotErrorIs(err, ErrAccessPolicyNotAllowed)
}

func (suite *BoardServiceTestSuite) TestUpdate_WithoutAccessPolicyIgnoresAllowedPolicies() {
	suite.allowOnlyAccessPolicies(instancesettings.AccessPolicyPublic)
	updatedName := "Renamed"
	updateErr := errors.New("stop after update")

	suite.mockBoardDatabase.EXPECT().GetBoard(mock.Anything, suite.boardID).
		Return(DatabaseBoard{ID: suite.boardID, AccessPolicy: ByInvite}, nil).Maybe()
	suite.mockBoardDatabase.EXPECT().UpdateBoard(mock.Anything, DatabaseBoardUpdate{ID: suite.boardID, Name: &updatedName}).
		Return(DatabaseBoard{}, updateErr)

	_, err := suite.service.Update(context.Background(), BoardUpdateRequest{ID: suite.boardID, Name: &updatedName})

	suite.NotErrorIs(err, ErrAccessPolicyNotAllowed)
}

func (suite *BoardServiceTestSuite) TestUpdate_BoardLookupErrorRejectsDisallowedPolicyChange() {
	suite.allowOnlyAccessPolicies(instancesettings.AccessPolicyPublic)
	newPolicy := ByInvite

	suite.mockBoardDatabase.EXPECT().GetBoard(mock.Anything, suite.boardID).
		Return(DatabaseBoard{}, errors.New("database unavailable"))

	board, err := suite.service.Update(context.Background(), BoardUpdateRequest{ID: suite.boardID, AccessPolicy: &newPolicy})

	suite.Nil(board)
	suite.Error(err)
}
