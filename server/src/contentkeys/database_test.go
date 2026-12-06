package contentkeys

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/initialize/testDbTemplates"
)

// DatabaseContentKeysTestSuite runs against a migrated Postgres database (testcontainers).
type DatabaseContentKeysTestSuite struct {
	suite.Suite
	db *bun.DB

	user   uuid.UUID
	board  uuid.UUID
	board2 uuid.UUID
	board3 uuid.UUID
	column uuid.UUID
}

func TestDatabaseContentKeysTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseContentKeysTestSuite))
}

func (s *DatabaseContentKeysTestSuite) SetupTest() {
	// fixed ids: the seeded template database is cached by the seed name
	s.user = uuid.MustParse("c0e7c000-0000-4000-8000-000000000001")
	s.board = uuid.MustParse("c0e7c000-0000-4000-8000-000000000002")
	s.board2 = uuid.MustParse("c0e7c000-0000-4000-8000-000000000003")
	s.board3 = uuid.MustParse("c0e7c000-0000-4000-8000-000000000004")
	s.column = uuid.MustParse("c0e7c000-0000-4000-8000-000000000005")
	s.db = testDbTemplates.NewBaseTestDB(s.T(), false, testDbTemplates.AdditionalSeed{
		Name: "content_keys_database_test_data",
		Func: s.seed,
	})
}

func (s *DatabaseContentKeysTestSuite) seed(db *bun.DB) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			panic(err)
		}
	}
	exec(`insert into users (id, name, account_type) values (?, 'Ada', 'ANONYMOUS')`, s.user)
	exec(`insert into boards (id, name) values (?, 'Retro'), (?, 'Planning'), (?, 'Review')`, s.board, s.board2, s.board3)
	exec(`insert into columns (id, board, name, color, visible, "index") values (?, ?, 'Went well', 'backlog-blue', true, 0)`, s.column, s.board)
}

func (s *DatabaseContentKeysTestSuite) key(board uuid.UUID, kek uint32, wrapped string) DatabaseBoardKey {
	return DatabaseBoardKey{Board: board, KEKVersion: kek, DEKVersion: 1, WrappedKey: []byte(wrapped)}
}

func (s *DatabaseContentKeysTestSuite) Test_Database_GetBoardKeyWithoutKeyReturnsNoRows() {
	_, err := NewDatabase(s.db).GetBoardKey(context.Background(), s.board)

	s.ErrorIs(err, sql.ErrNoRows)
}

func (s *DatabaseContentKeysTestSuite) Test_Database_InsertBoardKeyStoresTheKey() {
	database := NewDatabase(s.db)

	stored, err := database.InsertBoardKey(context.Background(), s.key(s.board, 2, "wrapped-a"))
	s.Require().NoError(err)
	read, err := database.GetBoardKey(context.Background(), s.board)
	s.Require().NoError(err)

	s.Equal(s.board, stored.Board)
	s.Equal(uint32(2), stored.KEKVersion)
	s.Equal(uint32(1), stored.DEKVersion)
	s.Equal([]byte("wrapped-a"), stored.WrappedKey)
	s.Equal(stored.WrappedKey, read.WrappedKey)
	s.Equal(stored.KEKVersion, read.KEKVersion)
}

func (s *DatabaseContentKeysTestSuite) Test_Database_InsertBoardKeyKeepsAnExistingKeyAndReturnsIt() {
	database := NewDatabase(s.db)
	_, err := database.InsertBoardKey(context.Background(), s.key(s.board, 1, "first"))
	s.Require().NoError(err)

	stored, err := database.InsertBoardKey(context.Background(), s.key(s.board, 2, "second"))

	s.Require().NoError(err)
	s.Equal([]byte("first"), stored.WrappedKey)
	s.Equal(uint32(1), stored.KEKVersion)
}

func (s *DatabaseContentKeysTestSuite) Test_Database_ConcurrentBoardKeyInsertsAgreeOnOneKey() {
	database := NewDatabase(s.db)
	const writers = 10
	results := make([]DatabaseBoardKey, writers)
	errs := make([]error, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			results[i], errs[i] = database.InsertBoardKey(context.Background(), s.key(s.board, 1, string(rune('a'+i))))
		})
	}
	wg.Wait()

	for i := range writers {
		s.Require().NoError(errs[i])
		s.Equal(results[0].WrappedKey, results[i].WrappedKey)
	}
	var count int
	s.Require().NoError(s.db.NewSelect().Table("board_keys").ColumnExpr("count(*)").Scan(context.Background(), &count))
	s.Equal(1, count)
}

func (s *DatabaseContentKeysTestSuite) Test_Database_KEKVersionsInUseAreDistinctAndAscending() {
	database := NewDatabase(s.db)
	versions, err := database.KEKVersionsInUse(context.Background())
	s.Require().NoError(err)
	s.Empty(versions)

	for _, k := range []DatabaseBoardKey{s.key(s.board, 3, "a"), s.key(s.board2, 1, "b"), s.key(s.board3, 3, "c")} {
		_, err := database.InsertBoardKey(context.Background(), k)
		s.Require().NoError(err)
	}
	versions, err = database.KEKVersionsInUse(context.Background())

	s.Require().NoError(err)
	s.Equal([]uint32{1, 3}, versions)
}

func (s *DatabaseContentKeysTestSuite) Test_Database_HasEncryptedNotesOnlyForNotesWithCiphertext() {
	database := NewDatabase(s.db)
	_, err := s.db.ExecContext(context.Background(),
		`insert into notes (id, author, board, "column", text) values (?, ?, ?, ?, 'plain')`, uuid.New(), s.user, s.board, s.column)
	s.Require().NoError(err)

	has, err := database.HasEncryptedNotes(context.Background())
	s.Require().NoError(err)
	s.False(has)

	_, err = s.db.ExecContext(context.Background(),
		`insert into notes (id, author, board, "column", text, text_enc, text_length) values (?, ?, ?, ?, null, '\x01', 5)`,
		uuid.New(), s.user, s.board, s.column)
	s.Require().NoError(err)
	has, err = database.HasEncryptedNotes(context.Background())

	s.Require().NoError(err)
	s.True(has)
}

func (s *DatabaseContentKeysTestSuite) Test_Database_KeyChecksKeepTheFirstValue() {
	database := NewDatabase(s.db)
	checks, err := database.GetKeyChecks(context.Background())
	s.Require().NoError(err)
	s.Empty(checks)

	first := DatabaseKeyCheck{KEKVersion: 1, CheckValue: "0123456789abcdef0123456789abcdef"}
	stored, err := database.InsertKeyCheckTx(context.Background(), s.db, first)
	s.Require().NoError(err)
	s.Equal(first.CheckValue, stored.CheckValue)

	stored, err = database.InsertKeyCheckTx(context.Background(), s.db, DatabaseKeyCheck{KEKVersion: 1, CheckValue: "ffffffffffffffffffffffffffffffff"})
	s.Require().NoError(err)
	s.Equal(first.CheckValue, stored.CheckValue, "an existing check value is never replaced")

	checks, err = database.GetKeyChecks(context.Background())
	s.Require().NoError(err)
	s.Require().Len(checks, 1)
	s.Equal(uint32(1), checks[0].KEKVersion)
	s.Equal(first.CheckValue, checks[0].CheckValue)
}

func (s *DatabaseContentKeysTestSuite) storedMode() Mode {
	var mode Mode
	s.Require().NoError(s.db.NewSelect().Table("encryption_settings").Column("mode").Scan(context.Background(), &mode))
	return mode
}

func (s *DatabaseContentKeysTestSuite) Test_Database_ModeLockPassesTheStoredModeAndCommitsTheChange() {
	database := NewDatabase(s.db)
	var seen Mode

	err := database.WithModeLock(context.Background(), func(ctx context.Context, tx bun.IDB, stored Mode) error {
		seen = stored
		return database.SetModeTx(ctx, tx, ModeDecrypt)
	})

	s.Require().NoError(err)
	s.Equal(ModeOff, seen, "a migrated database starts in mode off")
	s.Equal(ModeDecrypt, s.storedMode())
}

func (s *DatabaseContentKeysTestSuite) Test_Database_ModeLockRollsBackWhenTheFunctionFails() {
	database := NewDatabase(s.db)
	failure := errors.New("audit failed")

	err := database.WithModeLock(context.Background(), func(ctx context.Context, tx bun.IDB, _ Mode) error {
		if err := database.SetModeTx(ctx, tx, ModeDecrypt); err != nil {
			return err
		}
		return failure
	})

	s.ErrorIs(err, failure)
	s.Equal(ModeOff, s.storedMode())
}

func (s *DatabaseContentKeysTestSuite) Test_Database_ModeLockSerializesConcurrentChanges() {
	database := NewDatabase(s.db)
	locked := make(chan struct{})
	var wg sync.WaitGroup
	var second Mode
	var firstErr, secondErr error

	wg.Go(func() {
		firstErr = database.WithModeLock(context.Background(), func(ctx context.Context, tx bun.IDB, _ Mode) error {
			close(locked)
			time.Sleep(200 * time.Millisecond)
			return database.SetModeTx(ctx, tx, ModeDecrypt)
		})
	})
	<-locked
	wg.Go(func() {
		secondErr = database.WithModeLock(context.Background(), func(_ context.Context, _ bun.IDB, stored Mode) error {
			second = stored
			return nil
		})
	})
	wg.Wait()

	s.Require().NoError(firstErr)
	s.Require().NoError(secondErr)
	s.Equal(ModeDecrypt, second, "the second start waits for the lock and sees the committed change")
}

func (s *DatabaseContentKeysTestSuite) Test_Database_UpsertReplicaInsertsAndUpdatesTheHeartbeat() {
	database := NewDatabase(s.db)
	fp := "0123456789abcdef0123456789abcdef"
	version := uint32(2)

	s.Require().NoError(database.UpsertReplica(context.Background(), DatabaseReplica{InstanceID: "replica-a", Release: "1.0.0", Mode: ModeDecrypt}))
	var firstSeen time.Time
	s.Require().NoError(s.db.NewSelect().Table("encryption_replicas").Column("last_seen").Where("instance_id = ?", "replica-a").Scan(context.Background(), &firstSeen))

	s.Require().NoError(database.UpsertReplica(context.Background(), DatabaseReplica{
		InstanceID: "replica-a", Release: "1.1.0", Mode: ModeOn, KeyringFingerprint: &fp, ActiveKEKVersion: &version,
	}))

	var rows []struct {
		InstanceID         string    `bun:"instance_id"`
		Release            string    `bun:"release"`
		Mode               string    `bun:"mode"`
		KeyringFingerprint *string   `bun:"keyring_fingerprint"`
		ActiveKEKVersion   *uint32   `bun:"active_kek_version"`
		LastSeen           time.Time `bun:"last_seen"`
	}
	s.Require().NoError(s.db.NewSelect().Table("encryption_replicas").Scan(context.Background(), &rows))
	s.Require().Len(rows, 1)
	s.Equal("1.1.0", rows[0].Release)
	s.Equal("on", rows[0].Mode)
	s.Require().NotNil(rows[0].KeyringFingerprint)
	s.Equal(fp, *rows[0].KeyringFingerprint)
	s.Require().NotNil(rows[0].ActiveKEKVersion)
	s.Equal(version, *rows[0].ActiveKEKVersion)
	s.False(rows[0].LastSeen.Before(firstSeen), "last_seen moves forward")
}

func (s *DatabaseContentKeysTestSuite) Test_Database_KeyCheckIsStoredWithTheModeChange() {
	database := NewDatabase(s.db)
	check := DatabaseKeyCheck{KEKVersion: 1, CheckValue: "0123456789abcdef0123456789abcdef"}

	err := database.WithModeLock(context.Background(), func(ctx context.Context, tx bun.IDB, _ Mode) error {
		if _, err := database.InsertKeyCheckTx(ctx, tx, check); err != nil {
			return err
		}
		return errors.New("mode change refused")
	})
	s.Require().Error(err)

	checks, err := database.GetKeyChecks(context.Background())
	s.Require().NoError(err)
	s.Empty(checks, "a check value is rolled back with a refused mode change")
}

func (s *DatabaseContentKeysTestSuite) Test_Database_UpsertReplicaDeletesHeartbeatsOlderThanADay() {
	database := NewDatabase(s.db)
	_, err := s.db.ExecContext(context.Background(), `insert into encryption_replicas (instance_id, release, mode, last_seen)
		values ('gone', '1.0.0', 'off', now() - interval '25 hours'), ('recent', '1.0.0', 'off', now() - interval '23 hours')`)
	s.Require().NoError(err)

	s.Require().NoError(database.UpsertReplica(context.Background(), DatabaseReplica{InstanceID: "replica-a", Release: "1.0.0", Mode: ModeOff}))

	var ids []string
	s.Require().NoError(s.db.NewSelect().Table("encryption_replicas").Column("instance_id").Order("instance_id").Scan(context.Background(), &ids))
	s.Equal([]string{"recent", "replica-a"}, ids)
}

func (s *DatabaseContentKeysTestSuite) Test_Database_PlaintextLockedReportsTheConstraintOnNotes() {
	database := NewDatabase(s.db)

	locked, err := database.PlaintextLocked(context.Background())
	s.Require().NoError(err)
	s.False(locked)

	_, err = s.db.ExecContext(context.Background(), "alter table notes add constraint "+PlaintextLockConstraint+" check (text is null) not valid")
	s.Require().NoError(err)
	locked, err = database.PlaintextLocked(context.Background())
	s.Require().NoError(err)
	s.True(locked, "also a lock that is not validated yet counts")
}

func (s *DatabaseContentKeysTestSuite) Test_Database_StartRefusesModeDecryptWhileThePlaintextLockIsSet() {
	key, fingerprint, err := contentcrypto.GenerateKey()
	s.Require().NoError(err)
	audit := auditlog.NewWriter(auditlog.NewDatabase(s.db))
	cfg := Config{Mode: ModeDecrypt, Keys: "1:" + key, EscrowConfirmed: fingerprint, InstanceID: "replica-decrypt"}
	first, err := Start(context.Background(), cfg, NewDatabase(s.db), audit)
	s.Require().NoError(err)
	first.Close()
	_, err = s.db.ExecContext(context.Background(), "alter table notes add constraint "+PlaintextLockConstraint+" check (text is null)")
	s.Require().NoError(err)

	second, err := Start(context.Background(), cfg, NewDatabase(s.db), audit)

	s.ErrorIs(err, ErrPlaintextLocked)
	s.Nil(second)
}
