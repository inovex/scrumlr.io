package contentkeys

import (
	"context"
	"database/sql"
	"time"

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

// DatabaseKEKVersionStats summarizes the board keys wrapped with one key encryption key version.
// OldestRewrappedAt is nil when none of them was rewrapped.
type DatabaseKEKVersionStats struct {
	KEKVersion        uint32     `bun:"kek_version"`
	BoardKeys         int        `bun:"board_keys"`
	OldestCreatedAt   time.Time  `bun:"oldest_created_at"`
	OldestRewrappedAt *time.Time `bun:"oldest_rewrapped_at"`
}

// DatabaseNoteCounts is the number of notes stored as plaintext (text) and as ciphertext (text_enc).
type DatabaseNoteCounts struct {
	Plaintext int `bun:"plaintext"`
	Encrypted int `bun:"encrypted"`
}

// DatabaseReplicaHeartbeat is a row of encryption_replicas with the time since its last heartbeat, measured by the
// clock of the database.
type DatabaseReplicaHeartbeat struct {
	InstanceID         string
	Release            string
	Mode               Mode
	KeyringFingerprint *string
	ActiveKEKVersion   *uint32
	LastSeen           time.Time
	Age                time.Duration
}

// DatabaseStatusSnapshot is everything Status reads from the database, taken at one moment.
type DatabaseStatusSnapshot struct {
	Mode       Mode
	BoardKeys  []DatabaseKEKVersionStats
	KeyChecks  []DatabaseKeyCheck
	Notes      DatabaseNoteCounts
	Heartbeats []DatabaseReplicaHeartbeat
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
	// PlaintextLocked reports whether the constraint PlaintextLockConstraint exists on notes, validated or not.
	PlaintextLocked(ctx context.Context) (bool, error)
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

	// BoardKeyStats returns the number of board keys, the oldest created_at and the oldest rewrapped_at per key
	// encryption key version, in ascending order of the version.
	BoardKeyStats(ctx context.Context) ([]DatabaseKEKVersionStats, error)
	// ListBoardKeysToRewrap returns up to limit board keys with kek_version <> activeVersion whose board sorts after
	// after (uuid.Nil() for the first page), ordered by board.
	ListBoardKeysToRewrap(ctx context.Context, activeVersion uint32, after uuid.UUID, limit int) ([]DatabaseBoardKey, error)
	// UpdateBoardKeyWrap replaces the wrapped key and its key encryption key version of the board key and sets
	// rewrapped_at to now, but only while the stored row still has the kek_version, dek_version and wrapped_key of
	// old. It reports whether the row was updated; false means it was changed or deleted in the meantime.
	UpdateBoardKeyWrap(ctx context.Context, old DatabaseBoardKey, kekVersion uint32, wrappedKey []byte) (bool, error)
	// GetReplicaHeartbeats returns all heartbeats ordered by instance id.
	GetReplicaHeartbeats(ctx context.Context) ([]DatabaseReplicaHeartbeat, error)
	// StatusSnapshot reads the stored mode, the board key stats, the check values, the note counts (a count over
	// the whole notes table) and the heartbeats in one read-only REPEATABLE READ transaction, so all parts describe
	// the same moment.
	StatusSnapshot(ctx context.Context) (DatabaseStatusSnapshot, error)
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

func (d *database) PlaintextLocked(ctx context.Context) (bool, error) {
	return d.db.NewSelect().
		Table("pg_constraint").
		Where("conrelid = 'notes'::regclass").
		Where("conname = ?", PlaintextLockConstraint).
		Exists(ctx)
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

func (d *database) BoardKeyStats(ctx context.Context) ([]DatabaseKEKVersionStats, error) {
	return boardKeyStats(ctx, d.db)
}

func boardKeyStats(ctx context.Context, db bun.IDB) ([]DatabaseKEKVersionStats, error) {
	stats := []DatabaseKEKVersionStats{}
	err := db.NewSelect().
		Model((*DatabaseBoardKey)(nil)).
		Column("kek_version").
		ColumnExpr("count(*) AS board_keys").
		ColumnExpr("min(created_at) AS oldest_created_at").
		ColumnExpr("min(rewrapped_at) AS oldest_rewrapped_at").
		Group("kek_version").
		Order("kek_version").
		Scan(ctx, &stats)
	return stats, err
}

func (d *database) ListBoardKeysToRewrap(ctx context.Context, activeVersion uint32, after uuid.UUID, limit int) ([]DatabaseBoardKey, error) {
	keys := []DatabaseBoardKey{}
	err := d.db.NewSelect().
		Model(&keys).
		Where("kek_version <> ?", activeVersion).
		Where("board > ?", after).
		Order("board").
		Limit(int64(limit)).
		Scan(ctx)
	return keys, err
}

func (d *database) UpdateBoardKeyWrap(ctx context.Context, old DatabaseBoardKey, kekVersion uint32, wrappedKey []byte) (bool, error) {
	res, err := d.db.NewUpdate().
		Model((*DatabaseBoardKey)(nil)).
		Set("kek_version = ?", kekVersion).
		Set("wrapped_key = ?", wrappedKey).
		Set("rewrapped_at = now()").
		Where("board = ?", old.Board).
		Where("kek_version = ?", old.KEKVersion).
		Where("dek_version = ?", old.DEKVersion).
		Where("wrapped_key = ?", old.WrappedKey).
		Exec(ctx)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// replicaHeartbeatRow is a row of encryption_replicas with its age in seconds by the clock of the database.
type replicaHeartbeatRow struct {
	bun.BaseModel      `bun:"table:encryption_replicas"`
	InstanceID         string    `bun:"instance_id"`
	Release            string    `bun:"release"`
	Mode               Mode      `bun:"mode"`
	KeyringFingerprint *string   `bun:"keyring_fingerprint"`
	ActiveKEKVersion   *uint32   `bun:"active_kek_version"`
	LastSeen           time.Time `bun:"last_seen"`
	AgeSeconds         float64   `bun:"age_seconds"`
}

func (d *database) GetReplicaHeartbeats(ctx context.Context) ([]DatabaseReplicaHeartbeat, error) {
	return replicaHeartbeats(ctx, d.db)
}

func replicaHeartbeats(ctx context.Context, db bun.IDB) ([]DatabaseReplicaHeartbeat, error) {
	var rows []replicaHeartbeatRow
	err := db.NewSelect().
		Model(&rows).
		Column("instance_id", "release", "mode", "keyring_fingerprint", "active_kek_version", "last_seen").
		ColumnExpr("extract(epoch FROM now() - last_seen)::float8 AS age_seconds").
		Order("instance_id").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	heartbeats := make([]DatabaseReplicaHeartbeat, 0, len(rows))
	for _, r := range rows {
		heartbeats = append(heartbeats, DatabaseReplicaHeartbeat{
			InstanceID:         r.InstanceID,
			Release:            r.Release,
			Mode:               r.Mode,
			KeyringFingerprint: r.KeyringFingerprint,
			ActiveKEKVersion:   r.ActiveKEKVersion,
			LastSeen:           r.LastSeen,
			Age:                time.Duration(r.AgeSeconds * float64(time.Second)),
		})
	}
	return heartbeats, nil
}

func (d *database) StatusSnapshot(ctx context.Context) (DatabaseStatusSnapshot, error) {
	var snapshot DatabaseStatusSnapshot
	opts := &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	err := d.db.RunInTx(ctx, opts, func(ctx context.Context, tx bun.Tx) error {
		if err := tx.NewSelect().Table("encryption_settings").Column("mode").Where("id").Scan(ctx, &snapshot.Mode); err != nil {
			return err
		}
		var err error
		if snapshot.BoardKeys, err = boardKeyStats(ctx, tx); err != nil {
			return err
		}
		snapshot.KeyChecks = []DatabaseKeyCheck{}
		if err := tx.NewSelect().Model(&snapshot.KeyChecks).Order("kek_version").Scan(ctx); err != nil {
			return err
		}
		// counts the whole notes table
		err = tx.NewSelect().
			Table("notes").
			ColumnExpr("count(*) FILTER (WHERE text_enc IS NULL) AS plaintext").
			ColumnExpr("count(*) FILTER (WHERE text_enc IS NOT NULL) AS encrypted").
			Scan(ctx, &snapshot.Notes)
		if err != nil {
			return err
		}
		snapshot.Heartbeats, err = replicaHeartbeats(ctx, tx)
		return err
	})
	if err != nil {
		return DatabaseStatusSnapshot{}, err
	}
	return snapshot, nil
}
