package auditlog

import (
	"context"

	"uuid"

	"github.com/uptrace/bun"
)

// Writer appends entries to the audit log. Entries are validated before they are stored.
type Writer interface {
	// Write stores the entry with its own connection and returns the id of the stored entry.
	Write(ctx context.Context, entry Entry) (uuid.UUID, error)
	// WriteTx stores the entry within the transaction of the caller, so the entry and the change commit together.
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
	return uuid.UUID{}, errNotImplemented
}

func (w *writer) WriteTx(ctx context.Context, tx bun.IDB, entry Entry) (uuid.UUID, error) {
	return uuid.UUID{}, errNotImplemented
}

// WriteBestEffort writes an entry after a change has already been committed. A failure is logged and counted
// (audit_write_failures) but never returned, so the change still succeeds. A nil writer writes nothing.
func WriteBestEffort(ctx context.Context, writer Writer, entry Entry) {
}
