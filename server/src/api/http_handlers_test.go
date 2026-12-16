package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/boardreactions"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/reactions"
	"scrumlr.io/server/sessionrequests"
	"scrumlr.io/server/votings"
	"uuid"
)

func handlerRequest(method, target, body string, contextValues ...any) *http.Request {
	request := httptest.NewRequest(method, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request = logger.InitTestLoggerRequest(request)
	ctx := request.Context()
	for i := 0; i < len(contextValues); i += 2 {
		ctx = context.WithValue(ctx, contextValues[i], contextValues[i+1])
	}
	return request.WithContext(ctx)
}

func TestGetReactionStatus200(t *testing.T) {
	reactionID := uuid.New()
	service := reactions.NewMockReactionService(t)
	service.EXPECT().Get(mock.Anything, reactionID).Return(&reactions.Reaction{ID: reactionID}, nil)

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).getReaction(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.ReactionIdentifier, reactionID))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestGetReactionStatus500(t *testing.T) {
	reactionID := uuid.New()
	service := reactions.NewMockReactionService(t)
	service.EXPECT().Get(mock.Anything, reactionID).Return(nil, errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).getReaction(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.ReactionIdentifier, reactionID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestGetReactionsStatus200(t *testing.T) {
	boardID := uuid.New()
	service := reactions.NewMockReactionService(t)
	service.EXPECT().GetAll(mock.Anything, boardID).Return([]*reactions.Reaction{}, nil)

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).getReactions(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestGetReactionsStatus500(t *testing.T) {
	boardID := uuid.New()
	service := reactions.NewMockReactionService(t)
	service.EXPECT().GetAll(mock.Anything, boardID).Return(nil, errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).getReactions(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestCreateReactionInvalidBody(t *testing.T) {
	server := &Server{reactions: reactions.NewMockReactionService(t)}
	recorder := httptest.NewRecorder()
	server.createReaction(recorder, handlerRequest(http.MethodPost, "/", "{",
		identifiers.BoardIdentifier, uuid.New(), identifiers.UserIdentifier, uuid.New()))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestCreateReactionStatus201(t *testing.T) {
	boardID, userID, noteID := uuid.New(), uuid.New(), uuid.New()
	reactionID := uuid.New()
	service := reactions.NewMockReactionService(t)
	service.EXPECT().Create(mock.Anything, reactions.ReactionCreateRequest{
		Board: boardID, User: userID, Note: noteID, ReactionType: "HEART",
	}).Return(&reactions.Reaction{ID: reactionID}, nil)

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).createReaction(recorder, handlerRequest(http.MethodPost, "/",
		`{"note":"`+noteID.String()+`","reactionType":"HEART"}`,
		identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID))

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusCreated)
	}
}

func TestCreateReactionStatus500(t *testing.T) {
	boardID, userID, noteID := uuid.New(), uuid.New(), uuid.New()
	service := reactions.NewMockReactionService(t)
	service.EXPECT().Create(mock.Anything, reactions.ReactionCreateRequest{
		Board: boardID, User: userID, Note: noteID, ReactionType: "HEART",
	}).Return(nil, errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).createReaction(recorder, handlerRequest(http.MethodPost, "/",
		`{"note":"`+noteID.String()+`","reactionType":"HEART"}`,
		identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestRemoveReactionStatus204(t *testing.T) {
	boardID, userID, reactionID := uuid.New(), uuid.New(), uuid.New()
	service := reactions.NewMockReactionService(t)
	service.EXPECT().Delete(mock.Anything, boardID, userID, reactionID).Return(nil)

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).removeReaction(recorder,
		handlerRequest(http.MethodDelete, "/", "", identifiers.BoardIdentifier, boardID,
			identifiers.UserIdentifier, userID, identifiers.ReactionIdentifier, reactionID))

	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusNoContent)
	}
}

func TestRemoveReactionStatus500(t *testing.T) {
	boardID, userID, reactionID := uuid.New(), uuid.New(), uuid.New()
	service := reactions.NewMockReactionService(t)
	service.EXPECT().Delete(mock.Anything, boardID, userID, reactionID).Return(errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).removeReaction(recorder,
		handlerRequest(http.MethodDelete, "/", "", identifiers.BoardIdentifier, boardID,
			identifiers.UserIdentifier, userID, identifiers.ReactionIdentifier, reactionID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestUpdateReactionInvalidBody(t *testing.T) {
	server := &Server{reactions: reactions.NewMockReactionService(t)}
	recorder := httptest.NewRecorder()
	server.updateReaction(recorder, handlerRequest(http.MethodPut, "/", "{",
		identifiers.BoardIdentifier, uuid.New(), identifiers.UserIdentifier, uuid.New(),
		identifiers.ReactionIdentifier, uuid.New()))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestUpdateReactionStatus200(t *testing.T) {
	boardID, userID, reactionID := uuid.New(), uuid.New(), uuid.New()
	service := reactions.NewMockReactionService(t)
	body := reactions.ReactionUpdateTypeRequest{ReactionType: "HEART"}
	service.EXPECT().Update(mock.Anything, boardID, userID, reactionID, body).
		Return(&reactions.Reaction{ID: reactionID}, nil)

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).updateReaction(recorder, handlerRequest(http.MethodPut, "/",
		`{"reactionType":"HEART"}`, identifiers.BoardIdentifier, boardID,
		identifiers.UserIdentifier, userID, identifiers.ReactionIdentifier, reactionID))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestUpdateReactionStatus500(t *testing.T) {
	boardID, userID, reactionID := uuid.New(), uuid.New(), uuid.New()
	service := reactions.NewMockReactionService(t)
	body := reactions.ReactionUpdateTypeRequest{ReactionType: "HEART"}
	service.EXPECT().Update(mock.Anything, boardID, userID, reactionID, body).
		Return(nil, errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{reactions: service}).updateReaction(recorder, handlerRequest(http.MethodPut, "/",
		`{"reactionType":"HEART"}`, identifiers.BoardIdentifier, boardID,
		identifiers.UserIdentifier, userID, identifiers.ReactionIdentifier, reactionID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestCreateBoardReactionStatus201(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	service := &boardReactionRecorder{}
	recorder := httptest.NewRecorder()
	(&Server{boardReactions: service}).createBoardReaction(recorder,
		handlerRequest(http.MethodPost, "/", `{"reactionType":"tada"}`,
			identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID))

	if recorder.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusCreated)
	}
	if service.board != boardID || service.body.User != userID {
		t.Fatalf("unexpected create request: board=%s user=%s", service.board, service.body.User)
	}
}

func TestCreateBoardReactionInvalidBody(t *testing.T) {
	server := &Server{boardReactions: &boardReactionRecorder{}}
	recorder := httptest.NewRecorder()
	server.createBoardReaction(recorder,
		handlerRequest(http.MethodPost, "/", "{",
			identifiers.BoardIdentifier, uuid.New(), identifiers.UserIdentifier, uuid.New()))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

type boardReactionRecorder struct {
	board uuid.UUID
	body  boardreactions.BoardReactionCreateRequest
}

func (recorder *boardReactionRecorder) Create(_ context.Context, board uuid.UUID, body boardreactions.BoardReactionCreateRequest) {
	recorder.board = board
	recorder.body = body
}

func TestGetBoardSessionRequestStatus200(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	service := sessionrequests.NewMockSessionRequestService(t)
	service.EXPECT().Get(mock.Anything, boardID, userID).
		Return(&sessionrequests.BoardSessionRequest{}, nil)

	request := handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID,
		identifiers.UserIdentifier, userID)
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("user", userID.String())
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
	recorder := httptest.NewRecorder()
	(&Server{sessionRequests: service}).getBoardSessionRequest(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestGetBoardSessionRequestInvalidUserID(t *testing.T) {
	request := handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, uuid.New(),
		identifiers.UserIdentifier, uuid.New())
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("user", "invalid")
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
	recorder := httptest.NewRecorder()
	(&Server{}).getBoardSessionRequest(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestGetBoardSessionRequestForbiddenForOtherUser(t *testing.T) {
	request := handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, uuid.New(),
		identifiers.UserIdentifier, uuid.New())
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("user", uuid.New().String())
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
	recorder := httptest.NewRecorder()
	(&Server{}).getBoardSessionRequest(recorder, request)

	if recorder.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestGetBoardSessionRequestStatus500(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	service := sessionrequests.NewMockSessionRequestService(t)
	service.EXPECT().Get(mock.Anything, boardID, userID).
		Return(nil, errors.New("failed"))

	request := handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID,
		identifiers.UserIdentifier, userID)
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("user", userID.String())
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
	recorder := httptest.NewRecorder()
	(&Server{sessionRequests: service}).getBoardSessionRequest(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestGetBoardSessionRequestsStatus200(t *testing.T) {
	boardID := uuid.New()
	service := sessionrequests.NewMockSessionRequestService(t)
	service.EXPECT().GetAll(mock.Anything, boardID, "PENDING").
		Return([]*sessionrequests.BoardSessionRequest{}, nil)

	recorder := httptest.NewRecorder()
	(&Server{sessionRequests: service}).getBoardSessionRequests(recorder,
		handlerRequest(http.MethodGet, "/?status=PENDING", "", identifiers.BoardIdentifier, boardID))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestGetBoardSessionRequestsStatus500(t *testing.T) {
	boardID := uuid.New()
	service := sessionrequests.NewMockSessionRequestService(t)
	service.EXPECT().GetAll(mock.Anything, boardID, "PENDING").
		Return(nil, errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{sessionRequests: service}).getBoardSessionRequests(recorder,
		handlerRequest(http.MethodGet, "/?status=PENDING", "", identifiers.BoardIdentifier, boardID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestUpdateBoardSessionRequestStatus200(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	service := sessionrequests.NewMockSessionRequestService(t)
	service.EXPECT().Update(mock.Anything, sessionrequests.BoardSessionRequestUpdate{
		Board: boardID, User: userID, Status: "ACCEPTED",
	}).Return(&sessionrequests.BoardSessionRequest{}, nil)

	request := handlerRequest(http.MethodPut, "/", `{"status":"ACCEPTED"}`, identifiers.BoardIdentifier, boardID)
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("user", userID.String())
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
	recorder := httptest.NewRecorder()
	(&Server{sessionRequests: service}).updateBoardSessionRequest(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestUpdateBoardSessionRequestInvalidUserID(t *testing.T) {
	request := handlerRequest(http.MethodPut, "/", `{"status":"ACCEPTED"}`, identifiers.BoardIdentifier, uuid.New())
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("user", "invalid")
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
	recorder := httptest.NewRecorder()
	(&Server{}).updateBoardSessionRequest(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestUpdateBoardSessionRequestInvalidBody(t *testing.T) {
	request := handlerRequest(http.MethodPut, "/", "{", identifiers.BoardIdentifier, uuid.New())
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("user", uuid.New().String())
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
	recorder := httptest.NewRecorder()
	(&Server{}).updateBoardSessionRequest(recorder, request)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestUpdateBoardSessionRequestStatus500(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	service := sessionrequests.NewMockSessionRequestService(t)
	service.EXPECT().Update(mock.Anything, sessionrequests.BoardSessionRequestUpdate{
		Board: boardID, User: userID, Status: "ACCEPTED",
	}).Return(nil, errors.New("failed"))

	request := handlerRequest(http.MethodPut, "/", `{"status":"ACCEPTED"}`, identifiers.BoardIdentifier, boardID)
	routeContext := chi.NewRouteContext()
	routeContext.URLParams.Add("user", userID.String())
	request = request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, routeContext))
	recorder := httptest.NewRecorder()
	(&Server{sessionRequests: service}).updateBoardSessionRequest(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestGetNotesStatus200(t *testing.T) {
	boardID := uuid.New()
	service := notes.NewMockNotesService(t)
	service.EXPECT().GetAll(mock.Anything, boardID).Return([]*notes.Note{}, nil)

	recorder := httptest.NewRecorder()
	(&Server{notes: service}).getNotes(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestGetNotesStatus500(t *testing.T) {
	boardID := uuid.New()
	service := notes.NewMockNotesService(t)
	service.EXPECT().GetAll(mock.Anything, boardID).Return(nil, errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{notes: service}).getNotes(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestGetVotesInvalidVotingFilter(t *testing.T) {
	server := &Server{votings: votings.NewMockVotingService(t)}
	recorder := httptest.NewRecorder()
	server.getVotes(recorder, handlerRequest(http.MethodGet, "/?voting=invalid", "",
		identifiers.BoardIdentifier, uuid.New(), identifiers.UserIdentifier, uuid.New()))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestGetVotesInvalidNoteFilter(t *testing.T) {
	server := &Server{votings: votings.NewMockVotingService(t)}
	recorder := httptest.NewRecorder()
	server.getVotes(recorder, handlerRequest(http.MethodGet, "/?note=invalid", "",
		identifiers.BoardIdentifier, uuid.New(), identifiers.UserIdentifier, uuid.New()))

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusBadRequest)
	}
}

func TestGetVotesStatus200(t *testing.T) {
	boardID, userID, votingID, noteID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	service := votings.NewMockVotingService(t)
	service.EXPECT().GetVotes(mock.Anything, boardID, mock.MatchedBy(func(filter votings.VoteFilter) bool {
		return filter.User != nil && *filter.User == userID &&
			filter.Voting != nil && *filter.Voting == votingID &&
			filter.Note != nil && *filter.Note == noteID
	})).Return([]*votings.Vote{}, nil)

	recorder := httptest.NewRecorder()
	(&Server{votings: service}).getVotes(recorder,
		handlerRequest(http.MethodGet, "/?voting="+votingID.String()+"&note="+noteID.String(), "",
			identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestGetVotesStatus500(t *testing.T) {
	boardID, userID := uuid.New(), uuid.New()
	service := votings.NewMockVotingService(t)
	service.EXPECT().GetVotes(mock.Anything, boardID, mock.MatchedBy(func(filter votings.VoteFilter) bool {
		return filter.User != nil && *filter.User == userID && filter.Voting == nil && filter.Note == nil
	})).Return(nil, errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{votings: service}).getVotes(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID, identifiers.UserIdentifier, userID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestGetVotingsStatus200(t *testing.T) {
	boardID := uuid.New()
	service := votings.NewMockVotingService(t)
	service.EXPECT().GetAll(mock.Anything, boardID).Return([]*votings.Voting{}, nil)

	recorder := httptest.NewRecorder()
	(&Server{votings: service}).getVotings(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID))

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
}

func TestGetVotingsStatus500(t *testing.T) {
	boardID := uuid.New()
	service := votings.NewMockVotingService(t)
	service.EXPECT().GetAll(mock.Anything, boardID).Return(nil, errors.New("failed"))

	recorder := httptest.NewRecorder()
	(&Server{votings: service}).getVotings(recorder,
		handlerRequest(http.MethodGet, "/", "", identifiers.BoardIdentifier, boardID))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}
