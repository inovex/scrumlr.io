package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"uuid"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/httpfs"
	"github.com/peterldowns/pgtestdb"
	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"
	"scrumlr.io/server/initialize"
	"scrumlr.io/server/initialize/testDbTemplates"
)

const (
	schemaVersionWithEncryption    uint = 35
	schemaVersionWithoutEncryption uint = 34
	downgradeHint                       = "decrypt all notes with `scrumlr encryption decrypt` before downgrading"
)

// DatabaseContentEncryptionMigrationTestSuite runs against a migrated Postgres database (testcontainers).
type DatabaseContentEncryptionMigrationTestSuite struct {
	suite.Suite
	db *bun.DB

	author, board, column uuid.UUID
}

func TestDatabaseContentEncryptionMigrationTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseContentEncryptionMigrationTestSuite))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) SetupTest() {
	// fixed ids: the seeded template database is cached by the seed name
	s.author = uuid.MustParse("c0e1c000-0000-4000-8000-000000000001")
	s.board = uuid.MustParse("c0e1c000-0000-4000-8000-000000000002")
	s.column = uuid.MustParse("c0e1c000-0000-4000-8000-000000000003")
	s.db = testDbTemplates.NewBaseTestDB(s.T(), false, testDbTemplates.AdditionalSeed{
		Name: "content_encryption_migration_database_test_data",
		Func: s.seed,
	})
}

func (s *DatabaseContentEncryptionMigrationTestSuite) seed(db *bun.DB) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			panic(err)
		}
	}
	exec(`insert into users (id, name, account_type) values (?, 'Ada', 'ANONYMOUS')`, s.author)
	exec(`insert into boards (id, name) values (?, 'Retro')`, s.board)
	exec(`insert into columns (id, board, name) values (?, ?, 'Went well')`, s.column, s.board)
}

// helpers

func (s *DatabaseContentEncryptionMigrationTestSuite) exec(query string, args ...any) error {
	_, err := s.db.ExecContext(context.Background(), query, args...)
	return err
}

// insertNote inserts a note on the seeded board; nil arguments are stored as NULL.
func (s *DatabaseContentEncryptionMigrationTestSuite) insertNote(text any, textEnc []byte, textLength any) error {
	var enc any
	if textEnc != nil {
		enc = textEnc
	}
	return s.exec(`insert into notes (author, board, "column", text, text_enc, text_length) values (?, ?, ?, ?, ?, ?)`,
		s.author, s.board, s.column, text, enc, textLength)
}

func (s *DatabaseContentEncryptionMigrationTestSuite) count(query string, args ...any) int {
	var n int
	s.Require().NoError(s.db.QueryRowContext(context.Background(), query, args...).Scan(&n))
	return n
}

func (s *DatabaseContentEncryptionMigrationTestSuite) tableExists(table string) bool {
	return s.count(`select count(*) from information_schema.tables where table_schema = current_schema() and table_name = ?`, table) == 1
}

func (s *DatabaseContentEncryptionMigrationTestSuite) columnExists(table, column string) bool {
	return s.count(`select count(*) from information_schema.columns where table_schema = current_schema() and table_name = ? and column_name = ?`, table, column) == 1
}

func (s *DatabaseContentEncryptionMigrationTestSuite) columnIsNullable(table, column string) bool {
	var nullable string
	s.Require().NoError(s.db.QueryRowContext(context.Background(),
		`select is_nullable from information_schema.columns where table_schema = current_schema() and table_name = ? and column_name = ?`,
		table, column).Scan(&nullable))
	return nullable == "YES"
}

func (s *DatabaseContentEncryptionMigrationTestSuite) constraintExists(table, name string) bool {
	return s.count(`select count(*) from pg_constraint where conrelid = to_regclass(?) and conname = ?`, table, name) == 1
}

func (s *DatabaseContentEncryptionMigrationTestSuite) indexDefinition(name string) string {
	var definition string
	err := s.db.QueryRowContext(context.Background(),
		`select indexdef from pg_indexes where schemaname = current_schema() and indexname = ?`, name).Scan(&definition)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	s.Require().NoError(err)
	return definition
}

func (s *DatabaseContentEncryptionMigrationTestSuite) statisticsFunctionSource() string {
	var source string
	s.Require().NoError(s.db.QueryRowContext(context.Background(),
		`select prosrc from pg_proc where proname = 'record_deleted_board_statistics'`).Scan(&source))
	return source
}

// migrator runs migrations on the database of the current test with the same role the test connection uses.
func (s *DatabaseContentEncryptionMigrationTestSuite) migrator() *migrate.Migrate {
	conf := testDbTemplates.InitPgTestDB(s.T())
	role := pgtestdb.DefaultRole()
	if conf.TestRole != nil {
		role = *conf.TestRole
	}

	var database string
	s.Require().NoError(s.db.QueryRowContext(context.Background(), `select current_database()`).Scan(&database))

	source, err := httpfs.New(http.FS(initialize.Migrations), "migrations/sql")
	s.Require().NoError(err)

	url := fmt.Sprintf("postgres://%s:%s@%s:%s/%s?%s", role.Username, role.Password, conf.Host, conf.Port, database, conf.Options)
	m, err := migrate.NewWithSourceInstance("httpfs", source, url)
	s.Require().NoError(err)
	s.T().Cleanup(func() { _, _ = m.Close() })

	version, dirty, err := m.Version()
	s.Require().NoError(err)
	s.Require().False(dirty)
	s.Require().Equal(schemaVersionWithEncryption, version, "the encryption schema is the latest migration")
	return m
}

// requireRefusedDowngradeIsRecordedAsDirty: golang-migrate records the target version as dirty before it runs the
// down file, so a refused downgrade leaves version 34 dirty although the schema is still the one of version 35.
func (s *DatabaseContentEncryptionMigrationTestSuite) requireRefusedDowngradeIsRecordedAsDirty() {
	var version int64
	var dirty bool
	s.Require().NoError(s.db.QueryRowContext(context.Background(),
		`select version, dirty from schema_migrations`).Scan(&version, &dirty))
	s.Equal(int64(schemaVersionWithoutEncryption), version)
	s.True(dirty)
}

func (s *DatabaseContentEncryptionMigrationTestSuite) requireEncryptionSchema() {
	s.True(s.columnExists("notes", "text_enc"), "notes.text_enc still exists")
	s.True(s.columnExists("notes", "text_length"), "notes.text_length still exists")
	s.True(s.columnIsNullable("notes", "text"), "notes.text is still nullable")
	s.True(s.tableExists("board_keys"), "board_keys still exists")
	s.True(s.tableExists("encryption_settings"), "encryption_settings still exists")
	s.NotEmpty(s.indexDefinition("notes_text_enc_present_idx"), "the index of encrypted notes still exists")
}

// notes: exactly one of text and text_enc

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_NoteWithOnlyPlaintextIsAccepted() {
	s.NoError(s.insertNote("plain note", nil, nil))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_NoteWithPlaintextAndItsLengthIsAccepted() {
	s.NoError(s.insertNote("plain note", nil, 10))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_NoteWithOnlyCiphertextAndLengthIsAccepted() {
	s.NoError(s.insertNote(nil, []byte{0x01, 0x02, 0x03}, 20))

	s.Equal(1, s.count(`select count(*) from notes where text is null and text_enc is not null and text_length = 20`))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_NoteWithPlaintextAndCiphertextIsRejected() {
	err := s.insertNote("plain note", []byte{0x01}, 10)

	s.ErrorContains(err, "notes_text_or_text_enc")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_NoteWithoutPlaintextAndCiphertextIsRejected() {
	err := s.insertNote(nil, nil, 10)

	s.ErrorContains(err, "notes_text_or_text_enc")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_EncryptedNoteWithoutLengthIsRejected() {
	err := s.insertNote(nil, []byte{0x01}, nil)

	s.ErrorContains(err, "notes_text_enc_requires_length")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_EmptyPlaintextIsStillRejected() {
	err := s.insertNote("", nil, nil)

	s.ErrorContains(err, "notes_text_check")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_TextLengthOutsideNoteLimitsIsRejected() {
	for _, length := range []int{0, -1, 2049} {
		s.Run(fmt.Sprintf("length %d", length), func() {
			err := s.insertNote(nil, []byte{0x01}, length)

			s.ErrorContains(err, "notes_text_length_check")
		})
	}
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_TextLengthAtNoteLimitsIsAccepted() {
	s.NoError(s.insertNote(nil, []byte{0x01}, 1))
	s.NoError(s.insertNote(nil, []byte{0x02}, 2048))
}

// board_keys

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_BoardKeyIsDeletedWithItsBoard() {
	s.Require().NoError(s.exec(`insert into board_keys (board, kek_version, wrapped_key) values (?, 1, ?)`, s.board, []byte{0xAA}))

	s.Require().NoError(s.exec(`delete from boards where id = ?`, s.board))

	s.Equal(0, s.count(`select count(*) from board_keys`))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_BoardKeyDefaultsToFirstDataKeyVersion() {
	s.Require().NoError(s.exec(`insert into board_keys (board, kek_version, wrapped_key) values (?, 3, ?)`, s.board, []byte{0xAA}))

	s.Equal(1, s.count(`select count(*) from board_keys where board = ? and dek_version = 1 and rewrapped_at is null and created_at is not null`, s.board))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_BoardKeyRejectsInvalidValues() {
	tests := []struct {
		name       string
		kekVersion int
		dekVersion int
		wrappedKey []byte
		constraint string
	}{
		{"key encryption key version zero", 0, 1, []byte{0xAA}, "board_keys_kek_version_check"},
		{"negative key encryption key version", -1, 1, []byte{0xAA}, "board_keys_kek_version_check"},
		{"data key version zero", 1, 0, []byte{0xAA}, "board_keys_dek_version_check"},
		{"empty wrapped key", 1, 1, []byte{}, "board_keys_wrapped_key_check"},
	}
	for _, tt := range tests {
		s.Run(tt.name, func() {
			err := s.exec(`insert into board_keys (board, kek_version, dek_version, wrapped_key) values (?, ?, ?, ?)`,
				s.board, tt.kekVersion, tt.dekVersion, tt.wrappedKey)

			s.ErrorContains(err, tt.constraint)
		})
	}
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_BoardKeyRequiresWrappedKey() {
	err := s.exec(`insert into board_keys (board, kek_version, wrapped_key) values (?, 1, null)`, s.board)

	s.ErrorContains(err, "wrapped_key")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_SecondBoardKeyForSameBoardIsRejected() {
	s.Require().NoError(s.exec(`insert into board_keys (board, kek_version, wrapped_key) values (?, 1, ?)`, s.board, []byte{0xAA}))

	err := s.exec(`insert into board_keys (board, kek_version, wrapped_key) values (?, 2, ?)`, s.board, []byte{0xBB})

	s.ErrorContains(err, "board_keys_pkey")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_BoardKeyRequiresExistingBoard() {
	err := s.exec(`insert into board_keys (board, kek_version, wrapped_key) values (?, 1, ?)`,
		uuid.MustParse("c0e1c000-0000-4000-8000-0000000000ff"), []byte{0xAA})

	s.ErrorContains(err, "board_keys_board_fkey")
}

// encryption_settings

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_EncryptionSettingsStartWithOneRowInModeOff() {
	s.Equal(1, s.count(`select count(*) from encryption_settings`))
	s.Equal(1, s.count(`select count(*) from encryption_settings where id and mode = 'off' and changed_at is not null`))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_SecondEncryptionSettingsRowIsRejected() {
	s.Run("default id", func() {
		s.ErrorContains(s.exec(`insert into encryption_settings (mode) values ('on')`), "encryption_settings_pkey")
	})
	s.Run("other id", func() {
		s.ErrorContains(s.exec(`insert into encryption_settings (id, mode) values (false, 'on')`), "encryption_settings_id_check")
	})
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_EncryptionModeAcceptsKnownModes() {
	for _, mode := range []string{"decrypt", "on", "off"} {
		s.Run(mode, func() {
			s.NoError(s.exec(`update encryption_settings set mode = ?`, mode))
		})
	}
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_UnknownEncryptionModeIsRejected() {
	for _, mode := range []string{"ON", "enabled", ""} {
		s.Run(fmt.Sprintf("mode %q", mode), func() {
			s.ErrorContains(s.exec(`update encryption_settings set mode = ?`, mode), "encryption_settings_mode_check")
		})
	}
}

// encryption_key_checks

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_KeyCheckAcceptsLowercaseHexFingerprint() {
	s.NoError(s.exec(`insert into encryption_key_checks (kek_version, check_value) values (1, '0123456789abcdef0123456789abcdef')`))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_KeyCheckRejectsMalformedFingerprint() {
	tests := map[string]string{
		"too short":       "0123456789abcdef0123456789abcde",
		"too long":        "0123456789abcdef0123456789abcdef0",
		"not hex":         "0123456789abcdef0123456789abcdeg",
		"uppercase hex":   "0123456789ABCDEF0123456789ABCDEF",
		"empty":           "",
		"trailing spaces": "0123456789abcdef0123456789abcdef ",
	}
	for name, value := range tests {
		s.Run(name, func() {
			err := s.exec(`insert into encryption_key_checks (kek_version, check_value) values (1, ?)`, value)

			s.ErrorContains(err, "encryption_key_checks_check_value_check")
		})
	}
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_KeyCheckRejectsKeyVersionZero() {
	err := s.exec(`insert into encryption_key_checks (kek_version, check_value) values (0, '0123456789abcdef0123456789abcdef')`)

	s.ErrorContains(err, "encryption_key_checks_kek_version_check")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_SecondKeyCheckForSameVersionIsRejected() {
	s.Require().NoError(s.exec(`insert into encryption_key_checks (kek_version, check_value) values (1, '0123456789abcdef0123456789abcdef')`))

	err := s.exec(`insert into encryption_key_checks (kek_version, check_value) values (1, 'fedcba9876543210fedcba9876543210')`)

	s.ErrorContains(err, "encryption_key_checks_pkey")
}

// encryption_replicas

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_ReplicaHeartbeatStoresModeAndOptionalKeyring() {
	s.NoError(s.exec(`insert into encryption_replicas (instance_id, release, mode) values ('pod-a', '4.2.0', 'off')`))
	s.NoError(s.exec(`insert into encryption_replicas (instance_id, release, mode, keyring_fingerprint, active_kek_version) values ('pod-b', '4.2.0', 'on', 'abc', 2)`))

	s.Equal(2, s.count(`select count(*) from encryption_replicas where last_seen is not null`))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_ReplicaHeartbeatRejectsUnknownModeAndDuplicateInstance() {
	s.ErrorContains(s.exec(`insert into encryption_replicas (instance_id, release, mode) values ('pod-a', '4.2.0', 'enabled')`), "encryption_replicas_mode_check")

	s.Require().NoError(s.exec(`insert into encryption_replicas (instance_id, release, mode) values ('pod-a', '4.2.0', 'off')`))
	s.ErrorContains(s.exec(`insert into encryption_replicas (instance_id, release, mode) values ('pod-a', '4.2.1', 'on')`), "encryption_replicas_pkey")
}

// analytics on board deletion

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_DeletedBoardStatisticsUseTextLengthOfEncryptedNotes() {
	s.Require().NoError(s.insertNote("ten chars!", nil, nil))
	s.Require().NoError(s.insertNote(nil, []byte{0x01, 0x02}, 20))

	s.Require().NoError(s.exec(`delete from boards where id = ?`, s.board))

	var avg sql.NullInt64
	s.Require().NoError(s.db.QueryRowContext(context.Background(),
		`select avg_chars_per_note from deleted_boards where id = ?`, s.board).Scan(&avg))
	s.True(avg.Valid)
	s.Equal(int64(15), avg.Int64)
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_DeletedBoardStatisticsPreferPlaintextLength() {
	// a stored length that differs from LENGTH(text) shows that the statistics use the plaintext when there is one
	s.Require().NoError(s.insertNote("ten chars!", nil, 30))

	s.Require().NoError(s.exec(`delete from boards where id = ?`, s.board))

	s.Equal(1, s.count(`select count(*) from deleted_boards where id = ? and avg_chars_per_note = 10`, s.board))
}

// down migration

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_DowngradeIsRefusedWhileEncryptedNotesExist() {
	m := s.migrator()
	s.Require().NoError(s.insertNote("plain note", nil, nil))
	s.Require().NoError(s.insertNote(nil, []byte{0x01}, 5))

	err := m.Steps(-1)

	s.Require().Error(err)
	s.ErrorContains(err, downgradeHint)
	s.requireEncryptionSchema()
	s.requireRefusedDowngradeIsRecordedAsDirty()
	s.Equal(1, s.count(`select count(*) from notes where text_enc is not null`), "the encrypted note is kept")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_DowngradeIsRefusedWhileBoardKeysExist() {
	m := s.migrator()
	s.Require().NoError(s.exec(`insert into board_keys (board, kek_version, wrapped_key) values (?, 1, ?)`, s.board, []byte{0xAA}))

	err := m.Steps(-1)

	s.Require().Error(err)
	s.ErrorContains(err, downgradeHint)
	s.requireEncryptionSchema()
	s.requireRefusedDowngradeIsRecordedAsDirty()
	s.Equal(1, s.count(`select count(*) from board_keys`), "the board key is kept")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_PartialIndexFindsEncryptedNotesQuickly() {
	definition := s.indexDefinition("notes_text_enc_present_idx")

	s.Contains(definition, "notes USING btree (id)", "the index is on the ids of notes")
	s.Contains(definition, "WHERE (text_enc IS NOT NULL)", "only encrypted notes are indexed")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_DowngradeWithoutEncryptedDataRestoresPreviousSchema() {
	m := s.migrator()
	s.Require().NoError(s.insertNote("plain note", nil, 10))

	s.Require().NoError(m.Steps(-1))

	version, dirty, err := m.Version()
	s.Require().NoError(err)
	s.False(dirty)
	s.Equal(schemaVersionWithoutEncryption, version)

	s.False(s.columnIsNullable("notes", "text"), "notes.text is not null again")
	s.False(s.columnExists("notes", "text_enc"))
	s.False(s.columnExists("notes", "text_length"))
	s.False(s.constraintExists("notes", "notes_text_or_text_enc"))
	s.Empty(s.indexDefinition("notes_text_enc_present_idx"), "the index of encrypted notes is removed")
	s.True(s.constraintExists("notes", "notes_text_check"), "the check against empty text stays")
	for _, table := range []string{"board_keys", "encryption_key_checks", "encryption_replicas", "encryption_settings"} {
		s.False(s.tableExists(table), table)
	}
	s.Contains(s.statisticsFunctionSource(), "AVG(LENGTH(text))")
	s.NotContains(s.statisticsFunctionSource(), "text_length")
	s.Equal(1, s.count(`select count(*) from notes where text = 'plain note'`), "plaintext notes survive the downgrade")
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_DowngradeRemovesThePlaintextLock() {
	m := s.migrator()
	// the lock of the command line on a table without notes, e.g. after all notes were deleted
	s.Require().NoError(s.exec(`alter table notes add constraint notes_text_must_be_encrypted check (text is null)`))

	s.Require().NoError(m.Steps(-1))

	s.False(s.constraintExists("notes", "notes_text_must_be_encrypted"), "the previous release writes plaintext notes")
	s.NoError(s.exec(`insert into notes (author, board, "column", text) values (?, ?, ?, 'plain note')`, s.author, s.board, s.column))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_DowngradedStatisticsStillWork() {
	m := s.migrator()
	s.Require().NoError(s.insertNote("ten chars!", nil, 30))
	s.Require().NoError(m.Steps(-1))

	s.Require().NoError(s.exec(`delete from boards where id = ?`, s.board))

	s.Equal(1, s.count(`select count(*) from deleted_boards where id = ? and avg_chars_per_note = 10`, s.board))
}

func (s *DatabaseContentEncryptionMigrationTestSuite) Test_Database_UpgradeAfterDowngradeRestoresEncryptionSchema() {
	m := s.migrator()
	s.Require().NoError(m.Steps(-1))
	s.Require().NoError(s.exec(`insert into notes (author, board, "column", text) values (?, ?, ?, 'plain note')`, s.author, s.board, s.column))

	err := m.Up()

	s.Require().True(err == nil || errors.Is(err, migrate.ErrNoChange), "up after down: %v", err)
	s.requireEncryptionSchema()
	s.Equal(1, s.count(`select count(*) from notes where text = 'plain note' and text_enc is null and text_length is null`),
		"existing plaintext notes satisfy the new checks")
	s.Equal(1, s.count(`select count(*) from encryption_settings where mode = 'off'`))
	s.Contains(s.statisticsFunctionSource(), "AVG(COALESCE(LENGTH(text), text_length))")
}
