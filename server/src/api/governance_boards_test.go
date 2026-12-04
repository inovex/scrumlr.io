package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/technical_helper"
	"uuid"
)

func (suite *BoardTestSuite) decodeError(rr *httptest.ResponseRecorder) map[string]any {
	var body map[string]any
	suite.Require().NoError(json.Unmarshal(rr.Body.Bytes(), &body), "body: %s", rr.Body.String())
	return body
}

func policyNotAllowedError() error {
	return boards.CreateBoardError(boards.BadRequest, boards.ErrAccessPolicyNotAllowed.Error(), boards.ErrAccessPolicyNotAllowed)
}

func (suite *BoardTestSuite) TestJoinBoard_AnonymousJoinDisabledReturnsForbiddenWithCode() {
	s, boardMock, _, _, boardID, userID, req := suite.setupRootJoinBoardRequest()

	board := suite.createBoard(nil, nil, boards.Public, nil, nil)
	boardMock.EXPECT().Get(mock.Anything, boardID).Return(board, nil)
	boardMock.EXPECT().Join(mock.Anything, board, userID, mock.Anything).
		Return(false, "", 0, boards.CreateBoardError(boards.Forbidden, boards.ErrAnonymousJoinDisabled.Error(), boards.ErrAnonymousJoinDisabled))

	rr := httptest.NewRecorder()
	s.joinBoard(rr, req)

	suite.Equal(http.StatusForbidden, rr.Result().StatusCode)
	suite.Equal("ANONYMOUS_JOIN_DISABLED", suite.decodeError(rr)["code"])
}

func (suite *BoardTestSuite) TestJoinBoard_BannedParticipantReturnsForbiddenWithoutCode() {
	s, boardMock, _, _, boardID, userID, req := suite.setupRootJoinBoardRequest()

	board := suite.createBoard(nil, nil, boards.Public, nil, nil)
	bannedErr := errors.New("participant is currently banned from this session")
	boardMock.EXPECT().Get(mock.Anything, boardID).Return(board, nil)
	boardMock.EXPECT().Join(mock.Anything, board, userID, mock.Anything).
		Return(false, "", 0, boards.CreateBoardError(boards.Forbidden, bannedErr.Error(), bannedErr))

	rr := httptest.NewRecorder()
	s.joinBoard(rr, req)

	suite.Equal(http.StatusForbidden, rr.Result().StatusCode)
	suite.NotContains(suite.decodeError(rr), "code")
}

func (suite *BoardTestSuite) TestCreateBoard_DisallowedAccessPolicyReturnsBadRequestWithCode() {
	s := new(Server)
	s.basePath = "/"
	boardMock := boards.NewMockBoardService(suite.T())
	s.boards = boardMock
	ownerID := uuid.New()

	req := technical_helper.NewTestRequestBuilder("POST", "/", strings.NewReader(`{"accessPolicy": "BY_INVITE", "columns": []}`)).
		AddToContext(identifiers.UserIdentifier, ownerID)
	boardMock.EXPECT().Create(mock.Anything, mock.Anything).Return(nil, policyNotAllowedError())

	rr := httptest.NewRecorder()
	s.createBoard(rr, req.Request())

	suite.Equal(http.StatusBadRequest, rr.Result().StatusCode)
	suite.Equal("ACCESS_POLICY_NOT_ALLOWED", suite.decodeError(rr)["code"])
}

func (suite *BoardTestSuite) TestCreateBoard_MissingAccessPolicyIsLeftToTheInstanceDefault() {
	s := new(Server)
	s.basePath = "/"
	boardMock := boards.NewMockBoardService(suite.T())
	s.boards = boardMock
	ownerID := uuid.New()
	name := "Retro"

	req := technical_helper.NewTestRequestBuilder("POST", "/", strings.NewReader(`{"name": "Retro", "columns": []}`)).
		AddToContext(identifiers.UserIdentifier, ownerID)
	createdBoard := suite.createBoard(&name, nil, boards.Public, nil, nil)
	boardMock.EXPECT().Create(mock.Anything, mock.MatchedBy(func(request boards.CreateBoardRequest) bool {
		return request.AccessPolicy == "" && request.Owner == ownerID
	})).Return(createdBoard, nil)

	rr := httptest.NewRecorder()
	s.createBoard(rr, req.Request())

	suite.Equal(http.StatusCreated, rr.Result().StatusCode)
}

func (suite *BoardTestSuite) TestImportBoard_DisallowedAccessPolicyReturnsBadRequestWithCode() {
	s := new(Server)
	boardMock := boards.NewMockBoardService(suite.T())
	s.boards = boardMock

	fixture := newImportBoardFixture()
	body, err := fixture.body(false)
	suite.Require().NoError(err)
	boardMock.EXPECT().Import(mock.Anything, fixture.ownerID, mock.Anything).Return(nil, policyNotAllowedError())

	rr := httptest.NewRecorder()
	s.importBoard(rr, importBoardRequest(fixture.ownerID, body))

	suite.Equal(http.StatusBadRequest, rr.Result().StatusCode)
	suite.Equal("ACCESS_POLICY_NOT_ALLOWED", suite.decodeError(rr)["code"])
}

func (suite *BoardTestSuite) TestUpdateBoard_DisallowedAccessPolicyReturnsBadRequestWithCode() {
	s := new(Server)
	boardMock := boards.NewMockBoardService(suite.T())
	s.boards = boardMock
	boardID := uuid.New()

	req := technical_helper.NewTestRequestBuilder("PUT", fmt.Sprintf("/%s", boardID), strings.NewReader(`{"accessPolicy": "BY_INVITE"}`)).
		AddToContext(identifiers.BoardIdentifier, boardID)
	boardMock.EXPECT().Update(mock.Anything, mock.Anything).Return(nil, policyNotAllowedError())

	rr := httptest.NewRecorder()
	s.updateBoard(rr, req.Request())

	suite.Equal(http.StatusBadRequest, rr.Result().StatusCode)
	suite.Equal("ACCESS_POLICY_NOT_ALLOWED", suite.decodeError(rr)["code"])
}

func (suite *BoardTestSuite) TestUpdateBoard_OtherBadRequestsKeepResponseWithoutCode() {
	s := new(Server)
	boardMock := boards.NewMockBoardService(suite.T())
	s.boards = boardMock
	boardID := uuid.New()

	req := technical_helper.NewTestRequestBuilder("PUT", fmt.Sprintf("/%s", boardID), strings.NewReader(`{"name": ""}`)).
		AddToContext(identifiers.BoardIdentifier, boardID)
	boardMock.EXPECT().Update(mock.Anything, mock.Anything).
		Return(nil, boards.CreateBoardError(boards.BadRequest, "name cannot be empty", errors.New("name cannot be empty")))

	rr := httptest.NewRecorder()
	s.updateBoard(rr, req.Request())

	suite.Equal(http.StatusBadRequest, rr.Result().StatusCode)
	suite.NotContains(suite.decodeError(rr), "code")
}
