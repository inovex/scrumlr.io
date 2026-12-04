// Package adminlookup lets instance admins find users and boards (by id, name prefix, provider subject or board
// link) and see their metadata and counts, never contents (notes, columns, descriptions, avatars, full subjects).
package adminlookup

import (
	"time"

	"uuid"

	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// MatchedBy tells why a user was found.
type MatchedBy string

const (
	MatchedByID              MatchedBy = "id"
	MatchedByName            MatchedBy = "name"
	MatchedByProviderSubject MatchedBy = "providerSubject"
	MatchedByBoard           MatchedBy = "board"
)

// Bounds of the search and the pages.
const (
	// MinNameQueryLength is the minimum number of characters (not bytes) of a name search.
	MinNameQueryLength = 3
	// MaxSearchResults is the maximum number of users a search returns; more set Truncated.
	MaxSearchResults = 20

	DefaultUserBoardsLimit     = 50
	MaxUserBoardsLimit         = 100
	DefaultParticipantsLimit   = 50
	MaxParticipantsLimit       = 100
	DefaultOrphanedBoardsLimit = 20
	MaxOrphanedBoardsLimit     = 50
)

// UserHit is a user found by GET /admin/users. It carries no avatar and no provider subject.
type UserHit struct {
	ID          uuid.UUID          `json:"id"`
	Name        string             `json:"name"`
	AccountType common.AccountType `json:"accountType"`
	// ProviderName is the slug of the OIDC provider or the lower case account type (e.g. google); null for anonymous users.
	ProviderName *string            `json:"providerName"`
	CreatedAt    time.Time          `json:"createdAt"`
	BoardCount   int                `json:"boardCount"`
	InstanceRole users.InstanceRole `json:"instanceRole"`
	MatchedBy    MatchedBy          `json:"matchedBy"`
}

// BoardRef names a board whose id was searched for.
type BoardRef struct {
	ID   uuid.UUID `json:"id"`
	Name *string   `json:"name"`
}

// SearchResult is the body of GET /admin/users.
type SearchResult struct {
	Users      []UserHit `json:"users"`
	BoardMatch *BoardRef `json:"boardMatch"`
	Truncated  bool      `json:"truncated"`
}

// Identity is a login identity of a user; the subject is masked to its last four characters.
type Identity struct {
	ProviderType common.AccountType `json:"providerType"`
	ProviderName *string            `json:"providerName"`
	SubjectHint  string             `json:"subjectHint"`
}

// UserCounts are the numbers of things a user created or owns alone.
type UserCounts struct {
	Notes           int `json:"notes"`
	Votes           int `json:"votes"`
	Reactions       int `json:"reactions"`
	Templates       int `json:"templates"`
	SoleOwnerBoards int `json:"soleOwnerBoards"`
}

// UserDetail is the body of GET /admin/users/{id}. The first five fields keep the meaning they had before
// (preview before granting the admin role).
type UserDetail struct {
	ID           uuid.UUID          `json:"id"`
	Name         string             `json:"name"`
	AccountType  common.AccountType `json:"accountType"`
	InstanceRole users.InstanceRole `json:"instanceRole"`
	BoardCount   int                `json:"boardCount"`
	CreatedAt    time.Time          `json:"createdAt"`
	// Current marks the requesting admin.
	Current    bool       `json:"current"`
	Identities []Identity `json:"identities"`
	Counts     UserCounts `json:"counts"`
}

// UserBoard is a board a user has a session on.
type UserBoard struct {
	ID       uuid.UUID `json:"id"`
	Name     *string   `json:"name"`
	Role     role.Role `json:"role"`
	JoinedAt time.Time `json:"joinedAt"`
	// SoleOwner is true if the user is OWNER and no other OWNER exists.
	SoleOwner        bool `json:"soleOwner"`
	ParticipantCount int  `json:"participantCount"`
}

// UserBoardsPage is the body of GET /admin/users/{id}/boards.
type UserBoardsPage struct {
	Boards     []UserBoard `json:"boards"`
	NextCursor *string     `json:"nextCursor"`
}

// UserRef names a user.
type UserRef struct {
	ID          uuid.UUID          `json:"id"`
	Name        string             `json:"name"`
	AccountType common.AccountType `json:"accountType"`
}

// BoardSummary is a board as listed for admins, without description and contents.
type BoardSummary struct {
	ID               uuid.UUID           `json:"id"`
	Name             *string             `json:"name"`
	CreatedAt        time.Time           `json:"createdAt"`
	LastModifiedAt   time.Time           `json:"lastModifiedAt"`
	AccessPolicy     boards.AccessPolicy `json:"accessPolicy"`
	ParticipantCount int                 `json:"participantCount"`
	// Owner is null for orphaned boards (no OWNER session).
	Owner *UserRef `json:"owner"`
}

// BoardCounts are the numbers of columns, notes and votings of a board.
type BoardCounts struct {
	Columns int `json:"columns"`
	Notes   int `json:"notes"`
	Votings int `json:"votings"`
}

// BoardDetail is the body of GET /admin/boards/{id}.
type BoardDetail struct {
	BoardSummary
	Counts BoardCounts `json:"counts"`
}

// BoardMatches is the body of GET /admin/boards?query= (zero or one board).
type BoardMatches struct {
	Boards []BoardSummary `json:"boards"`
}

// BoardsPage is the body of GET /admin/boards?orphaned=true.
type BoardsPage struct {
	Boards     []BoardSummary `json:"boards"`
	NextCursor *string        `json:"nextCursor"`
}

// Participant is a user with a session on a board.
type Participant struct {
	ID          uuid.UUID          `json:"id"`
	Name        string             `json:"name"`
	Role        role.Role          `json:"role"`
	AccountType common.AccountType `json:"accountType"`
	Banned      bool               `json:"banned"`
	JoinedAt    time.Time          `json:"joinedAt"`
}

// ParticipantsPage is the body of GET /admin/boards/{id}/participants.
type ParticipantsPage struct {
	Participants []Participant `json:"participants"`
	NextCursor   *string       `json:"nextCursor"`
}
