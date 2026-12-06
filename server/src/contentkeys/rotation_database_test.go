package contentkeys

import (
	"context"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"

	"scrumlr.io/server/initialize/testDbTemplates"
)

// DatabaseContentKeyRotationTestSuite runs the queries of key rotation and status against a migrated Postgres
// database.
type DatabaseContentKeyRotationTestSuite struct {
	suite.Suite
	db *bun.DB

	user   uuid.UUID
	boards []uuid.UUID
	column uuid.UUID
}

func TestDatabaseContentKeyRotationTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseContentKeyRotationTestSuite))
}

func (s *DatabaseContentKeyRotationTestSuite) SetupTest() {
	// fixed ids in ascending order: the seeded template database is cached by the seed name
	s.user = uuid.MustParse("c0e7c000-0000-4000-8000-000000000101")
	s.column = uuid.MustParse("c0e7c000-0000-4000-8000-000000000102")
	s.boards = []uuid.UUID{
		uuid.MustParse("c0e7c000-0000-4000-8000-000000000111"),
		uuid.MustParse("c0e7c000-0000-4000-8000-000000000112"),
		uuid.MustParse("c0e7c000-0000-4000-8000-000000000113"),
		uuid.MustParse("c0e7c000-0000-4000-8000-000000000114"),
	}
	s.db = testDbTemplates.NewBaseTestDB(s.T(), false, testDbTemplates.AdditionalSeed{
		Name: "content_key_rotation_database_test_data",
		Func: s.seed,
	})
}

func (s *DatabaseContentKeyRotationTestSuite) seed(db *bun.DB) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			panic(err)
		}
	}
	exec(`insert into users (id, name, account_type) values (?, 'Ada', 'ANONYMOUS')`, s.user)
	for i, b := range s.boards {
		exec(`insert into boards (id, name) values (?, ?)`, b, "Board "+string(rune('A'+i)))
	}
	exec(`insert into columns (id, board, name, color, visible, "index") values (?, ?, 'Went well', 'backlog-blue', true, 0)`, s.column, s.boards[0])
}

func (s *DatabaseContentKeyRotationTestSuite) insertKey(board uuid.UUID, kek uint32, wrapped string) DatabaseBoardKey {
	key, err := NewDatabase(s.db).InsertBoardKey(context.Background(), DatabaseBoardKey{Board: board, KEKVersion: kek, DEKVersion: 1, WrappedKey: []byte(wrapped)})
	s.Require().NoError(err)
	return key
}

func (s *DatabaseContentKeyRotationTestSuite) Test_Database_ListBoardKeysToRewrapSkipsTheActiveVersionAndPagesByBoard() {
	database := NewDatabase(s.db)
	s.insertKey(s.boards[0], 1, "a")
	s.insertKey(s.boards[1], 2, "b")
	s.insertKey(s.boards[2], 1, "c")
	s.insertKey(s.boards[3], 3, "d")

	first, err := database.ListBoardKeysToRewrap(context.Background(), 2, uuid.Nil(), 2)
	s.Require().NoError(err)
	s.Require().Len(first, 2)
	s.Equal(s.boards[0], first[0].Board)
	s.Equal(s.boards[2], first[1].Board)
	s.Equal([]byte("c"), first[1].WrappedKey)
	s.Equal(uint32(1), first[1].KEKVersion)

	second, err := database.ListBoardKeysToRewrap(context.Background(), 2, first[1].Board, 2)
	s.Require().NoError(err)
	s.Require().Len(second, 1)
	s.Equal(s.boards[3], second[0].Board)

	last, err := database.ListBoardKeysToRewrap(context.Background(), 2, second[0].Board, 2)
	s.Require().NoError(err)
	s.Empty(last)
}

func (s *DatabaseContentKeyRotationTestSuite) Test_Database_UpdateBoardKeyWrapReplacesTheUnchangedRow() {
	database := NewDatabase(s.db)
	old := s.insertKey(s.boards[0], 1, "old")

	updated, err := database.UpdateBoardKeyWrap(context.Background(), old, 2, []byte("new"))
	s.Require().NoError(err)
	s.True(updated)

	var row struct {
		KEKVersion  uint32     `bun:"kek_version"`
		DEKVersion  uint32     `bun:"dek_version"`
		WrappedKey  []byte     `bun:"wrapped_key"`
		CreatedAt   time.Time  `bun:"created_at"`
		RewrappedAt *time.Time `bun:"rewrapped_at"`
	}
	s.Require().NoError(s.db.NewSelect().Table("board_keys").
		Column("kek_version", "dek_version", "wrapped_key", "created_at", "rewrapped_at").
		Where("board = ?", s.boards[0]).Scan(context.Background(), &row))
	s.Equal(uint32(2), row.KEKVersion)
	s.Equal(uint32(1), row.DEKVersion, "the data key version stays")
	s.Equal([]byte("new"), row.WrappedKey)
	s.Require().NotNil(row.RewrappedAt)
	s.False(row.RewrappedAt.Before(row.CreatedAt))
}

func (s *DatabaseContentKeyRotationTestSuite) Test_Database_UpdateBoardKeyWrapLeavesAChangedRow() {
	database := NewDatabase(s.db)
	old := s.insertKey(s.boards[0], 1, "old")
	_, err := s.db.ExecContext(context.Background(), `update board_keys set wrapped_key = 'concurrent', kek_version = 2 where board = ?`, s.boards[0])
	s.Require().NoError(err)

	updated, err := database.UpdateBoardKeyWrap(context.Background(), old, 3, []byte("new"))

	s.Require().NoError(err)
	s.False(updated)
	stored, err := database.GetBoardKey(context.Background(), s.boards[0])
	s.Require().NoError(err)
	s.Equal([]byte("concurrent"), stored.WrappedKey)
	s.Equal(uint32(2), stored.KEKVersion)
}

func (s *DatabaseContentKeyRotationTestSuite) Test_Database_UpdateBoardKeyWrapLeavesARowWhoseWrappedKeyAloneChanged() {
	database := NewDatabase(s.db)
	old := s.insertKey(s.boards[0], 1, "old")
	_, err := s.db.ExecContext(context.Background(), `update board_keys set wrapped_key = 'concurrent' where board = ?`, s.boards[0])
	s.Require().NoError(err)

	updated, err := database.UpdateBoardKeyWrap(context.Background(), old, 2, []byte("new"))

	s.Require().NoError(err)
	s.False(updated, "the same key version with another wrapped key is a concurrent change")
	stored, err := database.GetBoardKey(context.Background(), s.boards[0])
	s.Require().NoError(err)
	s.Equal([]byte("concurrent"), stored.WrappedKey)
	s.Equal(uint32(1), stored.KEKVersion)
}

func (s *DatabaseContentKeyRotationTestSuite) Test_Database_UpdateBoardKeyWrapReportsADeletedRow() {
	database := NewDatabase(s.db)
	old := s.insertKey(s.boards[0], 1, "old")
	_, err := s.db.ExecContext(context.Background(), `delete from board_keys where board = ?`, s.boards[0])
	s.Require().NoError(err)

	updated, err := database.UpdateBoardKeyWrap(context.Background(), old, 2, []byte("new"))

	s.Require().NoError(err)
	s.False(updated)
	var count int
	s.Require().NoError(s.db.NewSelect().Table("board_keys").ColumnExpr("count(*)").Scan(context.Background(), &count))
	s.Equal(0, count)
}

func (s *DatabaseContentKeyRotationTestSuite) Test_Database_BoardKeyStatsSummarizeEachVersion() {
	database := NewDatabase(s.db)
	stats, err := database.BoardKeyStats(context.Background())
	s.Require().NoError(err)
	s.Empty(stats)

	_, err = s.db.ExecContext(context.Background(), `insert into board_keys (board, kek_version, wrapped_key, created_at, rewrapped_at) values
		(?, 1, 'a', '2026-01-01T00:00:00Z', null),
		(?, 1, 'b', '2026-02-01T00:00:00Z', null),
		(?, 2, 'c', '2026-03-01T00:00:00Z', '2026-05-01T00:00:00Z'),
		(?, 2, 'd', '2026-01-15T00:00:00Z', '2026-04-01T00:00:00Z')`,
		s.boards[0], s.boards[1], s.boards[2], s.boards[3])
	s.Require().NoError(err)

	stats, err = database.BoardKeyStats(context.Background())

	s.Require().NoError(err)
	s.Require().Len(stats, 2)
	s.Equal(uint32(1), stats[0].KEKVersion)
	s.Equal(2, stats[0].BoardKeys)
	s.True(stats[0].OldestCreatedAt.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
	s.Nil(stats[0].OldestRewrappedAt)
	s.Equal(uint32(2), stats[1].KEKVersion)
	s.Equal(2, stats[1].BoardKeys)
	s.True(stats[1].OldestCreatedAt.Equal(time.Date(2026, 1, 15, 0, 0, 0, 0, time.UTC)))
	s.Require().NotNil(stats[1].OldestRewrappedAt)
	s.True(stats[1].OldestRewrappedAt.Equal(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)))
}

func (s *DatabaseContentKeyRotationTestSuite) Test_Database_StatusSnapshotReadsEveryPart() {
	database := NewDatabase(s.db)
	snapshot, err := database.StatusSnapshot(context.Background())
	s.Require().NoError(err)
	s.Equal(ModeOff, snapshot.Mode)
	s.Empty(snapshot.BoardKeys)
	s.Empty(snapshot.KeyChecks)
	s.Equal(DatabaseNoteCounts{}, snapshot.Notes)
	s.Empty(snapshot.Heartbeats)

	ctx := context.Background()
	exec := func(query string, args ...any) {
		_, err := s.db.ExecContext(ctx, query, args...)
		s.Require().NoError(err)
	}
	exec(`update encryption_settings set mode = 'decrypt'`)
	exec(`insert into board_keys (board, kek_version, wrapped_key) values (?, 1, 'a'), (?, 2, 'b'), (?, 2, 'c')`, s.boards[0], s.boards[1], s.boards[2])
	exec(`insert into encryption_key_checks (kek_version, check_value) values (2, '0123456789abcdef0123456789abcdef')`)
	for range 2 {
		exec(`insert into notes (id, author, board, "column", text) values (?, ?, ?, ?, 'plain')`, uuid.New(), s.user, s.boards[0], s.column)
	}
	exec(`insert into notes (id, author, board, "column", text, text_enc, text_length) values (?, ?, ?, ?, null, '\x01', 5)`,
		uuid.New(), s.user, s.boards[0], s.column)
	exec(`insert into encryption_replicas (instance_id, release, mode, last_seen) values ('a', '2.0.0', 'decrypt', now() - interval '90 seconds')`)

	snapshot, err = database.StatusSnapshot(ctx)

	s.Require().NoError(err)
	s.Equal(ModeDecrypt, snapshot.Mode)
	s.Require().Len(snapshot.BoardKeys, 2)
	s.Equal(uint32(1), snapshot.BoardKeys[0].KEKVersion)
	s.Equal(1, snapshot.BoardKeys[0].BoardKeys)
	s.Equal(uint32(2), snapshot.BoardKeys[1].KEKVersion)
	s.Equal(2, snapshot.BoardKeys[1].BoardKeys)
	s.Equal([]DatabaseKeyCheck{{KEKVersion: 2, CheckValue: "0123456789abcdef0123456789abcdef"}}, snapshot.KeyChecks)
	s.Equal(DatabaseNoteCounts{Plaintext: 2, Encrypted: 1}, snapshot.Notes)
	s.Require().Len(snapshot.Heartbeats, 1)
	s.Equal("a", snapshot.Heartbeats[0].InstanceID)
	s.GreaterOrEqual(snapshot.Heartbeats[0].Age, 90*time.Second)
}

func (s *DatabaseContentKeyRotationTestSuite) Test_Database_GetReplicaHeartbeatsReportTheAgeByTheDatabaseClock() {
	database := NewDatabase(s.db)
	_, err := s.db.ExecContext(context.Background(), `insert into encryption_replicas
		(instance_id, release, mode, keyring_fingerprint, active_kek_version, last_seen) values
		('b-old', '1.0.0', 'decrypt', null, null, now() - interval '90 seconds'),
		('a-new', '2.0.0', 'on', '0123456789abcdef0123456789abcdef', 2, now())`)
	s.Require().NoError(err)

	heartbeats, err := database.GetReplicaHeartbeats(context.Background())

	s.Require().NoError(err)
	s.Require().Len(heartbeats, 2)
	s.Equal("a-new", heartbeats[0].InstanceID)
	s.Equal("2.0.0", heartbeats[0].Release)
	s.Equal(ModeOn, heartbeats[0].Mode)
	s.Require().NotNil(heartbeats[0].KeyringFingerprint)
	s.Equal("0123456789abcdef0123456789abcdef", *heartbeats[0].KeyringFingerprint)
	s.Require().NotNil(heartbeats[0].ActiveKEKVersion)
	s.Equal(uint32(2), *heartbeats[0].ActiveKEKVersion)
	s.Less(heartbeats[0].Age, 5*time.Second)
	s.False(heartbeats[0].LastSeen.IsZero())

	s.Equal("b-old", heartbeats[1].InstanceID)
	s.Nil(heartbeats[1].KeyringFingerprint)
	s.Nil(heartbeats[1].ActiveKEKVersion)
	s.GreaterOrEqual(heartbeats[1].Age, 90*time.Second)
	s.Less(heartbeats[1].Age, 95*time.Second)
}
