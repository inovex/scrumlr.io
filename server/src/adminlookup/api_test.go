package adminlookup

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
	"time"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// lookupRouter mounts the routes like the server does: /admin/users and /admin/boards.
func lookupRouter(api *API) chi.Router {
	router := chi.NewRouter()
	router.Route("/admin/users", api.RegisterUserRoutes)
	router.Route("/admin/boards", api.RegisterBoardRoutes)
	return router
}

func newAPITest(t *testing.T) (chi.Router, *MockService) {
	t.Helper()
	service := NewMockService(t)
	return lookupRouter(NewAPI(service)), service
}

func serve(router chi.Router, actor *uuid.UUID, path string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if actor != nil {
		request = request.WithContext(context.WithValue(request.Context(), identifiers.UserIdentifier, *actor))
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func serveAsAdmin(router chi.Router, path string) *httptest.ResponseRecorder {
	actor := uuid.New()
	return serve(router, &actor, path)
}

func decodeObject(t *testing.T, response *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var body map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body), response.Body.String())
	return body
}

func keysOf(object map[string]any) []string {
	keys := make([]string, 0, len(object))
	for key := range object {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sorted(keys ...string) []string {
	sort.Strings(keys)
	return keys
}

func requireErrorCode(t *testing.T, response *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	require.Equal(t, status, response.Code, response.Body.String())
	assert.Equal(t, code, decodeObject(t, response)["code"])
}

func searchPath(query string, extra ...string) string {
	values := url.Values{"query": {query}}
	for i := 0; i+1 < len(extra); i += 2 {
		values.Set(extra[i], extra[i+1])
	}
	return "/admin/users?" + values.Encode()
}

var created = time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)

// Authorization of the acting admin

func TestAPI_RequestsWithoutSignedInUserAreUnauthorized(t *testing.T) {
	id := uuid.New().String()
	for _, path := range []string{
		searchPath("Ada"),
		"/admin/users/" + id,
		"/admin/users/" + id + "/boards",
		"/admin/boards?query=" + id,
		"/admin/boards?orphaned=true",
		"/admin/boards/" + id,
		"/admin/boards/" + id + "/participants",
	} {
		t.Run(path, func(t *testing.T) {
			router, _ := newAPITest(t) // no expectations: the service must not be called

			response := serve(router, nil, path)

			assert.Equal(t, http.StatusUnauthorized, response.Code)
		})
	}
}

// GET /admin/users

func TestAPI_SearchMatchesContract(t *testing.T) {
	router, service := newAPITest(t)
	actor := uuid.New()
	hitID := uuid.New()
	service.EXPECT().SearchUsers(mock.Anything, actor, SearchQuery{Kind: QueryByName, NamePrefix: "Ada"}).Return(SearchResult{
		Users: []UserHit{{
			ID: hitID, Name: "Ada", AccountType: common.TypeOIDC, ProviderName: ptr("company-sso"), CreatedAt: created,
			BoardCount: 3, InstanceRole: users.InstanceRoleUser, MatchedBy: MatchedByName,
		}},
	}, nil)

	response := serve(router, &actor, searchPath("Ada"))

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"users":[{"id":"`+hitID.String()+`","name":"Ada","accountType":"OIDC","providerName":"company-sso",
		"createdAt":"2025-01-02T03:04:05Z","boardCount":3,"instanceRole":"USER","matchedBy":"name"}],
		"boardMatch":null,"truncated":false}`, response.Body.String())
}

func TestAPI_SearchHitOfAnonymousUserHasNoProviderName(t *testing.T) {
	router, service := newAPITest(t)
	id := uuid.New()
	service.EXPECT().SearchUsers(mock.Anything, mock.Anything, mock.Anything).Return(SearchResult{
		Users: []UserHit{{ID: id, Name: "Anonymous Owl", AccountType: common.Anonymous, CreatedAt: created, InstanceRole: users.InstanceRoleUser, MatchedBy: MatchedByID}},
	}, nil)

	response := serveAsAdmin(router, searchPath(id.String()))

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	hit := decodeObject(t, response)["users"].([]any)[0].(map[string]any)
	assert.Contains(t, hit, "providerName")
	assert.Nil(t, hit["providerName"])
	assert.Equal(t, float64(0), hit["boardCount"], "a user without boards has 0 boards")
}

func TestAPI_SearchHitsCarryNoAvatarAndNoSubject(t *testing.T) {
	router, service := newAPITest(t)
	service.EXPECT().SearchUsers(mock.Anything, mock.Anything, mock.Anything).Return(SearchResult{
		Users: []UserHit{{ID: uuid.New(), Name: "Ada", AccountType: common.Google, ProviderName: ptr("google"), CreatedAt: created, MatchedBy: MatchedByProviderSubject}},
	}, nil)

	response := serveAsAdmin(router, searchPath("sub:108234567890123456789"))

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	hit := decodeObject(t, response)["users"].([]any)[0].(map[string]any)
	assert.Equal(t, sorted("id", "name", "accountType", "providerName", "createdAt", "boardCount", "instanceRole", "matchedBy"), keysOf(hit))
	assert.NotContains(t, response.Body.String(), "108234567890123456789")
}

func TestAPI_SearchInterpretsTheTerm(t *testing.T) {
	id := uuid.New()
	tests := []struct {
		name     string
		path     string
		expected SearchQuery
	}{
		{name: "uuid", path: searchPath(id.String()), expected: SearchQuery{Kind: QueryByID, ID: id}},
		{name: "board link", path: searchPath("https://scrumlr.example.org/board/" + id.String()), expected: SearchQuery{Kind: QueryByBoardLink, ID: id}},
		{name: "subject", path: searchPath("sub:4711"), expected: SearchQuery{Kind: QueryBySubject, Subject: "4711"}},
		{name: "name with wildcards", path: searchPath("50%_"), expected: SearchQuery{Kind: QueryByName, NamePrefix: "50%_"}},
		{name: "account type filter", path: searchPath("Ada", "accountType", "GITHUB"), expected: SearchQuery{Kind: QueryByName, NamePrefix: "Ada", AccountType: ptr(common.GitHub)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, service := newAPITest(t)
			service.EXPECT().SearchUsers(mock.Anything, mock.Anything, tt.expected).Return(SearchResult{Users: []UserHit{}}, nil)

			response := serveAsAdmin(router, tt.path)

			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		})
	}
}

func TestAPI_SearchOfBoardIDAnswersWithTheBoard(t *testing.T) {
	router, service := newAPITest(t)
	boardID := uuid.New()
	service.EXPECT().SearchUsers(mock.Anything, mock.Anything, SearchQuery{Kind: QueryByID, ID: boardID}).
		Return(SearchResult{Users: []UserHit{}, BoardMatch: &BoardRef{ID: boardID, Name: nil}}, nil)

	response := serveAsAdmin(router, searchPath(boardID.String()))

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"users":[],"boardMatch":{"id":"`+boardID.String()+`","name":null},"truncated":false}`, response.Body.String())
}

func TestAPI_SearchWithoutHitsIsAnEmptyList(t *testing.T) {
	router, service := newAPITest(t)
	service.EXPECT().SearchUsers(mock.Anything, mock.Anything, mock.Anything).Return(SearchResult{Users: []UserHit{}}, nil)

	response := serveAsAdmin(router, searchPath(uuid.New().String()))

	require.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{"users":[],"boardMatch":null,"truncated":false}`, response.Body.String())
}

func TestAPI_SearchShowsThatTheResultIsTruncated(t *testing.T) {
	router, service := newAPITest(t)
	service.EXPECT().SearchUsers(mock.Anything, mock.Anything, mock.Anything).Return(SearchResult{Users: []UserHit{}, Truncated: true}, nil)

	response := serveAsAdmin(router, searchPath("Ada"))

	require.Equal(t, http.StatusOK, response.Code)
	assert.Equal(t, true, decodeObject(t, response)["truncated"])
}

func TestAPI_SearchWithTooShortNameIsBadRequest(t *testing.T) {
	for _, path := range []string{"/admin/users", searchPath(""), searchPath("Ad"), searchPath("  Äb ")} {
		t.Run(path, func(t *testing.T) {
			router, _ := newAPITest(t) // the service is not called, so nothing is audited

			response := serveAsAdmin(router, path)

			requireErrorCode(t, response, http.StatusBadRequest, CodeQueryTooShort)
		})
	}
}

func TestAPI_SubjectSearchWithoutSubjectIsBadRequest(t *testing.T) {
	for _, path := range []string{searchPath("sub:"), searchPath("sub:   ")} {
		t.Run(path, func(t *testing.T) {
			router, _ := newAPITest(t) // the service is not called, so nothing is searched or audited

			response := serveAsAdmin(router, path)

			requireErrorCode(t, response, http.StatusBadRequest, CodeQueryTooShort)
		})
	}
}

func TestAPI_SearchWithControlCharactersIsBadRequest(t *testing.T) {
	for _, path := range []string{searchPath("Ada\x00"), searchPath("sub:47\x0011"), searchPath("Ada\nLovelace")} {
		t.Run(path, func(t *testing.T) {
			router, _ := newAPITest(t) // the service is not called, so nothing is searched or audited

			response := serveAsAdmin(router, path)

			requireErrorCode(t, response, http.StatusBadRequest, CodeInvalidQuery)
		})
	}
}

func TestAPI_SearchWithUnknownAccountTypeIsBadRequest(t *testing.T) {
	router, _ := newAPITest(t)

	response := serveAsAdmin(router, searchPath("Ada", "accountType", "MYSPACE"))

	requireErrorCode(t, response, http.StatusBadRequest, CodeInvalidFilter)
}

func TestAPI_SearchFailureIsInternalServerErrorWithoutUsers(t *testing.T) {
	router, service := newAPITest(t)
	service.EXPECT().SearchUsers(mock.Anything, mock.Anything, mock.Anything).Return(SearchResult{}, errors.New("audit log unavailable"))

	response := serveAsAdmin(router, searchPath("Ada"))

	assert.Equal(t, http.StatusInternalServerError, response.Code)
	assert.NotContains(t, response.Body.String(), `"users"`)
}

func TestAPI_SearchIsNotAnsweredWhenTheAuditEntryCannotBeWritten(t *testing.T) {
	db := NewMockDatabase(t)
	writer := auditlog.NewMockWriter(t)
	router := lookupRouter(NewAPI(NewService(db, writer)))
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Ada", (*common.AccountType)(nil), MaxSearchResults+1).
		Return([]DatabaseUser{{ID: uuid.New(), Name: "Ada Lovelace", AccountType: common.Google, InstanceRole: users.InstanceRoleUser}}, nil).Maybe()
	writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.UUID{}, errors.New("audit log unavailable"))

	response := serveAsAdmin(router, searchPath("Ada"))

	assert.Equal(t, http.StatusInternalServerError, response.Code)
	assert.NotContains(t, response.Body.String(), "Ada Lovelace")
	assert.NotContains(t, response.Body.String(), `"users"`)
}

func TestAPI_SearchIsAuditedWithTheActingAdmin(t *testing.T) {
	db := NewMockDatabase(t)
	writer := auditlog.NewMockWriter(t)
	router := lookupRouter(NewAPI(NewService(db, writer)))
	actor := uuid.New()
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Ada", (*common.AccountType)(nil), MaxSearchResults+1).Return([]DatabaseUser{}, nil)
	writer.EXPECT().Write(mock.Anything, mock.MatchedBy(func(entry auditlog.Entry) bool {
		return entry.Action == auditlog.ActionUserSearched && entry.Actor.ID != nil && *entry.Actor.ID == actor
	})).Return(uuid.New(), nil)

	response := serve(router, &actor, searchPath("Ada"))

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

// GET /admin/users/{id}

func TestAPI_UserDetailKeepsTheFieldsOfThePreviewUnchanged(t *testing.T) {
	// the five fields of the former preview (before granting the admin role) keep name, type and meaning
	router, service := newAPITest(t)
	id := uuid.New()
	service.EXPECT().GetUser(mock.Anything, mock.Anything, id).Return(UserDetail{
		ID: id, Name: "Ada", AccountType: common.Microsoft, InstanceRole: users.InstanceRoleUser, BoardCount: 12,
		CreatedAt: created, Identities: []Identity{}, Counts: UserCounts{},
	}, nil)

	response := serveAsAdmin(router, "/admin/users/"+id.String())

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	body := decodeObject(t, response)
	assert.Equal(t, id.String(), body["id"])
	assert.Equal(t, "Ada", body["name"])
	assert.Equal(t, "MICROSOFT", body["accountType"])
	assert.Equal(t, "USER", body["instanceRole"])
	assert.Equal(t, float64(12), body["boardCount"])

	var preview users.AdminUserPreview
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview), "clients of the preview still read the detail")
	assert.Equal(t, users.AdminUserPreview{ID: id, Name: "Ada", AccountType: common.Microsoft, InstanceRole: users.InstanceRoleUser, BoardCount: 12}, preview)
}

func TestAPI_UserDetailMatchesContract(t *testing.T) {
	router, service := newAPITest(t)
	actor := uuid.New()
	id := uuid.New()
	service.EXPECT().GetUser(mock.Anything, actor, id).Return(UserDetail{
		ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleAdmin, BoardCount: 3,
		CreatedAt: created, Current: false,
		Identities: []Identity{{ProviderType: common.TypeOIDC, ProviderName: ptr("company-sso"), SubjectHint: "…a1f3"}},
		Counts:     UserCounts{Notes: 212, Votes: 340, Reactions: 57, Templates: 2, SoleOwnerBoards: 2},
	}, nil)

	response := serve(router, &actor, "/admin/users/"+id.String())

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"id":"`+id.String()+`","name":"Ada","accountType":"OIDC","instanceRole":"ADMIN","boardCount":3,
		"createdAt":"2025-01-02T03:04:05Z","current":false,
		"identities":[{"providerType":"OIDC","providerName":"company-sso","subjectHint":"…a1f3"}],
		"counts":{"notes":212,"votes":340,"reactions":57,"templates":2,"soleOwnerBoards":2}}`, response.Body.String())
}

func TestAPI_UserDetailOfAnonymousUserHasEmptyIdentities(t *testing.T) {
	router, service := newAPITest(t)
	id := uuid.New()
	service.EXPECT().GetUser(mock.Anything, mock.Anything, id).Return(UserDetail{
		ID: id, Name: "Anonymous Owl", AccountType: common.Anonymous, InstanceRole: users.InstanceRoleUser, CreatedAt: created, Identities: []Identity{},
	}, nil)

	response := serveAsAdmin(router, "/admin/users/"+id.String())

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, []any{}, decodeObject(t, response)["identities"])
}

func TestAPI_UserDetailOfUnknownUserIsNotFound(t *testing.T) {
	router, service := newAPITest(t)
	id := uuid.New()
	service.EXPECT().GetUser(mock.Anything, mock.Anything, id).Return(UserDetail{}, ErrUserNotFound)

	response := serveAsAdmin(router, "/admin/users/"+id.String())

	requireErrorCode(t, response, http.StatusNotFound, CodeUserNotFound)
}

func TestAPI_UserDetailWithInvalidIDIsBadRequest(t *testing.T) {
	router, _ := newAPITest(t)

	response := serveAsAdmin(router, "/admin/users/not-a-uuid")

	requireErrorCode(t, response, http.StatusBadRequest, CodeInvalidID)
}

func TestAPI_UserDetailFailureIsInternalServerError(t *testing.T) {
	router, service := newAPITest(t)
	id := uuid.New()
	service.EXPECT().GetUser(mock.Anything, mock.Anything, id).Return(UserDetail{}, errors.New("connection lost"))

	response := serveAsAdmin(router, "/admin/users/"+id.String())

	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

// GET /admin/users/{id}/boards

func TestAPI_UserBoardsMatchContract(t *testing.T) {
	router, service := newAPITest(t)
	userID := uuid.New()
	boardID := uuid.New()
	service.EXPECT().ListUserBoards(mock.Anything, userID, PageRequest{Limit: DefaultUserBoardsLimit}).Return(UserBoardsPage{
		Boards:     []UserBoard{{ID: boardID, Name: nil, Role: role.OwnerRole, JoinedAt: created, SoleOwner: true, ParticipantCount: 4}},
		NextCursor: ptr("next"),
	}, nil)

	response := serveAsAdmin(router, "/admin/users/"+userID.String()+"/boards")

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"boards":[{"id":"`+boardID.String()+`","name":null,"role":"OWNER","joinedAt":"2025-01-02T03:04:05Z",
		"soleOwner":true,"participantCount":4}],"nextCursor":"next"}`, response.Body.String())
}

func TestAPI_UserBoardsOfUserWithoutBoardsIsAnEmptyLastPage(t *testing.T) {
	router, service := newAPITest(t)
	userID := uuid.New()
	service.EXPECT().ListUserBoards(mock.Anything, userID, mock.Anything).Return(UserBoardsPage{Boards: []UserBoard{}}, nil)

	response := serveAsAdmin(router, "/admin/users/"+userID.String()+"/boards")

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"boards":[],"nextCursor":null}`, response.Body.String())
}

func TestAPI_UserBoardsPassCursorAndLimit(t *testing.T) {
	router, service := newAPITest(t)
	userID := uuid.New()
	position := Keyset{At: created, ID: uuid.New()}
	service.EXPECT().ListUserBoards(mock.Anything, userID, mock.MatchedBy(func(page PageRequest) bool {
		return page.Limit == 100 && page.After != nil && page.After.ID == position.ID && page.After.At.Equal(position.At)
	})).Return(UserBoardsPage{Boards: []UserBoard{}}, nil)

	response := serveAsAdmin(router, "/admin/users/"+userID.String()+"/boards?limit=100&cursor="+EncodeCursor(position))

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAPI_UserBoardsOfUnknownUserIsNotFound(t *testing.T) {
	router, service := newAPITest(t)
	userID := uuid.New()
	service.EXPECT().ListUserBoards(mock.Anything, userID, mock.Anything).Return(UserBoardsPage{}, ErrUserNotFound)

	response := serveAsAdmin(router, "/admin/users/"+userID.String()+"/boards")

	requireErrorCode(t, response, http.StatusNotFound, CodeUserNotFound)
}

func TestAPI_UserBoardsRejectInvalidParameters(t *testing.T) {
	id := uuid.New().String()
	tests := []struct {
		path string
		code string
	}{
		{path: "/admin/users/not-a-uuid/boards", code: CodeInvalidID},
		{path: "/admin/users/" + id + "/boards?limit=0", code: CodeInvalidLimit},
		{path: "/admin/users/" + id + "/boards?limit=101", code: CodeInvalidLimit},
		{path: "/admin/users/" + id + "/boards?limit=ten", code: CodeInvalidLimit},
		{path: "/admin/users/" + id + "/boards?cursor=garbage", code: CodeInvalidCursor},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			router, _ := newAPITest(t)

			response := serveAsAdmin(router, tt.path)

			requireErrorCode(t, response, http.StatusBadRequest, tt.code)
		})
	}
}

// GET /admin/boards

func summary(name *string, owner *UserRef) BoardSummary {
	return BoardSummary{
		ID: uuid.New(), Name: name, CreatedAt: created, LastModifiedAt: created.Add(time.Hour),
		AccessPolicy: boards.ByInvite, ParticipantCount: 7, Owner: owner,
	}
}

func TestAPI_FindBoardMatchesContract(t *testing.T) {
	router, service := newAPITest(t)
	ownerID := uuid.New()
	board := summary(ptr("Retro 42"), &UserRef{ID: ownerID, Name: "Ada", AccountType: common.GitHub})
	service.EXPECT().FindBoard(mock.Anything, board.ID).Return(BoardMatches{Boards: []BoardSummary{board}}, nil)

	response := serveAsAdmin(router, "/admin/boards?query="+board.ID.String())

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"boards":[{"id":"`+board.ID.String()+`","name":"Retro 42","createdAt":"2025-01-02T03:04:05Z",
		"lastModifiedAt":"2025-01-02T04:04:05Z","accessPolicy":"BY_INVITE","participantCount":7,
		"owner":{"id":"`+ownerID.String()+`","name":"Ada","accountType":"GITHUB"}}]}`, response.Body.String())
}

func TestAPI_FindBoardByLink(t *testing.T) {
	router, service := newAPITest(t)
	id := uuid.New()
	service.EXPECT().FindBoard(mock.Anything, id).Return(BoardMatches{Boards: []BoardSummary{}}, nil)

	response := serveAsAdmin(router, "/admin/boards?query="+url.QueryEscape("https://scrumlr.example.org/board/"+id.String()))

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"boards":[]}`, response.Body.String())
}

func TestAPI_BoardsCannotBeBrowsed(t *testing.T) {
	for _, path := range []string{"/admin/boards", "/admin/boards?query=Retro", "/admin/boards?orphaned=false", "/admin/boards?query="} {
		t.Run(path, func(t *testing.T) {
			router, _ := newAPITest(t)

			response := serveAsAdmin(router, path)

			requireErrorCode(t, response, http.StatusBadRequest, CodeInvalidBoardQuery)
		})
	}
}

func TestAPI_OrphanedBoardsMatchContract(t *testing.T) {
	router, service := newAPITest(t)
	board := summary(nil, nil)
	service.EXPECT().ListOrphanedBoards(mock.Anything, PageRequest{Limit: DefaultOrphanedBoardsLimit}).
		Return(BoardsPage{Boards: []BoardSummary{board}}, nil)

	response := serveAsAdmin(router, "/admin/boards?orphaned=true")

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"boards":[{"id":"`+board.ID.String()+`","name":null,"createdAt":"2025-01-02T03:04:05Z",
		"lastModifiedAt":"2025-01-02T04:04:05Z","accessPolicy":"BY_INVITE","participantCount":7,"owner":null}],
		"nextCursor":null}`, response.Body.String())
}

func TestAPI_OrphanedBoardsPassCursorAndLimit(t *testing.T) {
	router, service := newAPITest(t)
	position := Keyset{At: created, ID: uuid.New()}
	service.EXPECT().ListOrphanedBoards(mock.Anything, mock.MatchedBy(func(page PageRequest) bool {
		return page.Limit == MaxOrphanedBoardsLimit && page.After != nil && page.After.ID == position.ID
	})).Return(BoardsPage{Boards: []BoardSummary{}}, nil)

	response := serveAsAdmin(router, "/admin/boards?orphaned=true&limit=50&cursor="+EncodeCursor(position))

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAPI_OrphanedBoardsRejectInvalidParameters(t *testing.T) {
	tests := []struct {
		path string
		code string
	}{
		{path: "/admin/boards?orphaned=true&limit=0", code: CodeInvalidLimit},
		{path: "/admin/boards?orphaned=true&limit=51", code: CodeInvalidLimit},
		{path: "/admin/boards?orphaned=true&cursor=garbage", code: CodeInvalidCursor},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			router, _ := newAPITest(t)

			response := serveAsAdmin(router, tt.path)

			requireErrorCode(t, response, http.StatusBadRequest, tt.code)
		})
	}
}

// GET /admin/boards/{id}

func TestAPI_BoardDetailHasCountsButNoContents(t *testing.T) {
	router, service := newAPITest(t)
	board := summary(ptr("Retro 42"), nil)
	service.EXPECT().GetBoard(mock.Anything, board.ID).Return(BoardDetail{BoardSummary: board, Counts: BoardCounts{Columns: 3, Notes: 41, Votings: 2}}, nil)

	response := serveAsAdmin(router, "/admin/boards/"+board.ID.String())

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	body := decodeObject(t, response)
	assert.Equal(t, sorted("id", "name", "createdAt", "lastModifiedAt", "accessPolicy", "participantCount", "owner", "counts"), keysOf(body),
		"no description, columns or notes")
	assert.Equal(t, map[string]any{"columns": float64(3), "notes": float64(41), "votings": float64(2)}, body["counts"])
	assert.Equal(t, "Retro 42", body["name"])
	assert.Nil(t, body["owner"])
}

func TestAPI_BoardDetailOfUnknownBoardIsNotFound(t *testing.T) {
	router, service := newAPITest(t)
	id := uuid.New()
	service.EXPECT().GetBoard(mock.Anything, id).Return(BoardDetail{}, ErrBoardNotFound)

	response := serveAsAdmin(router, "/admin/boards/"+id.String())

	requireErrorCode(t, response, http.StatusNotFound, CodeBoardNotFound)
}

func TestAPI_BoardDetailWithInvalidIDIsBadRequest(t *testing.T) {
	router, _ := newAPITest(t)

	response := serveAsAdmin(router, "/admin/boards/not-a-uuid")

	requireErrorCode(t, response, http.StatusBadRequest, CodeInvalidID)
}

func TestAPI_BoardDetailFailureIsInternalServerError(t *testing.T) {
	router, service := newAPITest(t)
	id := uuid.New()
	service.EXPECT().GetBoard(mock.Anything, id).Return(BoardDetail{}, errors.New("connection lost"))

	response := serveAsAdmin(router, "/admin/boards/"+id.String())

	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

// GET /admin/boards/{id}/participants

func TestAPI_ParticipantsMatchContract(t *testing.T) {
	router, service := newAPITest(t)
	boardID := uuid.New()
	ownerID := uuid.New()
	bannedID := uuid.New()
	service.EXPECT().ListParticipants(mock.Anything, boardID, PageRequest{Limit: DefaultParticipantsLimit}).Return(ParticipantsPage{
		Participants: []Participant{
			{ID: ownerID, Name: "Ada", Role: role.OwnerRole, AccountType: common.Google, JoinedAt: created},
			{ID: bannedID, Name: "Troll", Role: role.ParticipantRole, AccountType: common.Anonymous, Banned: true, JoinedAt: created},
		},
		NextCursor: ptr("next"),
	}, nil)

	response := serveAsAdmin(router, "/admin/boards/"+boardID.String()+"/participants")

	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.JSONEq(t, `{"participants":[
		{"id":"`+ownerID.String()+`","name":"Ada","role":"OWNER","accountType":"GOOGLE","banned":false,"joinedAt":"2025-01-02T03:04:05Z"},
		{"id":"`+bannedID.String()+`","name":"Troll","role":"PARTICIPANT","accountType":"ANONYMOUS","banned":true,"joinedAt":"2025-01-02T03:04:05Z"}],
		"nextCursor":"next"}`, response.Body.String())
}

func TestAPI_ParticipantsPassCursorAndLimit(t *testing.T) {
	router, service := newAPITest(t)
	boardID := uuid.New()
	position := Keyset{Rank: 1, At: created, ID: uuid.New()}
	service.EXPECT().ListParticipants(mock.Anything, boardID, mock.MatchedBy(func(page PageRequest) bool {
		return page.Limit == 1 && page.After != nil && page.After.Rank == 1 && page.After.ID == position.ID
	})).Return(ParticipantsPage{Participants: []Participant{}}, nil)

	response := serveAsAdmin(router, "/admin/boards/"+boardID.String()+"/participants?limit=1&cursor="+EncodeCursor(position))

	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func TestAPI_ParticipantsOfUnknownBoardIsNotFound(t *testing.T) {
	router, service := newAPITest(t)
	boardID := uuid.New()
	service.EXPECT().ListParticipants(mock.Anything, boardID, mock.Anything).Return(ParticipantsPage{}, ErrBoardNotFound)

	response := serveAsAdmin(router, "/admin/boards/"+boardID.String()+"/participants")

	requireErrorCode(t, response, http.StatusNotFound, CodeBoardNotFound)
}

func TestAPI_ParticipantsRejectInvalidParameters(t *testing.T) {
	id := uuid.New().String()
	tests := []struct {
		path string
		code string
	}{
		{path: "/admin/boards/not-a-uuid/participants", code: CodeInvalidID},
		{path: "/admin/boards/" + id + "/participants?limit=0", code: CodeInvalidLimit},
		{path: "/admin/boards/" + id + "/participants?limit=101", code: CodeInvalidLimit},
		{path: "/admin/boards/" + id + "/participants?cursor=garbage", code: CodeInvalidCursor},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			router, _ := newAPITest(t)

			response := serveAsAdmin(router, tt.path)

			requireErrorCode(t, response, http.StatusBadRequest, tt.code)
		})
	}
}

// Registrars share the routers with other features

func TestAPI_RegistrarsLeaveRoomForOtherRoutes(t *testing.T) {
	service := NewMockService(t)
	api := NewAPI(service)
	router := chi.NewRouter()
	router.Route("/admin/users", func(r chi.Router) {
		// another feature registers first, so the lookup must not add middlewares to the shared router
		r.Get("/{id}/export", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("export")) })
		api.RegisterUserRoutes(r)
	})
	id := uuid.New()
	service.EXPECT().GetUser(mock.Anything, mock.Anything, id).Return(UserDetail{ID: id, Identities: []Identity{}}, nil)

	export := serveAsAdmin(router, "/admin/users/"+id.String()+"/export")
	detail := serveAsAdmin(router, "/admin/users/"+id.String())

	assert.Equal(t, "export", strings.TrimSpace(export.Body.String()))
	assert.Equal(t, http.StatusOK, detail.Code, detail.Body.String())
}
