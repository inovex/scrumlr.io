package dataprotection

import (
	"context"
	"errors"
	"time"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/adminlookup"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/role"
)

// StatementTimeout bounds every statement of a deletion or transfer (SET LOCAL statement_timeout).
const StatementTimeout = 30 * time.Second

var errNotImplemented = errors.New("not implemented")

// Database runs the changes of this package in one transaction and finds earlier deletions in the audit log.
type Database interface {
	// RunInTx runs fn in one transaction with the StatementTimeout. The transaction commits when fn returns nil and
	// rolls back otherwise; the error of fn is returned.
	RunInTx(ctx context.Context, fn func(ctx context.Context, tx TxDatabase) error) error
	// FindAuditEntry returns the latest audit log entry of the action on the target; sql.ErrNoRows if there is none.
	FindAuditEntry(ctx context.Context, action auditlog.Action, targetID uuid.UUID) (auditlog.DatabaseEntry, error)
}

// TxDatabase are the steps of a deletion or transfer within one transaction. Missing rows are sql.ErrNoRows.
type TxDatabase interface {
	// IDB is the transaction, e.g. to write the audit log entry with auditlog.Writer.WriteTx.
	IDB() bun.IDB

	// GetUser reads a user without locking it.
	GetUser(ctx context.Context, id uuid.UUID) (User, error)
	// LockUser reads a user with SELECT … FOR UPDATE.
	LockUser(ctx context.Context, id uuid.UUID) (User, error)
	// SoleOwnedBoards returns the boards on which the user is the only OWNER, with all other sessions.
	SoleOwnedBoards(ctx context.Context, userID uuid.UUID) ([]OwnedBoard, error)
	// CountUserData counts the notes, votes, reactions, templates and boards of the user and the votes and reactions
	// of other users on the notes of the user.
	CountUserData(ctx context.Context, userID uuid.UUID) (PlanCounts, error)
	// MemberBoards returns the boards the user has a session on.
	MemberBoards(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// ReleaseSharedNotes sets boards.shared_note to null where a note of the user is shared.
	ReleaseSharedNotes(ctx context.Context, userID uuid.UUID) error
	// ReparentForeignStackChildren hands every stack of a note of the user with children of other users over to the
	// child with the highest rank, like the deletion of a single note.
	ReparentForeignStackChildren(ctx context.Context, userID uuid.UUID) error
	// DeleteNotes deletes all notes of the user.
	DeleteNotes(ctx context.Context, userID uuid.UUID) error
	// DeleteUser deletes the user; sessions, requests, votes, reactions, identities and templates cascade.
	DeleteUser(ctx context.Context, userID uuid.UUID) error

	// LockBoard reads a board with SELECT … FOR UPDATE.
	LockBoard(ctx context.Context, id uuid.UUID) (Board, error)
	// CountBoardData counts the notes and participants of a board.
	CountBoardData(ctx context.Context, boardID uuid.UUID) (auditlog.BoardDeletionCounts, error)
	// DeleteBoard deletes the board; columns, notes, votings and sessions cascade.
	DeleteBoard(ctx context.Context, boardID uuid.UUID) error
	// GetParticipant returns the session of the user on the board.
	GetParticipant(ctx context.Context, boardID, userID uuid.UUID) (Participant, error)
	// BoardOwners returns the users with an OWNER session on the board.
	BoardOwners(ctx context.Context, boardID uuid.UUID) ([]uuid.UUID, error)
	// SetRole changes the role of the session of the user on the board.
	SetRole(ctx context.Context, boardID, userID uuid.UUID, role role.Role) error
	// RemoveParticipant deletes the session of the user on the board; the notes of the user stay.
	RemoveParticipant(ctx context.Context, boardID, userID uuid.UUID) error
	// GetBoardSummary returns the board as listed for admins.
	GetBoardSummary(ctx context.Context, boardID uuid.UUID) (adminlookup.BoardSummary, error)
}

type database struct {
	db *bun.DB
}

// NewDatabase returns the Database on the given connection.
func NewDatabase(db *bun.DB) Database {
	return &database{db: db}
}

func (d *database) RunInTx(ctx context.Context, fn func(ctx context.Context, tx TxDatabase) error) error {
	return errNotImplemented
}

func (d *database) FindAuditEntry(ctx context.Context, action auditlog.Action, targetID uuid.UUID) (auditlog.DatabaseEntry, error) {
	return auditlog.DatabaseEntry{}, errNotImplemented
}
