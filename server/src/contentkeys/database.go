package contentkeys

import (
	"context"

	"uuid"

	"github.com/uptrace/bun"
)

// DatabaseBoardKey is a row of board_keys: the data key of a board, wrapped with the key encryption key of
// KEKVersion.
type DatabaseBoardKey struct {
	bun.BaseModel `bun:"table:board_keys"`
	Board         uuid.UUID `bun:"board,pk"`
	KEKVersion    uint32    `bun:"kek_version"`
	DEKVersion    uint32    `bun:"dek_version"`
	WrappedKey    []byte    `bun:"wrapped_key"`
}

// DatabaseKeyCheck is a row of encryption_key_checks: the fingerprint of the key encryption key of KEKVersion.
type DatabaseKeyCheck struct {
	bun.BaseModel `bun:"table:encryption_key_checks"`
	KEKVersion    uint32 `bun:"kek_version,pk"`
	CheckValue    string `bun:"check_value"`
}

// DatabaseReplica is the heartbeat of a running server instance (encryption_replicas); last_seen is set by the
// database.
type DatabaseReplica struct {
	bun.BaseModel      `bun:"table:encryption_replicas"`
	InstanceID         string  `bun:"instance_id,pk"`
	Release            string  `bun:"release"`
	Mode               Mode    `bun:"mode"`
	KeyringFingerprint *string `bun:"keyring_fingerprint"`
	ActiveKEKVersion   *uint32 `bun:"active_kek_version"`
}

// Database stores board keys, key check values, the encryption mode and replica heartbeats.
type Database interface {
	// GetBoardKey returns the key of the board or sql.ErrNoRows when the board has none.
	GetBoardKey(ctx context.Context, board uuid.UUID) (DatabaseBoardKey, error)
	// InsertBoardKey inserts the key unless the board already has one (ON CONFLICT (board) DO NOTHING) and returns
	// the key stored afterwards, which is the key of another writer when that one was first.
	InsertBoardKey(ctx context.Context, key DatabaseBoardKey) (DatabaseBoardKey, error)
	// KEKVersionsInUse returns the distinct key encryption key versions of all board keys in ascending order.
	KEKVersionsInUse(ctx context.Context) ([]uint32, error)
	// HasEncryptedNotes reports whether a note with text_enc IS NOT NULL exists.
	HasEncryptedNotes(ctx context.Context) (bool, error)
	// GetKeyChecks returns all stored check values.
	GetKeyChecks(ctx context.Context) ([]DatabaseKeyCheck, error)
	// InsertKeyCheck inserts the check value unless one exists for the version (ON CONFLICT DO NOTHING) and
	// returns the check value stored afterwards.
	InsertKeyCheck(ctx context.Context, check DatabaseKeyCheck) (DatabaseKeyCheck, error)
	// WithModeLock runs fn in a transaction that holds the row lock on the encryption_settings singleton and
	// passes the stored mode. The transaction commits when fn returns nil and rolls back otherwise.
	WithModeLock(ctx context.Context, fn func(ctx context.Context, tx bun.IDB, stored Mode) error) error
	// SetModeTx stores the mode within the transaction passed to the function of WithModeLock.
	SetModeTx(ctx context.Context, tx bun.IDB, mode Mode) error
	// UpsertReplica inserts or updates the heartbeat of the instance and sets last_seen to now.
	UpsertReplica(ctx context.Context, replica DatabaseReplica) error
}

// NewDatabase returns the Database stored in Postgres.
func NewDatabase(db *bun.DB) Database {
	panic("not implemented")
}
