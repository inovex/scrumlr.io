package auditlog

import (
	"context"
	"encoding/json"
	"time"

	"uuid"

	"github.com/uptrace/bun"
)

// DatabaseEntry is a row of admin_audit_log.
type DatabaseEntry struct {
	bun.BaseModel `bun:"table:admin_audit_log"`
	ID            uuid.UUID
	OccurredAt    time.Time
	ActorType     ActorType
	ActorID       *uuid.UUID
	ActorLabel    *string
	Action        Action
	TargetType    *TargetType
	TargetID      *string
	Outcome       Outcome
	ReasonCode    *string
	TicketRef     *string
	Details       json.RawMessage
}

// Keyset is the position of an entry in the order occurred_at DESC, id DESC.
type Keyset struct {
	OccurredAt time.Time
	ID         uuid.UUID
}

// Filter restricts the listed entries. Empty fields do not restrict.
type Filter struct {
	Actions  []Action
	ActorID  *uuid.UUID
	TargetID *string
	Outcome  *Outcome
	// From is inclusive, To is exclusive.
	From *time.Time
	To   *time.Time
}

// ListQuery selects a page of entries ordered by occurred_at DESC, id DESC.
type ListQuery struct {
	Filter Filter
	// After is the position of the last entry of the previous page; nil for the first page.
	After *Keyset
	Limit int
}

// Database stores and reads audit log entries and the current names of their actors and targets.
type Database interface {
	// Insert stores a row with its own connection and returns the stored row (with id and occurred_at).
	Insert(ctx context.Context, row DatabaseEntry) (DatabaseEntry, error)
	// InsertTx stores a row within the given transaction of another package.
	InsertTx(ctx context.Context, tx bun.IDB, row DatabaseEntry) (DatabaseEntry, error)
	// List returns at most query.Limit rows matching the filter after query.After.
	List(ctx context.Context, query ListQuery) ([]DatabaseEntry, error)
	// Get returns a single row; sql.ErrNoRows if there is none.
	Get(ctx context.Context, id uuid.UUID) (DatabaseEntry, error)
	// UserNames returns the names of the users that still exist.
	UserNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	// BoardNames returns the names of the boards that still exist and have a name.
	BoardNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	// ProviderNames returns the display names of the custom login providers that still exist.
	ProviderNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	// TemplateNames returns the names of the board templates that still exist.
	TemplateNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

type database struct {
	db *bun.DB
}

// NewDatabase returns the Database on the given connection.
func NewDatabase(db *bun.DB) Database {
	return &database{db: db}
}

func (d *database) Insert(ctx context.Context, row DatabaseEntry) (DatabaseEntry, error) {
	return DatabaseEntry{}, errNotImplemented
}

func (d *database) InsertTx(ctx context.Context, tx bun.IDB, row DatabaseEntry) (DatabaseEntry, error) {
	return DatabaseEntry{}, errNotImplemented
}

func (d *database) List(ctx context.Context, query ListQuery) ([]DatabaseEntry, error) {
	return nil, errNotImplemented
}

func (d *database) Get(ctx context.Context, id uuid.UUID) (DatabaseEntry, error) {
	return DatabaseEntry{}, errNotImplemented
}

func (d *database) UserNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, errNotImplemented
}

func (d *database) BoardNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, errNotImplemented
}

func (d *database) ProviderNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, errNotImplemented
}

func (d *database) TemplateNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return nil, errNotImplemented
}
