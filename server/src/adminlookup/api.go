package adminlookup

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
)

// API serves the lookup routes below /admin/users and /admin/boards. Authorization (instance admin) is expected to
// happen before; the acting admin is read from identifiers.UserIdentifier (missing: 401).
type API struct {
	service Service
}

// NewAPI returns the API answering with the service.
func NewAPI(service Service) *API {
	return &API{service: service}
}

// RegisterUserRoutes adds GET /, GET /{id} and GET /{id}/boards to the router mounted at /admin/users.
// The router is shared with other features, so no middleware is added.
func (a *API) RegisterUserRoutes(r chi.Router) {
	r.Get("/", a.searchUsers)
	r.Get("/{id}", a.getUser)
	r.Get("/{id}/boards", a.listUserBoards)
}

// RegisterBoardRoutes adds GET /, GET /{id} and GET /{id}/participants to the router mounted at /admin/boards.
// The router is shared with other features, so no middleware is added.
func (a *API) RegisterBoardRoutes(r chi.Router) {
	r.Get("/", a.findBoards)
	r.Get("/{id}", a.getBoard)
	r.Get("/{id}/participants", a.listParticipants)
}

// searchUsers finds users by id, board id or link, provider subject or name prefix
//
//	@Summary		Find users
//	@Description	Find users by id, board id or link (boardMatch), "sub:" provider subject or name prefix (at least 3 characters, at most 20 users); every search is audited without the term
//	@Tags			admin
//	@Param			query		query	string	true	"UUID, board link, sub:<subject> or name prefix"
//	@Param			accountType	query	string	false	"Only users of this account type (name search only)"
//	@Produce		json
//	@Success		200	{object}	SearchResult
//	@Failure		400	{object}	common.APIError	"QUERY_TOO_SHORT, INVALID_QUERY or INVALID_FILTER"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/users [get]
func (a *API) searchUsers(w http.ResponseWriter, r *http.Request) {
	actor, ok := actingUser(w, r)
	if !ok {
		return
	}
	query, err := ParseSearchQuery(r.URL.Query().Get("query"), r.URL.Query().Get("accountType"))
	switch {
	case errors.Is(err, ErrInvalidFilter):
		common.Throw(w, r, common.BadRequestErrorWithCode(err, CodeInvalidFilter))
		return
	case errors.Is(err, ErrInvalidQuery):
		common.Throw(w, r, common.BadRequestErrorWithCode(err, CodeInvalidQuery))
		return
	case err != nil:
		common.Throw(w, r, common.BadRequestErrorWithCode(ErrQueryTooShort, CodeQueryTooShort))
		return
	}

	result, err := a.service.SearchUsers(r.Context(), actor, query)
	if err != nil {
		a.fail(w, r, "unable to search users", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, result)
}

// getUser returns metadata and counts of a user
//
//	@Summary		Get a user
//	@Description	Get metadata, masked identities and counts of a user; never contents, avatars or full subjects
//	@Tags			admin
//	@Param			id	path	string	true	"Id of the user"
//	@Produce		json
//	@Success		200	{object}	UserDetail
//	@Failure		400	{object}	common.APIError	"INVALID_ID"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"USER_NOT_FOUND"
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/users/{id} [get]
func (a *API) getUser(w http.ResponseWriter, r *http.Request) {
	actor, ok := actingUser(w, r)
	if !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}

	detail, err := a.service.GetUser(r.Context(), actor, id)
	if err != nil {
		a.fail(w, r, "unable to get user", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, detail)
}

// listUserBoards returns a page of the boards of a user
//
//	@Summary		Get the boards of a user
//	@Description	Get the boards a user has a session on, newest first, paginated with a cursor
//	@Tags			admin
//	@Param			id		path	string	true	"Id of the user"
//	@Param			cursor	query	string	false	"Cursor of the next page as returned in nextCursor"
//	@Param			limit	query	int		false	"Boards per page, 1 to 100, default 50"
//	@Produce		json
//	@Success		200	{object}	UserBoardsPage
//	@Failure		400	{object}	common.APIError	"INVALID_ID, INVALID_CURSOR or INVALID_LIMIT"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"USER_NOT_FOUND"
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/users/{id}/boards [get]
func (a *API) listUserBoards(w http.ResponseWriter, r *http.Request) {
	if _, ok := actingUser(w, r); !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	page, ok := pageRequest(w, r, DefaultUserBoardsLimit, MaxUserBoardsLimit)
	if !ok {
		return
	}

	boards, err := a.service.ListUserBoards(r.Context(), id, page)
	if err != nil {
		a.fail(w, r, "unable to list the boards of a user", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, boards)
}

// findBoards finds a board by id or link, or lists the boards without owner
//
//	@Summary		Find boards
//	@Description	Find a board by id or link (query), or list the boards without OWNER session (orphaned=true); boards cannot be browsed otherwise
//	@Tags			admin
//	@Param			query		query	string	false	"Board id or link"
//	@Param			orphaned	query	bool	false	"true lists the boards without owner"
//	@Param			cursor		query	string	false	"Cursor of the next page as returned in nextCursor (orphaned only)"
//	@Param			limit		query	int		false	"Boards per page, 1 to 50, default 20 (orphaned only)"
//	@Produce		json
//	@Success		200	{object}	BoardMatches	"query"
//	@Success		200	{object}	BoardsPage		"orphaned=true"
//	@Failure		400	{object}	common.APIError	"INVALID_BOARD_QUERY, INVALID_CURSOR or INVALID_LIMIT"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/boards [get]
func (a *API) findBoards(w http.ResponseWriter, r *http.Request) {
	if _, ok := actingUser(w, r); !ok {
		return
	}
	values := r.URL.Query()

	if values.Has("query") {
		id, err := ParseBoardQuery(values.Get("query"))
		if err != nil {
			common.Throw(w, r, common.BadRequestErrorWithCode(err, CodeInvalidBoardQuery))
			return
		}
		matches, err := a.service.FindBoard(r.Context(), id)
		if err != nil {
			a.fail(w, r, "unable to find board", err)
			return
		}
		render.Status(r, http.StatusOK)
		render.Respond(w, r, matches)
		return
	}

	if values.Get("orphaned") != "true" {
		common.Throw(w, r, common.BadRequestErrorWithCode(ErrInvalidBoardQuery, CodeInvalidBoardQuery))
		return
	}
	page, ok := pageRequest(w, r, DefaultOrphanedBoardsLimit, MaxOrphanedBoardsLimit)
	if !ok {
		return
	}
	boards, err := a.service.ListOrphanedBoards(r.Context(), page)
	if err != nil {
		a.fail(w, r, "unable to list orphaned boards", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, boards)
}

// getBoard returns metadata and counts of a board
//
//	@Summary		Get a board
//	@Description	Get metadata, owner and counts of a board; never its description, columns or notes
//	@Tags			admin
//	@Param			id	path	string	true	"Id of the board"
//	@Produce		json
//	@Success		200	{object}	BoardDetail
//	@Failure		400	{object}	common.APIError	"INVALID_ID"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"BOARD_NOT_FOUND"
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/boards/{id} [get]
func (a *API) getBoard(w http.ResponseWriter, r *http.Request) {
	if _, ok := actingUser(w, r); !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}

	detail, err := a.service.GetBoard(r.Context(), id)
	if err != nil {
		a.fail(w, r, "unable to get board", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, detail)
}

// listParticipants returns a page of the participants of a board
//
//	@Summary		Get the participants of a board
//	@Description	Get the participants of a board including banned ones, ordered by role and joinedAt, paginated with a cursor
//	@Tags			admin
//	@Param			id		path	string	true	"Id of the board"
//	@Param			cursor	query	string	false	"Cursor of the next page as returned in nextCursor"
//	@Param			limit	query	int		false	"Participants per page, 1 to 100, default 50"
//	@Produce		json
//	@Success		200	{object}	ParticipantsPage
//	@Failure		400	{object}	common.APIError	"INVALID_ID, INVALID_CURSOR or INVALID_LIMIT"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"BOARD_NOT_FOUND"
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/boards/{id}/participants [get]
func (a *API) listParticipants(w http.ResponseWriter, r *http.Request) {
	if _, ok := actingUser(w, r); !ok {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	page, ok := pageRequest(w, r, DefaultParticipantsLimit, MaxParticipantsLimit)
	if !ok {
		return
	}

	participants, err := a.service.ListParticipants(r.Context(), id, page)
	if err != nil {
		a.fail(w, r, "unable to list participants", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, participants)
}

// fail answers not found errors with their code and everything else with 500.
func (a *API) fail(w http.ResponseWriter, r *http.Request, message string, err error) {
	switch {
	case errors.Is(err, ErrUserNotFound):
		common.Throw(w, r, notFound(err, CodeUserNotFound))
	case errors.Is(err, ErrBoardNotFound):
		common.Throw(w, r, notFound(err, CodeBoardNotFound))
	default:
		logger.FromRequest(r).Errorw(message, "err", err)
		common.Throw(w, r, common.InternalServerError)
	}
}

func notFound(err error, code string) *common.APIError {
	return &common.APIError{
		Err:        err,
		StatusCode: http.StatusNotFound,
		StatusText: "Resource not found.",
		ErrorText:  err.Error(),
		Code:       code,
	}
}

// actingUser returns the signed-in admin or answers 401.
func actingUser(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
	if !ok {
		common.Throw(w, r, &common.APIError{StatusCode: http.StatusUnauthorized, StatusText: "Unauthorized."})
	}
	return id, ok
}

// pathID returns the id of the path or answers 400 INVALID_ID.
func pathID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		common.Throw(w, r, common.BadRequestErrorWithCode(errors.New("invalid id"), CodeInvalidID))
		return uuid.UUID{}, false
	}
	return id, true
}

// pageRequest reads cursor and limit (fallback if missing, 1..maxLimit) or answers 400.
func pageRequest(w http.ResponseWriter, r *http.Request, fallback, maxLimit int) (PageRequest, bool) {
	page, apiErr := parsePage(r.URL.Query(), fallback, maxLimit)
	if apiErr != nil {
		common.Throw(w, r, apiErr)
		return PageRequest{}, false
	}
	return page, true
}

func parsePage(values url.Values, fallback, maxLimit int) (PageRequest, *common.APIError) {
	page := PageRequest{Limit: fallback}
	if raw := values.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > maxLimit {
			return PageRequest{}, common.BadRequestErrorWithCode(fmt.Errorf("limit must be between 1 and %d", maxLimit), CodeInvalidLimit)
		}
		page.Limit = limit
	}
	if raw := values.Get("cursor"); raw != "" {
		position, err := DecodeCursor(raw)
		if err != nil {
			return PageRequest{}, common.BadRequestErrorWithCode(err, CodeInvalidCursor)
		}
		page.After = &position
	}
	return page, nil
}
