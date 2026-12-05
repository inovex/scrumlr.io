package dataprotection

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/adminlookup"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// StatementTimeout bounds every statement of a deletion or transfer (SET LOCAL statement_timeout).
const StatementTimeout = 30 * time.Second

// LockTimeout bounds the wait for every lock of a deletion or transfer (SET LOCAL lock_timeout).
const LockTimeout = 10 * time.Second

// userDeletionLock is the key of the transaction level advisory lock that runs user deletions one after another.
// Deletions are rare; one at a time keeps their row locks from deadlocking each other.
const userDeletionLock int64 = 0x5c41_d0e1_e7e0

var (
	// ErrTxConflict marks a transaction that failed because of a deadlock or a serialization failure; it can be
	// run again.
	ErrTxConflict = errors.New("the transaction conflicted with another one")
	// ErrLockTimeout marks a transaction that waited longer than LockTimeout for a lock.
	ErrLockTimeout = errors.New("waited too long for a lock")
)

// classifyTxError marks deadlocks and serialization failures with ErrTxConflict and lock timeouts with
// ErrLockTimeout; the error of the driver stays available. Other errors are returned unchanged.
func classifyTxError(err error) error {
	var driver interface{ SQLState() string }
	if err == nil || !errors.As(err, &driver) {
		return err
	}
	switch driver.SQLState() {
	case "40P01", "40001":
		return fmt.Errorf("%w: %w", ErrTxConflict, err)
	case "55P03":
		return fmt.Errorf("%w: %w", ErrLockTimeout, err)
	}
	return err
}

// Database runs the changes of this package in one transaction and finds earlier deletions in the audit log.
type Database interface {
	// RunInTx runs fn in one transaction with the StatementTimeout and the LockTimeout. The transaction commits when
	// fn returns nil and rolls back otherwise; the error of fn is returned, deadlocks and serialization failures
	// marked with ErrTxConflict and lock timeouts with ErrLockTimeout.
	RunInTx(ctx context.Context, fn func(ctx context.Context, tx TxDatabase) error) error
	// FindAuditEntry returns the latest audit log entry of the action on the target; sql.ErrNoRows if there is none.
	FindAuditEntry(ctx context.Context, action auditlog.Action, targetID uuid.UUID) (auditlog.DatabaseEntry, error)
}

// TxDatabase are the steps of a deletion or transfer within one transaction. Missing rows are sql.ErrNoRows.
type TxDatabase interface {
	// IDB is the transaction, e.g. to write the audit log entry with auditlog.Writer.WriteTx.
	IDB() bun.IDB

	// LockDeletions waits for other user deletions; the lock is held until the end of the transaction.
	LockDeletions(ctx context.Context) error
	// LockSoleOwnedBoards locks the boards on which the user is the only OWNER with SELECT … FOR UPDATE, in the
	// order of their ids, like a transfer that locks its board first.
	LockSoleOwnedBoards(ctx context.Context, userID uuid.UUID) error
	// LockUserKey keeps the user from being deleted until the end of the transaction (FOR KEY SHARE);
	// sql.ErrNoRows if the user does not exist anymore.
	LockUserKey(ctx context.Context, userID uuid.UUID) error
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
	// ReleaseSharedNotes sets boards.shared_note to null where a note of the user is shared and returns these boards.
	ReleaseSharedNotes(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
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
	err := d.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, limit := range []string{
			fmt.Sprintf("set local statement_timeout = %d", StatementTimeout.Milliseconds()),
			fmt.Sprintf("set local lock_timeout = %d", LockTimeout.Milliseconds()),
		} {
			if _, err := tx.ExecContext(ctx, limit); err != nil {
				return fmt.Errorf("unable to limit the transaction: %w", err)
			}
		}
		return fn(ctx, &txDatabase{tx: tx})
	})
	return classifyTxError(err)
}

func (d *database) FindAuditEntry(ctx context.Context, action auditlog.Action, targetID uuid.UUID) (auditlog.DatabaseEntry, error) {
	var entry auditlog.DatabaseEntry
	err := d.db.NewSelect().
		Model(&entry).
		Where("action = ?", action).
		Where("target_id = ?", targetID.String()).
		OrderExpr("occurred_at desc, id desc").
		Limit(1).
		Scan(ctx)
	return entry, err
}

type txDatabase struct {
	tx bun.Tx
}

func (t *txDatabase) IDB() bun.IDB {
	return t.tx
}

// databaseUser is a user with the OIDC provider of the user, if any (slug nil for the provider of the deployment
// and for deleted providers).
type databaseUser struct {
	ID               uuid.UUID          `bun:"id,type:uuid"`
	Name             string             `bun:"name"`
	AccountType      common.AccountType `bun:"account_type"`
	InstanceRole     users.InstanceRole `bun:"instance_role"`
	OIDCProviderID   *uuid.UUID         `bun:"oidc_provider_id,type:uuid"`
	OIDCProviderSlug *string            `bun:"oidc_provider_slug"`
}

const selectUser = `
select u.id, u.name, u.account_type, u.instance_role,
       o.provider_id as oidc_provider_id, o.slug as oidc_provider_slug
from users u
left join lateral (
    select ou.provider_id, ap.slug
    from oidc_users ou
    left join auth_providers ap on ap.id = ou.provider_id
    where ou."user" = u.id
    order by ap.slug nulls last, ou.provider_id
    limit 1
) o on true
where u.id = ?`

func (t *txDatabase) readUser(ctx context.Context, query string, id uuid.UUID) (User, error) {
	var user databaseUser
	if err := t.tx.NewRaw(query, id).Scan(ctx, &user); err != nil {
		return User{}, err
	}
	return User(user), nil
}

func (t *txDatabase) LockDeletions(ctx context.Context) error {
	_, err := t.tx.ExecContext(ctx, `select pg_advisory_xact_lock(?)`, userDeletionLock)
	return err
}

func (t *txDatabase) LockSoleOwnedBoards(ctx context.Context, userID uuid.UUID) error {
	locked := []databaseID{}
	return t.tx.NewRaw(`select b.id from boards b where b.id in (`+soleOwnedBoardsOf+`) order by b.id for update of b`, userID).Scan(ctx, &locked)
}

func (t *txDatabase) LockUserKey(ctx context.Context, userID uuid.UUID) error {
	var locked databaseID
	return t.tx.NewRaw(`select id from users where id = ? for key share`, userID).Scan(ctx, &locked)
}

func (t *txDatabase) GetUser(ctx context.Context, id uuid.UUID) (User, error) {
	return t.readUser(ctx, selectUser, id)
}

func (t *txDatabase) LockUser(ctx context.Context, id uuid.UUID) (User, error) {
	return t.readUser(ctx, selectUser+` for update of u`, id)
}

// soleOwnedBoardsOf selects the ids (board) of the boards on which the user ?0 is the only OWNER.
const soleOwnedBoardsOf = `
select own.board
from board_sessions own
where own."user" = ?0 and own.role = 'OWNER'
  and not exists (select 1 from board_sessions o where o.board = own.board and o.role = 'OWNER' and o."user" <> own."user")`

type databaseOwnedBoard struct {
	ID               uuid.UUID `bun:"id,type:uuid"`
	Name             *string   `bun:"name"`
	ParticipantCount int       `bun:"participant_count"`
}

type databaseParticipant struct {
	BoardID     uuid.UUID          `bun:"board_id,type:uuid"`
	UserID      uuid.UUID          `bun:"user_id,type:uuid"`
	Name        string             `bun:"name"`
	Role        role.Role          `bun:"role"`
	AccountType common.AccountType `bun:"account_type"`
	Banned      bool               `bun:"banned"`
	JoinedAt    time.Time          `bun:"joined_at"`
}

func (p databaseParticipant) participant() Participant {
	return Participant{UserID: p.UserID, Name: p.Name, Role: p.Role, AccountType: p.AccountType, Banned: p.Banned, JoinedAt: p.JoinedAt}
}

const selectParticipants = `
select s.board as board_id, s."user" as user_id, u.name, s.role, u.account_type, s.banned, s.created_at as joined_at
from board_sessions s
join users u on u.id = s."user"`

func (t *txDatabase) SoleOwnedBoards(ctx context.Context, userID uuid.UUID) ([]OwnedBoard, error) {
	boards := []databaseOwnedBoard{}
	err := t.tx.NewRaw(`
select b.id, b.name, (select count(*) from board_sessions ps where ps.board = b.id) as participant_count
from boards b
where b.id in (`+soleOwnedBoardsOf+`)
order by b.id`, userID).Scan(ctx, &boards)
	if err != nil {
		return nil, err
	}

	participants := []databaseParticipant{}
	err = t.tx.NewRaw(selectParticipants+`
where s."user" <> ?0 and s.board in (`+soleOwnedBoardsOf+`)
order by s.board, s.created_at, s."user"`, userID).Scan(ctx, &participants)
	if err != nil {
		return nil, err
	}

	byBoard := map[uuid.UUID][]Participant{}
	for _, p := range participants {
		byBoard[p.BoardID] = append(byBoard[p.BoardID], p.participant())
	}
	owned := make([]OwnedBoard, 0, len(boards))
	for _, board := range boards {
		others := byBoard[board.ID]
		if others == nil {
			others = []Participant{}
		}
		owned = append(owned, OwnedBoard{ID: board.ID, Name: board.Name, ParticipantCount: board.ParticipantCount, Participants: others})
	}
	return owned, nil
}

type databasePlanCounts struct {
	Notes                   int `bun:"notes"`
	Votes                   int `bun:"votes"`
	Reactions               int `bun:"reactions"`
	Templates               int `bun:"templates"`
	Boards                  int `bun:"boards"`
	ForeignVotesOnNotes     int `bun:"foreign_votes_on_notes"`
	ForeignReactionsOnNotes int `bun:"foreign_reactions_on_notes"`
}

func (t *txDatabase) CountUserData(ctx context.Context, userID uuid.UUID) (PlanCounts, error) {
	var counts databasePlanCounts
	err := t.tx.NewRaw(`
select (select count(*) from notes where author = ?0) as notes,
       (select count(*) from votes where "user" = ?0) as votes,
       (select count(*) from reactions where "user" = ?0) as reactions,
       (select count(*) from board_templates where creator = ?0) as templates,
       (select count(*) from board_sessions where "user" = ?0) as boards,
       (select count(*) from votes v join notes n on n.id = v.note where n.author = ?0 and v."user" <> ?0) as foreign_votes_on_notes,
       (select count(*) from reactions r join notes n on n.id = r.note where n.author = ?0 and r."user" <> ?0) as foreign_reactions_on_notes`,
		userID).Scan(ctx, &counts)
	return PlanCounts(counts), err
}

type databaseID struct {
	ID uuid.UUID `bun:"id,type:uuid"`
}

func ids(rows []databaseID) []uuid.UUID {
	found := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		found = append(found, row.ID)
	}
	return found
}

func (t *txDatabase) MemberBoards(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	rows := []databaseID{}
	err := t.tx.NewRaw(`select board as id from board_sessions where "user" = ? order by board`, userID).Scan(ctx, &rows)
	return ids(rows), err
}

func (t *txDatabase) ReleaseSharedNotes(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	rows := []databaseID{}
	err := t.tx.NewRaw(`update boards set shared_note = null where shared_note in (select id from notes where author = ?) returning id`, userID).Scan(ctx, &rows)
	return ids(rows), err
}

// ReparentForeignStackChildren works like the deletion of a single note: the child of another user with the
// highest rank becomes the parent and takes over the rank of the old parent; the other children of other users
// move to it. Children of the user stay and are deleted with the notes of the user; ranks may have gaps.
func (t *txDatabase) ReparentForeignStackChildren(ctx context.Context, userID uuid.UUID) error {
	// first move all other children of other users to the new parent, which still points to the old parent
	_, err := t.tx.ExecContext(ctx, `
with next_parent as (
    select distinct on (c.stack) c.stack as old_parent, c.id as new_parent
    from notes c
    join notes p on p.id = c.stack
    where p.author = ?0 and c.author <> ?0
    order by c.stack, c.rank desc, c.id
)
update notes n
set stack = np.new_parent
from next_parent np
where n.stack = np.old_parent and n.author <> ?0 and n.id <> np.new_parent`, userID)
	if err != nil {
		return err
	}
	// then the only children of other users left in stacks of the user are the new parents
	_, err = t.tx.ExecContext(ctx, `
update notes n
set stack = null, rank = p.rank
from notes p
where n.stack = p.id and p.author = ?0 and n.author <> ?0`, userID)
	return err
}

func (t *txDatabase) DeleteNotes(ctx context.Context, userID uuid.UUID) error {
	_, err := t.tx.ExecContext(ctx, `delete from notes where author = ?`, userID)
	return err
}

func (t *txDatabase) DeleteUser(ctx context.Context, userID uuid.UUID) error {
	return expectRow(t.tx.ExecContext(ctx, `delete from users where id = ?`, userID))
}

func (t *txDatabase) LockBoard(ctx context.Context, id uuid.UUID) (Board, error) {
	var board struct {
		ID   uuid.UUID `bun:"id,type:uuid"`
		Name *string   `bun:"name"`
	}
	if err := t.tx.NewRaw(`select id, name from boards where id = ? for update`, id).Scan(ctx, &board); err != nil {
		return Board{}, err
	}
	return Board{ID: board.ID, Name: board.Name}, nil
}

func (t *txDatabase) CountBoardData(ctx context.Context, boardID uuid.UUID) (auditlog.BoardDeletionCounts, error) {
	var counts struct {
		Notes        int `bun:"notes"`
		Participants int `bun:"participants"`
	}
	err := t.tx.NewRaw(`
select (select count(*) from notes where board = ?0) as notes,
       (select count(*) from board_sessions where board = ?0) as participants`, boardID).Scan(ctx, &counts)
	return auditlog.BoardDeletionCounts{Notes: counts.Notes, Participants: counts.Participants}, err
}

func (t *txDatabase) DeleteBoard(ctx context.Context, boardID uuid.UUID) error {
	return expectRow(t.tx.ExecContext(ctx, `delete from boards where id = ?`, boardID))
}

func (t *txDatabase) GetParticipant(ctx context.Context, boardID, userID uuid.UUID) (Participant, error) {
	var participant databaseParticipant
	err := t.tx.NewRaw(selectParticipants+` where s.board = ? and s."user" = ?`, boardID, userID).Scan(ctx, &participant)
	if err != nil {
		return Participant{}, err
	}
	return participant.participant(), nil
}

func (t *txDatabase) BoardOwners(ctx context.Context, boardID uuid.UUID) ([]uuid.UUID, error) {
	rows := []databaseID{}
	err := t.tx.NewRaw(`select "user" as id from board_sessions where board = ? and role = 'OWNER' order by created_at, "user"`, boardID).Scan(ctx, &rows)
	return ids(rows), err
}

func (t *txDatabase) SetRole(ctx context.Context, boardID, userID uuid.UUID, r role.Role) error {
	return expectRow(t.tx.ExecContext(ctx, `update board_sessions set role = ? where board = ? and "user" = ?`, string(r), boardID, userID))
}

func (t *txDatabase) RemoveParticipant(ctx context.Context, boardID, userID uuid.UUID) error {
	return expectRow(t.tx.ExecContext(ctx, `delete from board_sessions where board = ? and "user" = ?`, boardID, userID))
}

func (t *txDatabase) GetBoardSummary(ctx context.Context, boardID uuid.UUID) (adminlookup.BoardSummary, error) {
	var board adminlookup.DatabaseBoard
	err := t.tx.NewRaw(`
select b.id, b.name, b.created_at, b.last_modified_at, b.access_policy,
       (select count(*) from board_sessions ps where ps.board = b.id) as participant_count,
       o."user" as owner_id, o.name as owner_name, o.account_type as owner_account_type
from boards b
left join lateral (
    select s."user", u.name, u.account_type
    from board_sessions s
    join users u on u.id = s."user"
    where s.board = b.id and s.role = 'OWNER'
    order by s.created_at, s."user"
    limit 1
) o on true
where b.id = ?`, boardID).Scan(ctx, &board)
	if err != nil {
		return adminlookup.BoardSummary{}, err
	}
	summary := adminlookup.BoardSummary{
		ID:               board.ID,
		Name:             board.Name,
		CreatedAt:        board.CreatedAt,
		LastModifiedAt:   board.LastModifiedAt,
		AccessPolicy:     board.AccessPolicy,
		ParticipantCount: board.ParticipantCount,
	}
	if board.OwnerID != nil {
		owner := adminlookup.UserRef{ID: *board.OwnerID}
		if board.OwnerName != nil {
			owner.Name = *board.OwnerName
		}
		if board.OwnerAccountType != nil {
			owner.AccountType = *board.OwnerAccountType
		}
		summary.Owner = &owner
	}
	return summary, nil
}

// expectRow turns a statement that changed no row into sql.ErrNoRows.
func expectRow(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}
