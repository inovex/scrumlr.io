package adminlookup

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"uuid"

	"scrumlr.io/server/common"
)

// Machine readable error codes of the lookup endpoints.
const (
	CodeInvalidID         = "INVALID_ID"
	CodeInvalidCursor     = "INVALID_CURSOR"
	CodeInvalidLimit      = "INVALID_LIMIT"
	CodeInvalidFilter     = "INVALID_FILTER"
	CodeInvalidQuery      = "INVALID_QUERY"
	CodeQueryTooShort     = "QUERY_TOO_SHORT"
	CodeInvalidBoardQuery = "INVALID_BOARD_QUERY"
	CodeUserNotFound      = "USER_NOT_FOUND"
	CodeBoardNotFound     = "BOARD_NOT_FOUND"
)

var (
	ErrUserNotFound      = errors.New("user not found")
	ErrBoardNotFound     = errors.New("board not found")
	ErrQueryTooShort     = errors.New("the search term is too short: a name needs at least 3 characters, \"sub:\" needs a subject")
	ErrInvalidFilter     = errors.New("unknown account type")
	ErrInvalidQuery      = errors.New("the search term contains control characters")
	ErrInvalidBoardQuery = errors.New("a board is found by its id or link only")
	ErrInvalidCursor     = errors.New("invalid cursor")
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

// ParseSearchQuery interprets the trimmed term: UUID, board link, "sub:" subject (not empty) or name prefix of at
// least MinNameQueryLength characters (ErrQueryTooShort). Control characters are ErrInvalidQuery, an unknown account
// type is ErrInvalidFilter.
func ParseSearchQuery(query, accountType string) (SearchQuery, error) {
	var filter *common.AccountType
	if accountType != "" {
		parsed, err := common.NewAccountType(accountType)
		if err != nil {
			return SearchQuery{}, ErrInvalidFilter
		}
		filter = &parsed
	}

	term := strings.TrimSpace(query)
	if !isPrintable(term) {
		return SearchQuery{}, ErrInvalidQuery
	}
	if id, err := uuid.Parse(term); err == nil && isPlainUUID(term) {
		return SearchQuery{Kind: QueryByID, ID: id, AccountType: filter}, nil
	}
	if id, ok := boardLinkID(term); ok {
		return SearchQuery{Kind: QueryByBoardLink, ID: id, AccountType: filter}, nil
	}
	if len(term) >= len(subjectPrefix) && strings.EqualFold(term[:len(subjectPrefix)], subjectPrefix) {
		subject := strings.TrimSpace(term[len(subjectPrefix):])
		if subject == "" {
			return SearchQuery{}, ErrQueryTooShort
		}
		return SearchQuery{Kind: QueryBySubject, Subject: subject, AccountType: filter}, nil
	}
	if utf8.RuneCountInString(term) < MinNameQueryLength {
		return SearchQuery{}, ErrQueryTooShort
	}
	return SearchQuery{Kind: QueryByName, NamePrefix: term, AccountType: filter}, nil
}

// isPrintable tells whether s is valid UTF-8 without control characters (NUL, line breaks, escapes, …).
func isPrintable(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// subjectPrefix marks a search for the subject of a login provider (case is ignored).
const subjectPrefix = "sub:"

// boardLinkPath precedes the board id in a link to a board.
const boardLinkPath = "/board/"

// isPlainUUID tells whether s is a UUID in its canonical 36 character form (uuid.Parse also accepts other forms).
func isPlainUUID(s string) bool {
	return len(s) == 36
}

// boardLinkID returns the board id of a link like https://host/board/<uuid> or /board/<uuid>.
func boardLinkID(s string) (uuid.UUID, bool) {
	index := strings.LastIndex(s, boardLinkPath)
	if index < 0 {
		return uuid.UUID{}, false
	}
	rest := s[index+len(boardLinkPath):]
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		rest = rest[:end]
	}
	if !isPlainUUID(rest) {
		return uuid.UUID{}, false
	}
	id, err := uuid.Parse(rest)
	return id, err == nil
}

// ParseBoardQuery returns the board id of a UUID or board link; anything else is ErrInvalidBoardQuery.
func ParseBoardQuery(query string) (uuid.UUID, error) {
	term := strings.TrimSpace(query)
	if isPlainUUID(term) {
		if id, err := uuid.Parse(term); err == nil {
			return id, nil
		}
	}
	if id, ok := boardLinkID(term); ok {
		return id, nil
	}
	return uuid.UUID{}, ErrInvalidBoardQuery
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
	buf := make([]byte, cursorLength)
	buf[0] = byte(position.Rank)
	binary.BigEndian.PutUint64(buf[1:9], uint64(position.At.UnixNano()))
	copy(buf[9:], position.ID[:])
	return base64.RawURLEncoding.EncodeToString(buf)
}

// cursorLength is the size of a decoded cursor: rank, time in unix nanoseconds and id.
const cursorLength = 1 + 8 + 16

// maxRank is the rank of participants, the last in the order of roles.
const maxRank = 2

// DecodeCursor returns the position of a cursor created by EncodeCursor, otherwise ErrInvalidCursor.
func DecodeCursor(cursor string) (Keyset, error) {
	buf, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil || len(buf) != cursorLength || buf[0] > maxRank {
		return Keyset{}, ErrInvalidCursor
	}
	var id uuid.UUID
	copy(id[:], buf[9:])
	return Keyset{
		Rank: int(buf[0]),
		At:   time.Unix(0, int64(binary.BigEndian.Uint64(buf[1:9]))).UTC(),
		ID:   id,
	}, nil
}
