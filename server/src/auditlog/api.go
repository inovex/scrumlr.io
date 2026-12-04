package auditlog

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"scrumlr.io/server/common"
	"scrumlr.io/server/logger"
)

// Machine readable error codes of GET /admin/audit-log.
const (
	CodeInvalidFilter = "INVALID_FILTER"
	CodeInvalidCursor = "INVALID_CURSOR"
	CodeInvalidLimit  = "INVALID_LIMIT"
	CodeInvalidID     = "INVALID_ID"
	CodeEntryNotFound = "AUDIT_ENTRY_NOT_FOUND"
)

// API serves /admin/audit-log. Authorization (instance admin) is expected to happen before.
type API struct {
	service Service
}

func NewAPI(service Service) *API {
	return &API{service: service}
}

// List answers GET / with a Page.
//
//	@Summary		Get the audit log
//	@Description	Get audit log entries newest first, filtered and paginated with a cursor; labels are resolved when the log is read
//	@Tags			admin
//	@Param			action		query	string	false	"Comma separated list of actions, e.g. settings.updated,access.denied"
//	@Param			actorId		query	string	false	"Id of the acting user"
//	@Param			targetId	query	string	false	"Id of the target: UUID, provider slug or setting key"
//	@Param			outcome		query	string	false	"SUCCESS or DENIED"
//	@Param			from		query	string	false	"Inclusive start, RFC 3339"
//	@Param			to			query	string	false	"Exclusive end, RFC 3339"
//	@Param			cursor		query	string	false	"Cursor of the next page as returned in nextCursor"
//	@Param			limit		query	int		false	"Entries per page, 1 to 200, default 50"
//	@Produce		json
//	@Success		200	{object}	Page
//	@Failure		400	{object}	common.APIError	"INVALID_FILTER, INVALID_ID, INVALID_CURSOR or INVALID_LIMIT"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/audit-log [get]
func (a *API) List(w http.ResponseWriter, r *http.Request) {
	query, apiErr := parseListQuery(r.URL.Query())
	if apiErr != nil {
		common.Throw(w, r, apiErr)
		return
	}

	page, err := a.service.List(r.Context(), query)
	if err != nil {
		logger.FromRequest(r).Errorw("unable to read the audit log", "err", err)
		common.Throw(w, r, common.InternalServerError)
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, page)
}

// Get answers GET /{id} with a single entry.
//
//	@Summary		Get an audit log entry
//	@Description	Get a single audit log entry; deletions additionally carry their receipt
//	@Tags			admin
//	@Param			id	path	string	true	"Id of the audit log entry"
//	@Produce		json
//	@Success		200	{object}	EntryResponse
//	@Failure		400	{object}	common.APIError	"INVALID_ID"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"AUDIT_ENTRY_NOT_FOUND"
//	@Failure		500	{object}	common.APIError
//	@Router			/admin/audit-log/{id} [get]
func (a *API) Get(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		common.Throw(w, r, common.BadRequestErrorWithCode(errors.New("invalid audit log entry id"), CodeInvalidID))
		return
	}

	entry, err := a.service.Get(r.Context(), id)
	if errors.Is(err, ErrNotFound) {
		common.Throw(w, r, &common.APIError{
			Err:        err,
			StatusCode: http.StatusNotFound,
			StatusText: "Resource not found.",
			ErrorText:  err.Error(),
			Code:       CodeEntryNotFound,
		})
		return
	}
	if err != nil {
		logger.FromRequest(r).Errorw("unable to read an audit log entry", "entry", id, "err", err)
		common.Throw(w, r, common.InternalServerError)
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, entry)
}

func invalidFilter(format string, args ...any) *common.APIError {
	return common.BadRequestErrorWithCode(fmt.Errorf(format, args...), CodeInvalidFilter)
}

// parseListQuery reads limit, cursor and filters of GET /; every invalid parameter is answered with its code.
func parseListQuery(values url.Values) (ListQuery, *common.APIError) {
	query := ListQuery{Limit: DefaultLimit}

	if raw := values.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > MaxLimit {
			return ListQuery{}, common.BadRequestErrorWithCode(fmt.Errorf("limit must be between 1 and %d", MaxLimit), CodeInvalidLimit)
		}
		query.Limit = limit
	}

	if raw := values.Get("cursor"); raw != "" {
		position, err := DecodeCursor(raw)
		if err != nil {
			return ListQuery{}, common.BadRequestErrorWithCode(err, CodeInvalidCursor)
		}
		query.After = &position
	}

	for _, raw := range values["action"] {
		if raw == "" {
			continue
		}
		for _, name := range strings.Split(raw, ",") {
			action, err := ParseAction(name)
			if err != nil {
				return ListQuery{}, invalidFilter("unknown action %q", name)
			}
			query.Filter.Actions = append(query.Filter.Actions, action)
		}
	}

	if raw := values.Get("actorId"); raw != "" {
		actor, err := uuid.Parse(raw)
		if err != nil {
			return ListQuery{}, common.BadRequestErrorWithCode(errors.New("invalid actor id"), CodeInvalidID)
		}
		query.Filter.ActorID = &actor
	}

	if raw := values.Get("targetId"); raw != "" {
		if utf8.RuneCountInString(raw) > maxTextLength {
			return ListQuery{}, invalidFilter("the target id must not be longer than %d characters", maxTextLength)
		}
		query.Filter.TargetID = &raw
	}

	if raw := values.Get("outcome"); raw != "" {
		outcome := Outcome(raw)
		if outcome != OutcomeSuccess && outcome != OutcomeDenied {
			return ListQuery{}, invalidFilter("outcome must be SUCCESS or DENIED")
		}
		query.Filter.Outcome = &outcome
	}

	from, err := parseTime(values.Get("from"))
	if err != nil {
		return ListQuery{}, invalidFilter("from must be an RFC 3339 date time")
	}
	to, err := parseTime(values.Get("to"))
	if err != nil {
		return ListQuery{}, invalidFilter("to must be an RFC 3339 date time")
	}
	if from != nil && to != nil && to.Before(*from) {
		return ListQuery{}, invalidFilter("to must not be before from")
	}
	query.Filter.From = from
	query.Filter.To = to

	return query, nil
}

// parseTime returns nil for an empty value and the instant in UTC otherwise.
func parseTime(raw string) (*time.Time, error) {
	if raw == "" {
		return nil, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, err
	}
	utc := parsed.UTC()
	return &utc, nil
}

// NewRouter returns the router mounted at /admin/audit-log.
func NewRouter(api *API) chi.Router {
	router := chi.NewRouter()
	router.Get("/", api.List)
	router.Get("/{id}", api.Get)
	return router
}
