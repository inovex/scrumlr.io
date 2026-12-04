package auditlog

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"uuid"

	"github.com/uptrace/bun"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"scrumlr.io/server/logger"
)

var meter metric.Meter = otel.Meter("scrumlr.io/server/auditlog")

var auditWriteFailuresCounter, _ = meter.Int64Counter(
	"scrumlr.audit_write_failures",
	metric.WithDescription("Number of audit log entries that could not be written after a change was made"),
	metric.WithUnit("entries"),
)

// writeTimeout bounds Write, which runs detached from the cancellation of the request.
const writeTimeout = 5 * time.Second

// Writer appends entries to the audit log. Entries are validated before they are stored.
type Writer interface {
	// Write stores the entry with its own connection and returns the id of the stored entry.
	Write(ctx context.Context, entry Entry) (uuid.UUID, error)
	// WriteTx stores the entry within the transaction of the caller, so the entry and the change commit together.
	// It uses the context of the caller unchanged: if that is cancelled, the transaction fails as a whole.
	// It returns the id of the stored entry, e.g. for the receipt of a deletion.
	WriteTx(ctx context.Context, tx bun.IDB, entry Entry) (uuid.UUID, error)
}

type writer struct {
	db Database
}

// NewWriter returns a Writer storing entries in the given database.
func NewWriter(db Database) Writer {
	return &writer{db: db}
}

func (w *writer) Write(ctx context.Context, entry Entry) (uuid.UUID, error) {
	row, err := toRow(entry)
	if err != nil {
		return uuid.UUID{}, err
	}
	// the change was already made: record it even if the request was cancelled meanwhile, but not forever
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	stored, err := w.db.Insert(ctx, row)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("unable to write audit log entry %s: %w", entry.Action, err)
	}
	return stored.ID, nil
}

func (w *writer) WriteTx(ctx context.Context, tx bun.IDB, entry Entry) (uuid.UUID, error) {
	row, err := toRow(entry)
	if err != nil {
		return uuid.UUID{}, err
	}
	stored, err := w.db.InsertTx(ctx, tx, row)
	if err != nil {
		return uuid.UUID{}, fmt.Errorf("unable to write audit log entry %s: %w", entry.Action, err)
	}
	return stored.ID, nil
}

// toRow validates the entry and converts it into a row; id and occurred_at are set by the database.
func toRow(entry Entry) (DatabaseEntry, error) {
	if entry.TicketRef != nil {
		trimmed := strings.TrimSpace(*entry.TicketRef)
		entry.TicketRef = &trimmed
	}
	if err := entry.Validate(); err != nil {
		return DatabaseEntry{}, err
	}
	details, err := json.Marshal(entry.Details)
	if err != nil {
		return DatabaseEntry{}, fmt.Errorf("%w: unable to serialize details: %w", ErrInvalidEntry, err)
	}

	outcome := entry.Outcome
	if outcome == "" {
		outcome = OutcomeSuccess
	}
	row := DatabaseEntry{
		ActorType:  entry.Actor.Type,
		ActorID:    entry.Actor.ID,
		ActorLabel: entry.Actor.Label,
		Action:     entry.Action,
		Outcome:    outcome,
		ReasonCode: entry.ReasonCode,
		TicketRef:  entry.TicketRef,
		Details:    details,
	}
	if entry.Target != nil {
		targetType := entry.Target.Type
		targetID := entry.Target.ID
		row.TargetType = &targetType
		row.TargetID = &targetID
	}
	return row, nil
}

// WriteBestEffort writes an entry after a change has already been committed. A failure is logged and counted
// (audit_write_failures) but never returned, so the change still succeeds. A nil writer writes nothing.
func WriteBestEffort(ctx context.Context, writer Writer, entry Entry) {
	if writer == nil {
		return
	}
	if _, err := writer.Write(ctx, entry); err != nil {
		logger.FromContext(ctx).Errorw("unable to write audit log entry", "action", entry.Action, "err", err)
		auditWriteFailuresCounter.Add(ctx, 1)
	}
}
