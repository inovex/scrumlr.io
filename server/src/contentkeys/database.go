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
	// InsertKeyCheckTx inserts the check value within tx unless one exists for the version (ON CONFLICT DO NOTHING)
	// and returns the check value stored afterwards.
	InsertKeyCheckTx(ctx context.Context, tx bun.IDB, check DatabaseKeyCheck) (DatabaseKeyCheck, error)
	// WithModeLock runs fn in a transaction that holds the row lock on the encryption_settings singleton and
	// passes the stored mode. The transaction commits when fn returns nil and rolls back otherwise.
	WithModeLock(ctx context.Context, fn func(ctx context.Context, tx bun.IDB, stored Mode) error) error
	// SetModeTx stores the mode within the transaction passed to the function of WithModeLock.
	SetModeTx(ctx context.Context, tx bun.IDB, mode Mode) error
	// UpsertReplica inserts or updates the heartbeat of the instance, sets last_seen to now and deletes the
	// heartbeats of instances not seen for a day.
	UpsertReplica(ctx context.Context, replica DatabaseReplica) error
}

type database struct {
	db *bun.DB
}

// NewDatabase returns the Database stored in Postgres.
func NewDatabase(db *bun.DB) Database {
	return &database{db: db}
}

func (d *database) GetBoardKey(ctx context.Context, board uuid.UUID) (DatabaseBoardKey, error) {
	var key DatabaseBoardKey
	err := d.db.NewSelect().Model(&key).Where("board = ?", board).Scan(ctx)
	return key, err
}

func (d *database) InsertBoardKey(ctx context.Context, key DatabaseBoardKey) (DatabaseBoardKey, error) {
	if _, err := d.db.NewInsert().Model(&key).On("CONFLICT (board) DO NOTHING").Exec(ctx); err != nil {
		return DatabaseBoardKey{}, err
	}
	return d.GetBoardKey(ctx, key.Board)
}

func (d *database) KEKVersionsInUse(ctx context.Context) ([]uint32, error) {
	versions := []uint32{}
	err := d.db.NewSelect().
		Model((*DatabaseBoardKey)(nil)).
		ColumnExpr("DISTINCT kek_version").
		Order("kek_version").
		Scan(ctx, &versions)
	return versions, err
}

func (d *database) HasEncryptedNotes(ctx context.Context) (bool, error) {
	return d.db.NewSelect().Table("notes").Where("text_enc IS NOT NULL").Exists(ctx)
}

func (d *database) GetKeyChecks(ctx context.Context) ([]DatabaseKeyCheck, error) {
	checks := []DatabaseKeyCheck{}
	err := d.db.NewSelect().Model(&checks).Order("kek_version").Scan(ctx)
	return checks, err
}

func (d *database) InsertKeyCheckTx(ctx context.Context, tx bun.IDB, check DatabaseKeyCheck) (DatabaseKeyCheck, error) {
	if _, err := tx.NewInsert().Model(&check).On("CONFLICT (kek_version) DO NOTHING").Exec(ctx); err != nil {
		return DatabaseKeyCheck{}, err
	}
	var stored DatabaseKeyCheck
	err := tx.NewSelect().Model(&stored).Where("kek_version = ?", check.KEKVersion).Scan(ctx)
	return stored, err
}

func (d *database) WithModeLock(ctx context.Context, fn func(ctx context.Context, tx bun.IDB, stored Mode) error) error {
	return d.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var stored Mode
		err := tx.NewSelect().
			Table("encryption_settings").
			Column("mode").
			Where("id").
			For("UPDATE").
			Scan(ctx, &stored)
		if err != nil {
			return err
		}
		return fn(ctx, tx, stored)
	})
}

func (d *database) SetModeTx(ctx context.Context, tx bun.IDB, mode Mode) error {
	_, err := tx.NewUpdate().
		Table("encryption_settings").
		Set("mode = ?", mode).
		Set("changed_at = now()").
		Where("id").
		Exec(ctx)
	return err
}

func (d *database) UpsertReplica(ctx context.Context, replica DatabaseReplica) error {
	_, err := d.db.NewInsert().
		Model(&replica).
		On("CONFLICT (instance_id) DO UPDATE").
		Set("release = EXCLUDED.release").
		Set("mode = EXCLUDED.mode").
		Set("keyring_fingerprint = EXCLUDED.keyring_fingerprint").
		Set("active_kek_version = EXCLUDED.active_kek_version").
		Set("last_seen = now()").
		Exec(ctx)
	if err != nil {
		return err
	}
	// instances that stopped long ago (e.g. replaced pods) are no longer reported
	_, err = d.db.NewDelete().
		Model((*DatabaseReplica)(nil)).
		Where("last_seen < now() - interval '1 day'").
		Exec(ctx)
	return err
}
