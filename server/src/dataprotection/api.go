package dataprotection

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
)

// maxTicketRefLength is the maximum number of characters of a ticket reference.
const maxTicketRefLength = 64

// API serves the deletion and transfer routes below /admin/users and /admin/boards. Authorization (instance admin)
// is expected to happen before; the acting admin is read from identifiers.UserIdentifier (missing: 401).
type API struct {
	service Service
}

// NewAPI returns the API answering with the service.
func NewAPI(service Service) *API {
	return &API{service: service}
}

// RegisterUserRoutes adds POST /{id}/deletion-preview and DELETE /{id} to the router mounted at /admin/users.
// The router is shared with other features, so no middleware is added.
func (a *API) RegisterUserRoutes(r chi.Router) {
	r.Post("/{id}/deletion-preview", a.previewUserDeletion)
	r.Delete("/{id}", a.deleteUser)
}

// RegisterBoardRoutes adds DELETE /{id} and PUT /{id}/owner to the router mounted at /admin/boards.
// The router is shared with other features, so no middleware is added.
func (a *API) RegisterBoardRoutes(r chi.Router) {
	r.Delete("/{id}", a.deleteBoard)
	r.Put("/{id}/owner", a.transferOwnership)
}

type previewRequestBody struct {
	Mode *Mode `json:"mode"`
}

type deleteUserRequestBody struct {
	Mode        *Mode           `json:"mode"`
	PlanVersion *string         `json:"planVersion"`
	Boards      []BoardDecision `json:"boards"`
	ReasonCode  *string         `json:"reasonCode"`
	TicketRef   *string         `json:"ticketRef"`
}

type deleteBoardRequestBody struct {
	ReasonCode *string `json:"reasonCode"`
	TicketRef  *string `json:"ticketRef"`
}

type transferRequestBody struct {
	UserID        *uuid.UUID                    `json:"userId"`
	PreviousOwner *auditlog.PreviousOwnerAction `json:"previousOwner"`
	TicketRef     *string                       `json:"ticketRef"`
}

// previewUserDeletion returns the plan of deleting a user
//
//	@Summary		Preview the deletion of a user
//	@Description	Get the counts and the boards the user owns alone with their candidates; planVersion is passed to the deletion
//	@Tags			admin
//	@Param			id		path	string	true	"Id of the user"
//	@Param			body	body	previewRequestBody	true	"mode DELETE (ANONYMIZE is not supported)"
//	@Produce		json
//	@Success		200	{object}	DeletionPlan
//	@Failure		400	{object}	common.APIError	"INVALID_ID or INVALID_REQUEST"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"USER_NOT_FOUND"
//	@Failure		410	{object}	common.APIError	"USER_ALREADY_DELETED with receipt"
//	@Failure		422	{object}	common.APIError	"SELF_DELETION or USER_IS_ADMIN"
//	@Failure		501	{object}	common.APIError	"MODE_NOT_SUPPORTED"
//	@Router			/admin/users/{id}/deletion-preview [post]
func (a *API) previewUserDeletion(w http.ResponseWriter, r *http.Request) {
	actor, id, ok := actorAndID(w, r)
	if !ok {
		return
	}
	var body previewRequestBody
	if !decodeBody(w, r, &body, MaxBodyBytes) {
		return
	}
	if !checkMode(w, r, body.Mode) {
		return
	}

	plan, err := a.service.PreviewUserDeletion(r.Context(), actor, id)
	if err != nil {
		a.fail(w, r, "unable to preview the deletion of a user", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, plan)
}

// deleteUser deletes a user with a decision for every board the user owns alone
//
//	@Summary		Delete a user
//	@Description	Delete a user, the user's notes, votes, reactions, templates and sessions in one transaction and answer with the receipt
//	@Tags			admin
//	@Param			id		path	string			true	"Id of the user"
//	@Param			body	body	deleteUserRequestBody	true	"mode, planVersion of the preview, decisions per board, reasonCode, ticketRef"
//	@Produce		json
//	@Success		200	{object}	DeletionReceipt
//	@Failure		400	{object}	common.APIError	"INVALID_ID, INVALID_REQUEST, INVALID_REASON or INVALID_TICKET_REF"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"USER_NOT_FOUND"
//	@Failure		409	{object}	common.APIError	"DELETION_PLAN_OUTDATED with currentPlan"
//	@Failure		410	{object}	common.APIError	"USER_ALREADY_DELETED with receipt"
//	@Failure		422	{object}	common.APIError	"SELF_DELETION, USER_IS_ADMIN, BOARD_DECISION_MISSING or INVALID_NEW_OWNER"
//	@Failure		501	{object}	common.APIError	"MODE_NOT_SUPPORTED"
//	@Router			/admin/users/{id} [delete]
func (a *API) deleteUser(w http.ResponseWriter, r *http.Request) {
	actor, id, ok := actorAndID(w, r)
	if !ok {
		return
	}
	var body deleteUserRequestBody
	if !decodeBody(w, r, &body, MaxUserDeletionBodyBytes) {
		return
	}
	if body.Mode == nil || body.PlanVersion == nil || *body.PlanVersion == "" {
		invalidRequest(w, r, errors.New("mode and planVersion are required"))
		return
	}
	for _, decision := range body.Boards {
		if decision.Action != ActionDeleteBoard && decision.Action != ActionTransfer {
			invalidRequest(w, r, fmt.Errorf("unknown action %q", decision.Action))
			return
		}
	}
	if !checkMode(w, r, body.Mode) {
		return
	}
	reason, ok := checkReason(w, r, body.ReasonCode, false)
	if !ok {
		return
	}
	ticketRef, ok := checkTicketRef(w, r, body.TicketRef)
	if !ok {
		return
	}
	decisions := body.Boards
	if decisions == nil {
		decisions = []BoardDecision{}
	}

	receipt, err := a.service.DeleteUser(r.Context(), actor, id, UserDeletion{
		PlanVersion: *body.PlanVersion,
		Boards:      decisions,
		ReasonCode:  reason,
		TicketRef:   ticketRef,
	})
	if err != nil {
		a.fail(w, r, "unable to delete a user", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, receipt)
}

// deleteBoard deletes a board
//
//	@Summary		Delete a board
//	@Description	Delete a board with its columns, notes, votings and sessions in one transaction and answer with the receipt
//	@Tags			admin
//	@Param			id		path	string			true	"Id of the board"
//	@Param			body	body	deleteBoardRequestBody	true	"reasonCode and ticketRef"
//	@Produce		json
//	@Success		200	{object}	BoardDeletionReceipt
//	@Failure		400	{object}	common.APIError	"INVALID_ID, INVALID_REQUEST, INVALID_REASON or INVALID_TICKET_REF"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"BOARD_NOT_FOUND"
//	@Failure		410	{object}	common.APIError	"BOARD_ALREADY_DELETED with receipt"
//	@Router			/admin/boards/{id} [delete]
func (a *API) deleteBoard(w http.ResponseWriter, r *http.Request) {
	actor, id, ok := actorAndID(w, r)
	if !ok {
		return
	}
	var body deleteBoardRequestBody
	if !decodeBody(w, r, &body, MaxBodyBytes) {
		return
	}
	reason, ok := checkReason(w, r, body.ReasonCode, true)
	if !ok {
		return
	}
	ticketRef, ok := checkTicketRef(w, r, body.TicketRef)
	if !ok {
		return
	}

	receipt, err := a.service.DeleteBoard(r.Context(), actor, id, BoardDeletion{ReasonCode: reason, TicketRef: ticketRef})
	if err != nil {
		a.fail(w, r, "unable to delete a board", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, receipt)
}

// transferOwnership hands a board over to one of its participants
//
//	@Summary		Transfer the ownership of a board
//	@Description	Make a participant the owner; previousOwner is required if the board has an owner (REMOVE deletes only the session)
//	@Tags			admin
//	@Param			id		path	string			true	"Id of the board"
//	@Param			body	body	transferRequestBody	true	"userId, previousOwner, ticketRef"
//	@Produce		json
//	@Success		200	{object}	adminlookup.BoardSummary
//	@Failure		400	{object}	common.APIError	"INVALID_ID, INVALID_REQUEST, INVALID_TICKET_REF or PREVIOUS_OWNER_REQUIRED"
//	@Failure		401	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError	"BOARD_NOT_FOUND"
//	@Failure		422	{object}	common.APIError	"NOT_A_PARTICIPANT or ALREADY_OWNER"
//	@Router			/admin/boards/{id}/owner [put]
func (a *API) transferOwnership(w http.ResponseWriter, r *http.Request) {
	actor, id, ok := actorAndID(w, r)
	if !ok {
		return
	}
	var body transferRequestBody
	if !decodeBody(w, r, &body, MaxBodyBytes) {
		return
	}
	if body.UserID == nil {
		invalidRequest(w, r, errors.New("userId is required"))
		return
	}
	if body.PreviousOwner != nil && *body.PreviousOwner != auditlog.PreviousOwnerDemoteToModerator && *body.PreviousOwner != auditlog.PreviousOwnerRemove {
		invalidRequest(w, r, fmt.Errorf("unknown handling of the previous owner %q", *body.PreviousOwner))
		return
	}
	ticketRef, ok := checkTicketRef(w, r, body.TicketRef)
	if !ok {
		return
	}

	summary, err := a.service.TransferOwnership(r.Context(), actor, id, OwnerTransfer{UserID: *body.UserID, PreviousOwner: body.PreviousOwner, TicketRef: ticketRef})
	if err != nil {
		a.fail(w, r, "unable to transfer the ownership of a board", err)
		return
	}
	render.Status(r, http.StatusOK)
	render.Respond(w, r, summary)
}

// actorAndID returns the signed-in admin and the id of the path or answers 401 or 400 INVALID_ID.
func actorAndID(w http.ResponseWriter, r *http.Request) (uuid.UUID, uuid.UUID, bool) {
	actor, ok := r.Context().Value(identifiers.UserIdentifier).(uuid.UUID)
	if !ok {
		common.Throw(w, r, &common.APIError{StatusCode: http.StatusUnauthorized, StatusText: "Unauthorized."})
		return uuid.UUID{}, uuid.UUID{}, false
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		common.Throw(w, r, common.BadRequestErrorWithCode(errors.New("invalid id"), CodeInvalidID))
		return uuid.UUID{}, uuid.UUID{}, false
	}
	return actor, id, true
}

// decodeBody reads a JSON object of at most limit bytes without unknown fields or answers 400 INVALID_REQUEST.
func decodeBody(w http.ResponseWriter, r *http.Request, target any, limit int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		invalidRequest(w, r, errors.New("the body is no valid request"))
		return false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		invalidRequest(w, r, errors.New("the body must contain a single object"))
		return false
	}
	return true
}

func invalidRequest(w http.ResponseWriter, r *http.Request, err error) {
	common.Throw(w, r, common.BadRequestErrorWithCode(err, CodeInvalidRequest))
}

// checkMode accepts DELETE, answers 501 for ANONYMIZE and 400 INVALID_REQUEST otherwise.
func checkMode(w http.ResponseWriter, r *http.Request, mode *Mode) bool {
	switch {
	case mode != nil && *mode == ModeDelete:
		return true
	case mode != nil && *mode == ModeAnonymize:
		common.Throw(w, r, notImplemented(ErrModeNotSupported))
	default:
		invalidRequest(w, r, errors.New("mode must be DELETE"))
	}
	return false
}

// checkReason returns the reason code or answers 400 INVALID_REASON; ABANDONED is only allowed for boards.
func checkReason(w http.ResponseWriter, r *http.Request, reason *string, board bool) (string, bool) {
	allowed := []string{auditlog.ReasonDataSubjectRequest, auditlog.ReasonAbuse, auditlog.ReasonOther}
	if board {
		allowed = append(allowed, auditlog.ReasonAbandoned)
	}
	if reason == nil || !slices.Contains(allowed, *reason) {
		common.Throw(w, r, common.BadRequestErrorWithCode(errors.New("unknown or missing reason code"), CodeInvalidReason))
		return "", false
	}
	return *reason, true
}

// checkTicketRef returns the trimmed ticket reference or answers 400 INVALID_TICKET_REF if it is empty, longer
// than 64 characters or contains control characters.
func checkTicketRef(w http.ResponseWriter, r *http.Request, ticketRef *string) (*string, bool) {
	if ticketRef == nil {
		return nil, true
	}
	trimmed := strings.TrimSpace(*ticketRef)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > maxTicketRefLength || strings.ContainsFunc(trimmed, unicode.IsControl) {
		common.Throw(w, r, common.BadRequestErrorWithCode(
			fmt.Errorf("the ticket reference must have 1 to %d characters without control characters", maxTicketRefLength), CodeInvalidTicketRef))
		return nil, false
	}
	return &trimmed, true
}

// errorWithDetails is the error format with the additional fields of 409 and 410.
type errorWithDetails struct {
	Status      string        `json:"status"`
	Error       string        `json:"error"`
	Code        string        `json:"code"`
	CurrentPlan *DeletionPlan `json:"currentPlan,omitempty"`
	Receipt     any           `json:"receipt,omitempty"`
}

func respondWithDetails(w http.ResponseWriter, r *http.Request, status int, body errorWithDetails) {
	render.Status(r, status)
	render.Respond(w, r, body)
}

func (a *API) fail(w http.ResponseWriter, r *http.Request, message string, err error) {
	var outdated *PlanOutdatedError
	var userDeleted *UserAlreadyDeletedError
	var boardDeleted *BoardAlreadyDeletedError
	switch {
	case errors.As(err, &outdated):
		plan := outdated.CurrentPlan
		respondWithDetails(w, r, http.StatusConflict, errorWithDetails{Status: "Conflict", Error: err.Error(), Code: CodeDeletionPlanOutdated, CurrentPlan: &plan})
	case errors.As(err, &userDeleted):
		respondWithDetails(w, r, http.StatusGone, errorWithDetails{Status: "Gone.", Error: err.Error(), Code: CodeUserAlreadyDeleted, Receipt: userDeleted.Receipt})
	case errors.As(err, &boardDeleted):
		respondWithDetails(w, r, http.StatusGone, errorWithDetails{Status: "Gone.", Error: err.Error(), Code: CodeBoardAlreadyDeleted, Receipt: boardDeleted.Receipt})
	case errors.Is(err, ErrUserNotFound):
		common.Throw(w, r, notFound(ErrUserNotFound, CodeUserNotFound))
	case errors.Is(err, ErrBoardNotFound):
		common.Throw(w, r, notFound(ErrBoardNotFound, CodeBoardNotFound))
	case errors.Is(err, ErrPreviousOwnerRequired):
		common.Throw(w, r, common.BadRequestErrorWithCode(ErrPreviousOwnerRequired, CodePreviousOwnerRequired))
	case errors.Is(err, ErrModeNotSupported):
		common.Throw(w, r, notImplemented(ErrModeNotSupported))
	case errors.Is(err, ErrLockTimeout):
		logger.FromRequest(r).Warnw(message, "err", err)
		common.Throw(w, r, &common.APIError{StatusCode: http.StatusServiceUnavailable, StatusText: "Service unavailable.", ErrorText: "try again later"})
	default:
		if code, ok := unprocessableCode(err); ok {
			common.Throw(w, r, common.UnprocessableEntityErrorWithCode(err, code))
			return
		}
		logger.FromRequest(r).Errorw(message, "err", err)
		common.Throw(w, r, common.InternalServerError)
	}
}

// unprocessableCode returns the code of the rules a request can break (422).
func unprocessableCode(err error) (string, bool) {
	for sentinel, code := range map[error]string{
		ErrSelfDeletion:         CodeSelfDeletion,
		ErrUserIsAdmin:          CodeUserIsAdmin,
		ErrBoardDecisionMissing: CodeBoardDecisionMissing,
		ErrInvalidNewOwner:      CodeInvalidNewOwner,
		ErrNotAParticipant:      CodeNotAParticipant,
		ErrAlreadyOwner:         CodeAlreadyOwner,
	} {
		if errors.Is(err, sentinel) {
			return code, true
		}
	}
	return "", false
}

func notFound(err error, code string) *common.APIError {
	return &common.APIError{Err: err, StatusCode: http.StatusNotFound, StatusText: "Resource not found.", ErrorText: err.Error(), Code: code}
}

func notImplemented(err error) *common.APIError {
	return &common.APIError{Err: err, StatusCode: http.StatusNotImplemented, StatusText: "Not implemented.", ErrorText: err.Error(), Code: CodeModeNotSupported}
}
