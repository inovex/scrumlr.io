package adminlookup

import (
	"errors"
	"time"

	"uuid"

	"scrumlr.io/server/common"
)

// Machine readable error codes of the lookup endpoints.
const (
	CodeInvalidID         = "INVALID_ID"
	CodeInvalidCursor     = "INVALID_CURSOR"
	CodeInvalidLimit      = "INVALID_LIMIT"
	CodeInvalidFilter     = "INVALID_FILTER"
	CodeQueryTooShort     = "QUERY_TOO_SHORT"
	CodeInvalidBoardQuery = "INVALID_BOARD_QUERY"
	CodeUserNotFound      = "USER_NOT_FOUND"
	CodeBoardNotFound     = "BOARD_NOT_FOUND"
)

var (
	ErrUserNotFound      = errors.New("user not found")
	ErrBoardNotFound     = errors.New("board not found")
	ErrQueryTooShort     = errors.New("the name search needs at least 3 characters")
	ErrInvalidFilter     = errors.New("unknown account type")
	ErrInvalidBoardQuery = errors.New("a board is found by its id or link only")
	ErrInvalidCursor     = errors.New("invalid cursor")

	errNotImplemented = errors.New("not implemented")
)

// QueryKind tells how a search term is interpreted.
type QueryKind int

const (
	// QueryByID is a UUID: the id of a user or of a board.
	QueryByID QueryKind = iota + 1
	// QueryByBoardLink is a link to a board (…/board/<uuid>).
	QueryByBoardLink
	// QueryBySubject is "sub:<subject>", the subject of a login provider.
	QueryBySubject
	// QueryByName is a name prefix.
	QueryByName
)

// SearchQuery is the interpreted search term of GET /admin/users.
type SearchQuery struct {
	Kind QueryKind
	// ID is set for QueryByID and QueryByBoardLink.
	ID uuid.UUID
	// Subject is set for QueryBySubject.
	Subject string
	// NamePrefix is set for QueryByName (trimmed, case kept).
	NamePrefix string
	// AccountType restricts the found users; nil finds all.
	AccountType *common.AccountType
}

// ParseSearchQuery interprets the trimmed term: UUID, board link, "sub:" subject or name prefix of at least
// MinNameQueryLength characters (ErrQueryTooShort). An unknown account type is ErrInvalidFilter.
func ParseSearchQuery(query, accountType string) (SearchQuery, error) {
	return SearchQuery{}, errNotImplemented
}

// ParseBoardQuery returns the board id of a UUID or board link; anything else is ErrInvalidBoardQuery.
func ParseBoardQuery(query string) (uuid.UUID, error) {
	return uuid.UUID{}, errNotImplemented
}

// Keyset is the position after which a page continues. Rank orders participants by role (OWNER 0, MODERATOR 1,
// PARTICIPANT 2) and is 0 for boards; At is the joinedAt or lastModifiedAt of the last item; ID its id.
type Keyset struct {
	Rank int
	At   time.Time
	ID   uuid.UUID
}

// PageRequest is the position and size of a page.
type PageRequest struct {
	After *Keyset
	Limit int
}

// EncodeCursor returns the opaque (base64url) cursor of a position.
func EncodeCursor(position Keyset) string {
	return ""
}

// DecodeCursor returns the position of a cursor created by EncodeCursor, otherwise ErrInvalidCursor.
func DecodeCursor(cursor string) (Keyset, error) {
	return Keyset{}, errNotImplemented
}
