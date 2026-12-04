package api

import (
	"database/sql"
	"errors"

	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
)

// Machine readable codes of rejected requests, sent to clients as "code".
const (
	codeAnonymousJoinDisabled    = "ANONYMOUS_JOIN_DISABLED"
	codeAnonymousHistoryDisabled = "ANONYMOUS_HISTORY_DISABLED"
	codeAccessPolicyNotAllowed   = "ACCESS_POLICY_NOT_ALLOWED"
)

const decodeFailureMessage = "failed to decode body"

// mapError translates domain and database errors to HTTP API Errors.
func mapError(err error) error {
	if err == nil {
		return nil
	}

	// DB "no rows" error is a common case for "not found"
	if errors.Is(err, sql.ErrNoRows) {
		return common.NotFoundError
	}

	if errors.Is(err, boards.ErrAnonymousJoinDisabled) {
		return common.ForbiddenErrorWithCode(err, codeAnonymousJoinDisabled)
	}
	if errors.Is(err, boards.ErrAccessPolicyNotAllowed) {
		return common.BadRequestErrorWithCode(err, codeAccessPolicyNotAllowed)
	}

	var s interface{ Status() string }
	if errors.As(err, &s) {
		switch s.Status() {
		case "BAD_REQUEST":
			return common.BadRequestError(err)
		case "FORBIDDEN":
			return common.ForbiddenError(err)
		case "NOT_FOUND":
			return common.NotFoundError
		case "CONFLICT":
			return common.ConflictError(err)
		}
	}

	return common.InternalServerError
}
