package adminlookup

import (
	"context"
	"time"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// DatabaseUser is a user with the stored instance role, the number of board sessions and, for OIDC users, the
// provider (slug is nil for the provider of the deployment and for deleted providers).
type DatabaseUser struct {
	ID               uuid.UUID
	Name             string
	AccountType      common.AccountType
	CreatedAt        time.Time
	InstanceRole     users.InstanceRole
	BoardCount       int
	OIDCProviderID   *uuid.UUID
	OIDCProviderSlug *string
}

// DatabaseIdentity is a row of one of the provider tables (github_users, …, oidc_users) with its full subject.
type DatabaseIdentity struct {
	ProviderType     common.AccountType
	OIDCProviderID   *uuid.UUID
	OIDCProviderSlug *string
	Subject          string
}

// DatabaseUserBoard is a board session of a user with the number of OWNER sessions on that board.
type DatabaseUserBoard struct {
	ID               uuid.UUID
	Name             *string
	Role             role.Role
	JoinedAt         time.Time
	OwnerCount       int
	ParticipantCount int
}

// DatabaseBoard is a board with its first OWNER (by joinedAt), if any.
type DatabaseBoard struct {
	ID               uuid.UUID
	Name             *string
	CreatedAt        time.Time
	LastModifiedAt   time.Time
	AccessPolicy     boards.AccessPolicy
	ParticipantCount int
	OwnerID          *uuid.UUID
	OwnerName        *string
	OwnerAccountType *common.AccountType
}

// DatabaseParticipant is a board session with the user's name and account type.
type DatabaseParticipant struct {
	UserID      uuid.UUID
	Name        string
	Role        role.Role
	AccountType common.AccountType
	Banned      bool
	JoinedAt    time.Time
}

// Database reads users and boards for admins. Single lookups return sql.ErrNoRows if nothing exists.
type Database interface {
	GetUser(ctx context.Context, id uuid.UUID) (DatabaseUser, error)
	// FindUsersByNamePrefix finds users whose name starts with prefix, ignoring case; % and _ in prefix are
	// literal. Sorted by name, createdAt; at most limit users.
	FindUsersByNamePrefix(ctx context.Context, prefix string, accountType *common.AccountType, limit int) ([]DatabaseUser, error)
	// FindUsersBySubject finds users whose subject in any provider table equals subject.
	FindUsersBySubject(ctx context.Context, subject string, accountType *common.AccountType) ([]DatabaseUser, error)
	GetIdentities(ctx context.Context, userID uuid.UUID) ([]DatabaseIdentity, error)
	GetUserCounts(ctx context.Context, userID uuid.UUID) (UserCounts, error)
	// ListUserBoards lists the board sessions of a user sorted by joinedAt DESC, board id, after the keyset.
	ListUserBoards(ctx context.Context, userID uuid.UUID, after *Keyset, limit int) ([]DatabaseUserBoard, error)
	GetBoard(ctx context.Context, id uuid.UUID) (DatabaseBoard, error)
	// ListOrphanedBoards lists boards without OWNER session sorted by lastModifiedAt DESC, id, after the keyset.
	ListOrphanedBoards(ctx context.Context, after *Keyset, limit int) ([]DatabaseBoard, error)
	GetBoardCounts(ctx context.Context, boardID uuid.UUID) (BoardCounts, error)
	// ListParticipants lists the sessions of a board sorted by role (OWNER, MODERATOR, PARTICIPANT), joinedAt,
	// user id, after the keyset.
	ListParticipants(ctx context.Context, boardID uuid.UUID, after *Keyset, limit int) ([]DatabaseParticipant, error)
}

type database struct {
	db *bun.DB
}

// NewDatabase returns the Database reading from db.
func NewDatabase(db *bun.DB) Database {
	return &database{db: db}
}

// escapeLike escapes \, % and _ so they match literally in a LIKE pattern (escape character \).
func escapeLike(s string) string {
	return ""
}

func (d *database) GetUser(context.Context, uuid.UUID) (DatabaseUser, error) {
	return DatabaseUser{}, errNotImplemented
}

func (d *database) FindUsersByNamePrefix(context.Context, string, *common.AccountType, int) ([]DatabaseUser, error) {
	return nil, errNotImplemented
}

func (d *database) FindUsersBySubject(context.Context, string, *common.AccountType) ([]DatabaseUser, error) {
	return nil, errNotImplemented
}

func (d *database) GetIdentities(context.Context, uuid.UUID) ([]DatabaseIdentity, error) {
	return nil, errNotImplemented
}

func (d *database) GetUserCounts(context.Context, uuid.UUID) (UserCounts, error) {
	return UserCounts{}, errNotImplemented
}

func (d *database) ListUserBoards(context.Context, uuid.UUID, *Keyset, int) ([]DatabaseUserBoard, error) {
	return nil, errNotImplemented
}

func (d *database) GetBoard(context.Context, uuid.UUID) (DatabaseBoard, error) {
	return DatabaseBoard{}, errNotImplemented
}

func (d *database) ListOrphanedBoards(context.Context, *Keyset, int) ([]DatabaseBoard, error) {
	return nil, errNotImplemented
}

func (d *database) GetBoardCounts(context.Context, uuid.UUID) (BoardCounts, error) {
	return BoardCounts{}, errNotImplemented
}

func (d *database) ListParticipants(context.Context, uuid.UUID, *Keyset, int) ([]DatabaseParticipant, error) {
	return nil, errNotImplemented
}
