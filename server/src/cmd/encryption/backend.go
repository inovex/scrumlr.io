package encryption

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/urfave/cli/v3"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/notes"
)

// databaseBackend runs the encryption commands against the database of the instance.
type databaseBackend struct {
	db   *bun.DB
	keys contentkeys.Database
}

// openBackend opens a connection pool from the global database flags of cmd. It never migrates the database.
func openBackend(ctx context.Context, cmd *cli.Command) (Backend, error) {
	log := logger.FromContext(ctx)

	var databaseURL string
	switch {
	case cmd.String("database") != "":
		databaseURL = cmd.String("database")
		log.Debug("using database url")
	case cmd.String("database-host") != "" && cmd.String("database-username") != "" && cmd.String("database-password") != "":
		databaseURL = fmt.Sprintf("postgresql://%s:%s@%s", cmd.String("database-username"), cmd.String("database-password"), cmd.String("database-host"))
		log.Debug("using specified database parameters")
	default:
		return nil, errors.New("no valid database connection found")
	}

	sqlDB, err := sql.Open("postgres", databaseURL)
	if err != nil {
		return nil, err
	}
	db := bun.NewDB(sqlDB, pgdialect.New())
	return &databaseBackend{db: db, keys: contentkeys.NewDatabase(db)}, nil
}

func (b *databaseBackend) StoredMode(ctx context.Context) (contentkeys.Mode, error) {
	return contentkeys.StoredMode(ctx, b.keys)
}

func (b *databaseBackend) Status(ctx context.Context, keyring *contentcrypto.Keyring) (contentkeys.StatusReport, error) {
	return contentkeys.Status(ctx, b.keys, keyring, 0)
}

func (b *databaseBackend) PlaintextLock(ctx context.Context) (notes.PlaintextLockState, error) {
	return notes.GetPlaintextLock(ctx, b.db)
}

func (b *databaseBackend) Rewrap(ctx context.Context, keyring *contentcrypto.Keyring, opts contentkeys.RewrapOptions) (contentkeys.RewrapResult, error) {
	return contentkeys.Rewrap(ctx, b.keys, keyring, opts)
}

func (b *databaseBackend) EncryptNotes(ctx context.Context, keys contentkeys.Config, opts notes.ConversionOptions) (notes.ConversionResult, error) {
	b.limitConnections(opts.Workers)
	cipher, err := contentkeys.OpenForMaintenance(ctx, keys, b.keys, contentkeys.ModeOn)
	if err != nil {
		return notes.ConversionResult{}, err
	}
	defer cipher.Close()
	return notes.EncryptStoredNotes(ctx, b.db, cipher, opts)
}

func (b *databaseBackend) DecryptNotes(ctx context.Context, keys contentkeys.Config, opts notes.ConversionOptions) (notes.ConversionResult, error) {
	b.limitConnections(opts.Workers)
	cipher, err := contentkeys.OpenForMaintenance(ctx, keys, b.keys, contentkeys.ModeDecrypt)
	if err != nil {
		return notes.ConversionResult{}, err
	}
	defer cipher.Close()
	return notes.DecryptStoredNotes(ctx, b.db, cipher, opts)
}

func (b *databaseBackend) DeleteBoardKeys(ctx context.Context, lockTimeout time.Duration) (int, error) {
	return notes.DeleteBoardKeys(ctx, b.db, notes.DeleteBoardKeysOptions{LockTimeout: lockTimeout})
}

func (b *databaseBackend) Replicas(ctx context.Context) ([]contentkeys.ReplicaStatus, error) {
	return contentkeys.Replicas(ctx, b.keys, 0)
}

// limitConnections caps the open connections of a conversion: per worker one for its transaction and one for the
// board keys of the cipher, and two for reading the boards and the counts.
func (b *databaseBackend) limitConnections(workers int) {
	b.db.SetMaxOpenConns(max(workers, 1)*2 + 2)
}

func (b *databaseBackend) LockPlaintext(ctx context.Context, lockTimeout time.Duration) (bool, error) {
	return notes.LockPlaintext(ctx, b.db, lockTimeout)
}

func (b *databaseBackend) UnlockPlaintext(ctx context.Context, lockTimeout time.Duration) (bool, error) {
	return notes.UnlockPlaintext(ctx, b.db, lockTimeout)
}

func (b *databaseBackend) WriteAudit(ctx context.Context, entry auditlog.Entry) error {
	_, err := auditlog.NewWriter(auditlog.NewDatabase(b.db)).Write(ctx, entry)
	return err
}

func (b *databaseBackend) Close() error {
	return b.db.Close()
}
