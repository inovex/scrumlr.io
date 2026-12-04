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
	// ID and OccurredAt are set by the database when they are zero.
	ID         uuid.UUID       `bun:"id,pk,type:uuid,nullzero,default:gen_random_uuid()"`
	OccurredAt time.Time       `bun:"occurred_at,nullzero,notnull,default:now()"`
	ActorType  ActorType       `bun:"actor_type,notnull"`
	ActorID    *uuid.UUID      `bun:"actor_id,type:uuid"`
	ActorLabel *string         `bun:"actor_label"`
	Action     Action          `bun:"action,notnull"`
	TargetType *TargetType     `bun:"target_type"`
	TargetID   *string         `bun:"target_id"`
	Outcome    Outcome         `bun:"outcome,nullzero,notnull,default:'SUCCESS'"`
	ReasonCode *string         `bun:"reason_code"`
	TicketRef  *string         `bun:"ticket_ref"`
	Details    json.RawMessage `bun:"details,type:jsonb,nullzero,notnull,default:'{}'"`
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
	return d.InsertTx(ctx, d.db, row)
}

func (d *database) InsertTx(ctx context.Context, tx bun.IDB, row DatabaseEntry) (DatabaseEntry, error) {
	var stored DatabaseEntry
	err := tx.NewInsert().
		Model(&row).
		Returning("*").
		Scan(ctx, &stored)
	return stored, err
}

func (d *database) List(ctx context.Context, query ListQuery) ([]DatabaseEntry, error) {
	rows := []DatabaseEntry{}
	q := d.db.NewSelect().Model(&rows)

	filter := query.Filter
	if len(filter.Actions) > 0 {
		q = q.Where("action IN (?)", bun.List(filter.Actions))
	}
	if filter.ActorID != nil {
		q = q.Where("actor_id = ?", *filter.ActorID)
	}
	if filter.TargetID != nil {
		q = q.Where("target_id = ?", *filter.TargetID)
	}
	if filter.Outcome != nil {
		q = q.Where("outcome = ?", *filter.Outcome)
	}
	if filter.From != nil {
		q = q.Where("occurred_at >= ?", *filter.From)
	}
	if filter.To != nil {
		q = q.Where("occurred_at < ?", *filter.To)
	}
	if query.After != nil {
		// row comparison matches the index (occurred_at DESC, id DESC)
		q = q.Where("(occurred_at, id) < (?, ?)", query.After.OccurredAt, query.After.ID)
	}

	err := q.OrderExpr("occurred_at DESC, id DESC").
		Limit(int64(query.Limit)).
		Scan(ctx)
	return rows, err
}

func (d *database) Get(ctx context.Context, id uuid.UUID) (DatabaseEntry, error) {
	var row DatabaseEntry
	err := d.db.NewSelect().
		Model(&row).
		Where("id = ?", id).
		Scan(ctx)
	return row, err
}

// idName is a row of a name lookup.
type idName struct {
	ID   uuid.UUID `bun:"id"`
	Name string    `bun:"name"`
}

// names runs a single lookup for all ids; rows without a name are left out.
func (d *database) names(ctx context.Context, table, nameColumn string, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	result := make(map[uuid.UUID]string, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	var rows []idName
	err := d.db.NewSelect().
		TableExpr("?", bun.Ident(table)).
		ColumnExpr("id").
		ColumnExpr("? AS name", bun.Ident(nameColumn)).
		Where("id IN (?)", bun.List(ids)).
		Where("? IS NOT NULL", bun.Ident(nameColumn)).
		Scan(ctx, &rows)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = row.Name
	}
	return result, nil
}

func (d *database) UserNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return d.names(ctx, "users", "name", ids)
}

func (d *database) BoardNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return d.names(ctx, "boards", "name", ids)
}

func (d *database) ProviderNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return d.names(ctx, "auth_providers", "display_name", ids)
}

func (d *database) TemplateNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	return d.names(ctx, "board_templates", "name", ids)
}
