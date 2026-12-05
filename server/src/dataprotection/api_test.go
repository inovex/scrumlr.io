package dataprotection

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/adminlookup"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/role"
)

// dataProtectionRouter mounts the routes like the server does: /admin/users and /admin/boards.
func dataProtectionRouter(api *API) chi.Router {
	router := chi.NewRouter()
	router.Route("/admin/users", api.RegisterUserRoutes)
	router.Route("/admin/boards", api.RegisterBoardRoutes)
	return router
}

func newAPITest(t *testing.T) (chi.Router, *MockService) {
	t.Helper()
	service := NewMockService(t)
	return dataProtectionRouter(NewAPI(service)), service
}

func serve(router chi.Router, actor *uuid.UUID, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	if actor != nil {
		request = request.WithContext(context.WithValue(request.Context(), identifiers.UserIdentifier, *actor))
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func decodeObject(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body), response.Body.String())
	return body
}

func requireErrorCode(t *testing.T, response *httptest.ResponseRecorder, status int, code string) map[string]any {
	t.Helper()
	require.Equal(t, status, response.Code, response.Body.String())
	body := decodeObject(t, response)
	assert.Equal(t, code, body["code"])
	assert.NotEmpty(t, body["status"])
	return body
}

const deleteUserBody = `{"mode":"DELETE","planVersion":"v1","boards":[],"reasonCode":"DATA_SUBJECT_REQUEST"}`

func previewPath(id uuid.UUID) string { return "/admin/users/" + id.String() + "/deletion-preview" }
func userPath(id uuid.UUID) string    { return "/admin/users/" + id.String() }
func boardPath(id uuid.UUID) string   { return "/admin/boards/" + id.String() }
func ownerPath(id uuid.UUID) string   { return "/admin/boards/" + id.String() + "/owner" }

var sampleUserReceipt = func(user, board, newOwner uuid.UUID) auditlog.DeletionReceipt {
	return auditlog.DeletionReceipt{
		UserID: user, AccountType: "GITHUB", ProviderName: ptr("github"), DeletedAt: now, ActorLabel: "Grace Admin",
		ReasonCode: auditlog.ReasonDataSubjectRequest, TicketRef: ptr("DSR-118"),
		Counts:        auditlog.DeletionCounts{Notes: 4, Votes: 3, Reactions: 2, Templates: 1, ForeignVotesOnNotes: 5, ForeignReactionsOnNotes: 6},
		BoardsDeleted: []uuid.UUID{board}, BoardsTransferred: []auditlog.BoardTransfer{{ID: board, NewOwner: newOwner}},
		BoardsLeft: 2, BackupNotice: auditlog.BackupNotice{Key: BackupNoticeWithDays, Days: ptr(30)},
	}
}

func receiptJSON(auditID, user, board, newOwner uuid.UUID) string {
	return fmt.Sprintf(`{"auditId":%q,"userId":%q,"accountType":"GITHUB","providerName":"github","deletedAt":"2026-12-05T09:30:00Z",
		"actorLabel":"Grace Admin","reasonCode":"DATA_SUBJECT_REQUEST","ticketRef":"DSR-118",
		"counts":{"notes":4,"votes":3,"reactions":2,"templates":1,"foreignVotesOnNotes":5,"foreignReactionsOnNotes":6},
		"boardsDeleted":[%q],"boardsTransferred":[{"id":%q,"newOwner":%q}],"boardsLeft":2,
		"backupNotice":{"key":"Admin.UsersData.backupNotice.withDays","days":30}}`, auditID, user, board, board, newOwner)
}

// Authorization and ids

func TestAPI_RequestsWithoutSignedInUserAreUnauthorized(t *testing.T) {
	id := uuid.New()
	routes := []struct{ method, path, body string }{
		{http.MethodPost, previewPath(id), `{"mode":"DELETE"}`},
		{http.MethodDelete, userPath(id), deleteUserBody},
		{http.MethodDelete, boardPath(id), `{"reasonCode":"ABANDONED"}`},
		{http.MethodPut, ownerPath(id), fmt.Sprintf(`{"userId":%q}`, uuid.New())},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			router, _ := newAPITest(t) // no expectations: the service must not be called

			response := serve(router, nil, route.method, route.path, route.body)

			assert.Equal(t, http.StatusUnauthorized, response.Code)
		})
	}
}

func TestAPI_InvalidIdsAreRejected(t *testing.T) {
	actor := uuid.New()
	routes := []struct{ method, path, body string }{
		{http.MethodPost, "/admin/users/nope/deletion-preview", `{"mode":"DELETE"}`},
		{http.MethodDelete, "/admin/users/nope", deleteUserBody},
		{http.MethodDelete, "/admin/boards/nope", `{"reasonCode":"ABANDONED"}`},
		{http.MethodPut, "/admin/boards/nope/owner", fmt.Sprintf(`{"userId":%q}`, uuid.New())},
	}
	for _, route := range routes {
		t.Run(route.method+" "+route.path, func(t *testing.T) {
			router, _ := newAPITest(t)

			response := serve(router, &actor, route.method, route.path, route.body)

			requireErrorCode(t, response, http.StatusBadRequest, CodeInvalidID)
		})
	}
}

// POST /admin/users/{id}/deletion-preview

func TestAPI_PreviewMatchesContract(t *testing.T) {
	router, service := newAPITest(t)
	actor, user, board, moderator := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	service.EXPECT().PreviewUserDeletion(mock.Anything, actor, user).Return(DeletionPlan{
		PlanVersion: "abc",
		Counts:      PlanCounts{Notes: 1, Votes: 2, Reactions: 3, Templates: 4, Boards: 5, ForeignVotesOnNotes: 6, ForeignReactionsOnNotes: 7},
		SoleOwnerBoards: []SoleOwnerBoard{{ID: board, Name: nil, ParticipantCount: 2, Candidates: []Candidate{
			{ID: moderator, Name: "Mo", Role: role.ModeratorRole, AccountType: common.Google},
		}}},
		BackupNotice: auditlog.BackupNotice{Key: BackupNoticeGeneral},
	}, nil)

	response := serve(router, &actor, http.MethodPost, previewPath(user), `{"mode":"DELETE"}`)

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, fmt.Sprintf(`{"planVersion":"abc",
		"counts":{"notes":1,"votes":2,"reactions":3,"templates":4,"boards":5,"foreignVotesOnNotes":6,"foreignReactionsOnNotes":7},
		"soleOwnerBoards":[{"id":%q,"name":null,"participantCount":2,"candidates":[{"id":%q,"name":"Mo","role":"MODERATOR","accountType":"GOOGLE"}]}],
		"backupNotice":{"key":"Admin.UsersData.backupNotice.general","days":null}}`, board, moderator), response.Body.String())
}

func TestAPI_PreviewWithoutSoleOwnerBoardsHasAnEmptyList(t *testing.T) {
	router, service := newAPITest(t)
	actor, user := uuid.New(), uuid.New()
	service.EXPECT().PreviewUserDeletion(mock.Anything, actor, user).
		Return(DeletionPlan{PlanVersion: "abc", SoleOwnerBoards: []SoleOwnerBoard{}, BackupNotice: auditlog.BackupNotice{Key: BackupNoticeGeneral}}, nil)

	response := serve(router, &actor, http.MethodPost, previewPath(user), `{"mode":"DELETE"}`)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, []any{}, decodeObject(t, response)["soleOwnerBoards"])
}

func TestAPI_PreviewOfAnonymizationIsNotSupported(t *testing.T) {
	router, _ := newAPITest(t)
	actor := uuid.New()

	response := serve(router, &actor, http.MethodPost, previewPath(uuid.New()), `{"mode":"ANONYMIZE"}`)

	requireErrorCode(t, response, http.StatusNotImplemented, CodeModeNotSupported)
}

func TestAPI_PreviewRejectsInvalidBodies(t *testing.T) {
	bodies := map[string]string{
		"no body":       ``,
		"no mode":       `{}`,
		"unknown mode":  `{"mode":"ERASE"}`,
		"unknown field": `{"mode":"DELETE","force":true}`,
		"not json":      `mode=DELETE`,
		"too large":     `{"mode":"DELETE","x":"` + strings.Repeat("a", MaxBodyBytes) + `"}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			router, _ := newAPITest(t)
			actor := uuid.New()

			response := serve(router, &actor, http.MethodPost, previewPath(uuid.New()), body)

			requireErrorCode(t, response, http.StatusBadRequest, CodeInvalidRequest)
		})
	}
}

func TestAPI_PreviewErrorsCarryTheirCodes(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{ErrUserNotFound, http.StatusNotFound, CodeUserNotFound},
		{ErrSelfDeletion, http.StatusUnprocessableEntity, CodeSelfDeletion},
		{ErrUserIsAdmin, http.StatusUnprocessableEntity, CodeUserIsAdmin},
		{fmt.Errorf("wrapped: %w", ErrUserIsAdmin), http.StatusUnprocessableEntity, CodeUserIsAdmin},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			router, service := newAPITest(t)
			actor, user := uuid.New(), uuid.New()
			service.EXPECT().PreviewUserDeletion(mock.Anything, actor, user).Return(DeletionPlan{}, c.err)

			response := serve(router, &actor, http.MethodPost, previewPath(user), `{"mode":"DELETE"}`)

			requireErrorCode(t, response, c.status, c.code)
		})
	}
}

func TestAPI_PreviewOfDeletedUserCarriesTheReceipt(t *testing.T) {
	router, service := newAPITest(t)
	actor, user, board, newOwner, auditID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	service.EXPECT().PreviewUserDeletion(mock.Anything, actor, user).
		Return(DeletionPlan{}, &UserAlreadyDeletedError{Receipt: DeletionReceipt{AuditID: auditID, DeletionReceipt: sampleUserReceipt(user, board, newOwner)}})

	response := serve(router, &actor, http.MethodPost, previewPath(user), `{"mode":"DELETE"}`)

	body := requireErrorCode(t, response, http.StatusGone, CodeUserAlreadyDeleted)
	receipt, err := json.Marshal(body["receipt"])
	require.NoError(t, err)
	assert.JSONEq(t, receiptJSON(auditID, user, board, newOwner), string(receipt))
}

// DELETE /admin/users/{id}

func TestAPI_DeleteUserPassesTheRequestAndAnswersWithTheReceipt(t *testing.T) {
	router, service := newAPITest(t)
	actor, user, solo, team, newOwner, auditID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	service.EXPECT().DeleteUser(mock.Anything, actor, user, UserDeletion{
		PlanVersion: "v1",
		Boards: []BoardDecision{
			{ID: solo, Action: ActionDeleteBoard},
			{ID: team, Action: ActionTransfer, NewOwner: &newOwner},
		},
		ReasonCode: auditlog.ReasonAbuse,
		TicketRef:  ptr("DSR-118"),
	}).Return(DeletionReceipt{AuditID: auditID, DeletionReceipt: sampleUserReceipt(user, team, newOwner)}, nil)

	response := serve(router, &actor, http.MethodDelete, userPath(user), fmt.Sprintf(`{"mode":"DELETE","planVersion":"v1",
		"boards":[{"id":%q,"action":"DELETE_BOARD"},{"id":%q,"action":"TRANSFER","newOwner":%q}],
		"reasonCode":"ABUSE","ticketRef":"  DSR-118 "}`, solo, team, newOwner))

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, receiptJSON(auditID, user, team, newOwner), response.Body.String())
}

func TestAPI_DeleteUserWithoutTicketPassesNoTicket(t *testing.T) {
	router, service := newAPITest(t)
	actor, user := uuid.New(), uuid.New()
	service.EXPECT().DeleteUser(mock.Anything, actor, user, UserDeletion{PlanVersion: "v1", Boards: []BoardDecision{}, ReasonCode: auditlog.ReasonDataSubjectRequest}).
		Return(DeletionReceipt{}, nil)

	response := serve(router, &actor, http.MethodDelete, userPath(user), deleteUserBody)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAPI_DeleteUserRejectsInvalidBodies(t *testing.T) {
	board := uuid.New()
	cases := []struct {
		name, body, code string
	}{
		{"no body", ``, CodeInvalidRequest},
		{"unknown field", `{"mode":"DELETE","planVersion":"v1","boards":[],"reasonCode":"OTHER","comment":"x"}`, CodeInvalidRequest},
		{"no mode", `{"planVersion":"v1","boards":[],"reasonCode":"OTHER"}`, CodeInvalidRequest},
		{"no plan version", `{"mode":"DELETE","boards":[],"reasonCode":"OTHER"}`, CodeInvalidRequest},
		{"unknown action", fmt.Sprintf(`{"mode":"DELETE","planVersion":"v1","boards":[{"id":%q,"action":"KEEP"}],"reasonCode":"OTHER"}`, board), CodeInvalidRequest},
		{"invalid board id", `{"mode":"DELETE","planVersion":"v1","boards":[{"id":"nope","action":"DELETE_BOARD"}],"reasonCode":"OTHER"}`, CodeInvalidRequest},
		{"invalid new owner", fmt.Sprintf(`{"mode":"DELETE","planVersion":"v1","boards":[{"id":%q,"action":"TRANSFER","newOwner":"nope"}],"reasonCode":"OTHER"}`, board), CodeInvalidRequest},
		{"too large", `{"mode":"DELETE","planVersion":"` + strings.Repeat("a", MaxUserDeletionBodyBytes) + `","boards":[],"reasonCode":"OTHER"}`, CodeInvalidRequest},
		{"no reason", `{"mode":"DELETE","planVersion":"v1","boards":[]}`, CodeInvalidReason},
		{"unknown reason", `{"mode":"DELETE","planVersion":"v1","boards":[],"reasonCode":"BORED"}`, CodeInvalidReason},
		{"abandoned is only for boards", `{"mode":"DELETE","planVersion":"v1","boards":[],"reasonCode":"ABANDONED"}`, CodeInvalidReason},
		{"empty ticket", `{"mode":"DELETE","planVersion":"v1","boards":[],"reasonCode":"OTHER","ticketRef":"   "}`, CodeInvalidTicketRef},
		{"long ticket", `{"mode":"DELETE","planVersion":"v1","boards":[],"reasonCode":"OTHER","ticketRef":"` + strings.Repeat("x", 65) + `"}`, CodeInvalidTicketRef},
		{"ticket with control characters", `{"mode":"DELETE","planVersion":"v1","boards":[],"reasonCode":"OTHER","ticketRef":"DSR\n118"}`, CodeInvalidTicketRef},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			router, _ := newAPITest(t)
			actor := uuid.New()

			response := serve(router, &actor, http.MethodDelete, userPath(uuid.New()), c.body)

			requireErrorCode(t, response, http.StatusBadRequest, c.code)
		})
	}
}

func TestAPI_DeleteUserAcceptsTicketsOfSixtyFourCharacters(t *testing.T) {
	router, service := newAPITest(t)
	actor, user := uuid.New(), uuid.New()
	ticket := strings.Repeat("ü", 64)
	service.EXPECT().DeleteUser(mock.Anything, actor, user, mock.MatchedBy(func(request UserDeletion) bool {
		return request.TicketRef != nil && *request.TicketRef == ticket
	})).Return(DeletionReceipt{}, nil)

	response := serve(router, &actor, http.MethodDelete, userPath(user),
		`{"mode":"DELETE","planVersion":"v1","boards":[],"reasonCode":"OTHER","ticketRef":"`+ticket+`"}`)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAPI_DeleteUserByAnonymizationIsNotSupported(t *testing.T) {
	router, _ := newAPITest(t)
	actor := uuid.New()

	response := serve(router, &actor, http.MethodDelete, userPath(uuid.New()),
		`{"mode":"ANONYMIZE","planVersion":"v1","boards":[],"reasonCode":"OTHER"}`)

	requireErrorCode(t, response, http.StatusNotImplemented, CodeModeNotSupported)
}

func TestAPI_DeleteUserErrorsCarryTheirCodes(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{ErrUserNotFound, http.StatusNotFound, CodeUserNotFound},
		{ErrSelfDeletion, http.StatusUnprocessableEntity, CodeSelfDeletion},
		{ErrUserIsAdmin, http.StatusUnprocessableEntity, CodeUserIsAdmin},
		{ErrBoardDecisionMissing, http.StatusUnprocessableEntity, CodeBoardDecisionMissing},
		{ErrInvalidNewOwner, http.StatusUnprocessableEntity, CodeInvalidNewOwner},
		{ErrModeNotSupported, http.StatusNotImplemented, CodeModeNotSupported},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			router, service := newAPITest(t)
			actor, user := uuid.New(), uuid.New()
			service.EXPECT().DeleteUser(mock.Anything, actor, user, mock.Anything).Return(DeletionReceipt{}, c.err)

			response := serve(router, &actor, http.MethodDelete, userPath(user), deleteUserBody)

			requireErrorCode(t, response, c.status, c.code)
		})
	}
}

func TestAPI_DeleteUserWithOutdatedPlanCarriesTheCurrentPlan(t *testing.T) {
	router, service := newAPITest(t)
	actor, user, board := uuid.New(), uuid.New(), uuid.New()
	service.EXPECT().DeleteUser(mock.Anything, actor, user, mock.Anything).Return(DeletionReceipt{}, &PlanOutdatedError{CurrentPlan: DeletionPlan{
		PlanVersion:     "v2",
		SoleOwnerBoards: []SoleOwnerBoard{{ID: board, ParticipantCount: 1, Candidates: []Candidate{}}},
		BackupNotice:    auditlog.BackupNotice{Key: BackupNoticeGeneral},
	}})

	response := serve(router, &actor, http.MethodDelete, userPath(user), deleteUserBody)

	body := requireErrorCode(t, response, http.StatusConflict, CodeDeletionPlanOutdated)
	plan, err := json.Marshal(body["currentPlan"])
	require.NoError(t, err)
	assert.JSONEq(t, fmt.Sprintf(`{"planVersion":"v2",
		"counts":{"notes":0,"votes":0,"reactions":0,"templates":0,"boards":0,"foreignVotesOnNotes":0,"foreignReactionsOnNotes":0},
		"soleOwnerBoards":[{"id":%q,"name":null,"participantCount":1,"candidates":[]}],
		"backupNotice":{"key":"Admin.UsersData.backupNotice.general","days":null}}`, board), string(plan))
}

func TestAPI_DeleteUserTwiceCarriesTheReceipt(t *testing.T) {
	router, service := newAPITest(t)
	actor, user, board, newOwner, auditID := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	service.EXPECT().DeleteUser(mock.Anything, actor, user, mock.Anything).
		Return(DeletionReceipt{}, &UserAlreadyDeletedError{Receipt: DeletionReceipt{AuditID: auditID, DeletionReceipt: sampleUserReceipt(user, board, newOwner)}})

	response := serve(router, &actor, http.MethodDelete, userPath(user), deleteUserBody)

	body := requireErrorCode(t, response, http.StatusGone, CodeUserAlreadyDeleted)
	receipt, err := json.Marshal(body["receipt"])
	require.NoError(t, err)
	assert.JSONEq(t, receiptJSON(auditID, user, board, newOwner), string(receipt))
}

func TestAPI_UnexpectedErrorsAreInternalWithoutDetails(t *testing.T) {
	router, service := newAPITest(t)
	actor, user := uuid.New(), uuid.New()
	service.EXPECT().DeleteUser(mock.Anything, actor, user, mock.Anything).Return(DeletionReceipt{}, fmt.Errorf("pq: secret detail"))

	response := serve(router, &actor, http.MethodDelete, userPath(user), deleteUserBody)

	assert.Equal(t, http.StatusInternalServerError, response.Code)
	assert.NotContains(t, response.Body.String(), "secret detail")
}

// DELETE /admin/boards/{id}

func TestAPI_DeleteBoardPassesTheRequestAndAnswersWithTheReceipt(t *testing.T) {
	router, service := newAPITest(t)
	actor, board, auditID := uuid.New(), uuid.New(), uuid.New()
	service.EXPECT().DeleteBoard(mock.Anything, actor, board, BoardDeletion{ReasonCode: auditlog.ReasonAbandoned, TicketRef: ptr("OPS-7")}).
		Return(BoardDeletionReceipt{AuditID: auditID, BoardDeletionReceipt: auditlog.BoardDeletionReceipt{
			BoardID: board, DeletedAt: now, ActorLabel: "Grace Admin", ReasonCode: auditlog.ReasonAbandoned, TicketRef: ptr("OPS-7"),
			Counts: auditlog.BoardDeletionCounts{Notes: 7, Participants: 3}, BackupNotice: auditlog.BackupNotice{Key: BackupNoticeGeneral},
		}}, nil)

	response := serve(router, &actor, http.MethodDelete, boardPath(board), `{"reasonCode":"ABANDONED","ticketRef":"OPS-7 "}`)

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, fmt.Sprintf(`{"auditId":%q,"boardId":%q,"deletedAt":"2026-12-05T09:30:00Z","actorLabel":"Grace Admin",
		"reasonCode":"ABANDONED","ticketRef":"OPS-7","counts":{"notes":7,"participants":3},
		"backupNotice":{"key":"Admin.UsersData.backupNotice.general","days":null}}`, auditID, board), response.Body.String())
}

func TestAPI_DeleteBoardAcceptsEveryReason(t *testing.T) {
	for _, reason := range []string{auditlog.ReasonDataSubjectRequest, auditlog.ReasonAbuse, auditlog.ReasonOther, auditlog.ReasonAbandoned} {
		t.Run(reason, func(t *testing.T) {
			router, service := newAPITest(t)
			actor, board := uuid.New(), uuid.New()
			service.EXPECT().DeleteBoard(mock.Anything, actor, board, BoardDeletion{ReasonCode: reason}).Return(BoardDeletionReceipt{}, nil)

			response := serve(router, &actor, http.MethodDelete, boardPath(board), `{"reasonCode":"`+reason+`"}`)

			assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
		})
	}
}

func TestAPI_DeleteBoardRejectsInvalidBodies(t *testing.T) {
	cases := []struct{ name, body, code string }{
		{"no body", ``, CodeInvalidRequest},
		{"unknown field", `{"reasonCode":"OTHER","name":"x"}`, CodeInvalidRequest},
		{"no reason", `{}`, CodeInvalidReason},
		{"unknown reason", `{"reasonCode":"BORED"}`, CodeInvalidReason},
		{"long ticket", `{"reasonCode":"OTHER","ticketRef":"` + strings.Repeat("x", 65) + `"}`, CodeInvalidTicketRef},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			router, _ := newAPITest(t)
			actor := uuid.New()

			response := serve(router, &actor, http.MethodDelete, boardPath(uuid.New()), c.body)

			requireErrorCode(t, response, http.StatusBadRequest, c.code)
		})
	}
}

func TestAPI_DeleteBoardErrorsCarryTheirCodes(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		router, service := newAPITest(t)
		actor, board := uuid.New(), uuid.New()
		service.EXPECT().DeleteBoard(mock.Anything, actor, board, mock.Anything).Return(BoardDeletionReceipt{}, ErrBoardNotFound)

		response := serve(router, &actor, http.MethodDelete, boardPath(board), `{"reasonCode":"OTHER"}`)

		requireErrorCode(t, response, http.StatusNotFound, CodeBoardNotFound)
	})
	t.Run("already deleted", func(t *testing.T) {
		router, service := newAPITest(t)
		actor, board, auditID := uuid.New(), uuid.New(), uuid.New()
		service.EXPECT().DeleteBoard(mock.Anything, actor, board, mock.Anything).Return(BoardDeletionReceipt{}, &BoardAlreadyDeletedError{
			Receipt: BoardDeletionReceipt{AuditID: auditID, BoardDeletionReceipt: auditlog.BoardDeletionReceipt{BoardID: board, DeletedAt: now, ReasonCode: auditlog.ReasonOther}},
		})

		response := serve(router, &actor, http.MethodDelete, boardPath(board), `{"reasonCode":"OTHER"}`)

		body := requireErrorCode(t, response, http.StatusGone, CodeBoardAlreadyDeleted)
		receipt, ok := body["receipt"].(map[string]any)
		require.True(t, ok, response.Body.String())
		assert.Equal(t, auditID.String(), receipt["auditId"])
		assert.Equal(t, board.String(), receipt["boardId"])
	})
}

// PUT /admin/boards/{id}/owner

func TestAPI_TransferOwnershipPassesTheRequestAndAnswersWithTheBoard(t *testing.T) {
	router, service := newAPITest(t)
	actor, board, user := uuid.New(), uuid.New(), uuid.New()
	service.EXPECT().TransferOwnership(mock.Anything, actor, board, OwnerTransfer{
		UserID: user, PreviousOwner: ptr(auditlog.PreviousOwnerRemove), TicketRef: ptr("REQ-3"),
	}).Return(adminlookup.BoardSummary{
		ID: board, Name: ptr("Retro"), CreatedAt: now, LastModifiedAt: now, AccessPolicy: boards.Public, ParticipantCount: 3,
		Owner: &adminlookup.UserRef{ID: user, Name: "Mo", AccountType: common.Google},
	}, nil)

	response := serve(router, &actor, http.MethodPut, ownerPath(board),
		fmt.Sprintf(`{"userId":%q,"previousOwner":"REMOVE","ticketRef":"REQ-3"}`, user))

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, fmt.Sprintf(`{"id":%q,"name":"Retro","createdAt":"2026-12-05T09:30:00Z","lastModifiedAt":"2026-12-05T09:30:00Z",
		"accessPolicy":"PUBLIC","participantCount":3,"owner":{"id":%q,"name":"Mo","accountType":"GOOGLE"}}`, board, user), response.Body.String())
}

func TestAPI_TransferOwnershipWithoutPreviousOwnerHandlingLeavesItToTheService(t *testing.T) {
	router, service := newAPITest(t)
	actor, board, user := uuid.New(), uuid.New(), uuid.New()
	service.EXPECT().TransferOwnership(mock.Anything, actor, board, OwnerTransfer{UserID: user}).Return(adminlookup.BoardSummary{}, ErrPreviousOwnerRequired)

	response := serve(router, &actor, http.MethodPut, ownerPath(board), fmt.Sprintf(`{"userId":%q}`, user))

	requireErrorCode(t, response, http.StatusBadRequest, CodePreviousOwnerRequired)
}

func TestAPI_TransferOwnershipRejectsInvalidBodies(t *testing.T) {
	user := uuid.New()
	cases := []struct{ name, body, code string }{
		{"no body", ``, CodeInvalidRequest},
		{"no user", `{"previousOwner":"REMOVE"}`, CodeInvalidRequest},
		{"invalid user", `{"userId":"nope"}`, CodeInvalidRequest},
		{"unknown previous owner handling", fmt.Sprintf(`{"userId":%q,"previousOwner":"KEEP"}`, user), CodeInvalidRequest},
		{"unknown field", fmt.Sprintf(`{"userId":%q,"role":"OWNER"}`, user), CodeInvalidRequest},
		{"long ticket", fmt.Sprintf(`{"userId":%q,"ticketRef":"%s"}`, user, strings.Repeat("x", 65)), CodeInvalidTicketRef},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			router, _ := newAPITest(t)
			actor := uuid.New()

			response := serve(router, &actor, http.MethodPut, ownerPath(uuid.New()), c.body)

			requireErrorCode(t, response, http.StatusBadRequest, c.code)
		})
	}
}

func TestAPI_TransferOwnershipErrorsCarryTheirCodes(t *testing.T) {
	cases := []struct {
		err    error
		status int
		code   string
	}{
		{ErrBoardNotFound, http.StatusNotFound, CodeBoardNotFound},
		{ErrNotAParticipant, http.StatusUnprocessableEntity, CodeNotAParticipant},
		{ErrAlreadyOwner, http.StatusUnprocessableEntity, CodeAlreadyOwner},
		{ErrPreviousOwnerRequired, http.StatusBadRequest, CodePreviousOwnerRequired},
	}
	for _, c := range cases {
		t.Run(c.code, func(t *testing.T) {
			router, service := newAPITest(t)
			actor, board, user := uuid.New(), uuid.New(), uuid.New()
			service.EXPECT().TransferOwnership(mock.Anything, actor, board, mock.Anything).Return(adminlookup.BoardSummary{}, c.err)

			response := serve(router, &actor, http.MethodPut, ownerPath(board), fmt.Sprintf(`{"userId":%q,"previousOwner":"DEMOTE_TO_MODERATOR"}`, user))

			requireErrorCode(t, response, c.status, c.code)
		})
	}
}

func TestAPI_DeleteUserAcceptsTwoHundredBoardDecisions(t *testing.T) {
	router, service := newAPITest(t)
	actor, user := uuid.New(), uuid.New()
	decisions := make([]string, 0, 200)
	for range 200 {
		decisions = append(decisions, fmt.Sprintf(`{"id":%q,"action":"TRANSFER","newOwner":%q}`, uuid.New(), uuid.New()))
	}
	body := `{"mode":"DELETE","planVersion":"v1","boards":[` + strings.Join(decisions, ",") + `],"reasonCode":"OTHER"}`
	require.Greater(t, len(body), MaxBodyBytes, "more than the limit of the other endpoints")
	service.EXPECT().DeleteUser(mock.Anything, actor, user, mock.MatchedBy(func(request UserDeletion) bool { return len(request.Boards) == 200 })).
		Return(DeletionReceipt{}, nil)

	response := serve(router, &actor, http.MethodDelete, userPath(user), body)

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAPI_OtherEndpointsKeepTheSmallBodyLimit(t *testing.T) {
	large := strings.Repeat("a", MaxBodyBytes)
	routes := []struct{ method, path, body string }{
		{http.MethodDelete, boardPath(uuid.New()), `{"reasonCode":"OTHER","ticketRef":"` + large + `"}`},
		{http.MethodPut, ownerPath(uuid.New()), fmt.Sprintf(`{"userId":%q,"ticketRef":"%s"}`, uuid.New(), large)},
	}
	for _, route := range routes {
		t.Run(route.method, func(t *testing.T) {
			router, _ := newAPITest(t)
			actor := uuid.New()

			response := serve(router, &actor, route.method, route.path, route.body)

			requireErrorCode(t, response, http.StatusBadRequest, CodeInvalidRequest)
		})
	}
}

func TestAPI_LockTimeoutsAreUnavailableWithoutDetails(t *testing.T) {
	router, service := newAPITest(t)
	actor, board := uuid.New(), uuid.New()
	service.EXPECT().DeleteBoard(mock.Anything, actor, board, mock.Anything).Return(BoardDeletionReceipt{}, fmt.Errorf("pq: secret detail: %w", ErrLockTimeout))

	response := serve(router, &actor, http.MethodDelete, boardPath(board), `{"reasonCode":"OTHER"}`)

	assert.Equal(t, http.StatusServiceUnavailable, response.Code)
	assert.NotContains(t, response.Body.String(), "secret detail")
}
