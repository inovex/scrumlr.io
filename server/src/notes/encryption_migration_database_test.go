package notes

import (
	"context"
	"fmt"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
	"scrumlr.io/server/initialize/testDbTemplates"
)

// DatabaseEncryptionMigrationTestSuite encrypts and decrypts stored notes and sets the plaintext lock against a
// migrated Postgres database (testcontainers).
type DatabaseEncryptionMigrationTestSuite struct {
	suite.Suite
	db *bun.DB

	user, board, otherBoard, column, otherColumn uuid.UUID

	// decrypt and on are key services of the same keyring, started in this order like a rollout
	decrypt, on *contentkeys.Service
}

func TestDatabaseEncryptionMigrationTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseEncryptionMigrationTestSuite))
}

func (s *DatabaseEncryptionMigrationTestSuite) SetupTest() {
	// fixed ids: the seeded template database is cached by the seed name
	s.user = uuid.MustParse("e7c0de10-0000-4000-8000-000000000001")
	s.board = uuid.MustParse("e7c0de10-0000-4000-8000-000000000002")
	s.otherBoard = uuid.MustParse("e7c0de10-0000-4000-8000-000000000003")
	s.column = uuid.MustParse("e7c0de10-0000-4000-8000-000000000004")
	s.otherColumn = uuid.MustParse("e7c0de10-0000-4000-8000-000000000005")
	s.db = testDbTemplates.NewBaseTestDB(s.T(), false, testDbTemplates.AdditionalSeed{
		Name: "note_encryption_migration_database_test_data",
		Func: s.seed,
	})

	key, fingerprint, err := contentcrypto.GenerateKey()
	s.Require().NoError(err)
	audit := auditlog.NewWriter(auditlog.NewDatabase(s.db))
	start := func(mode contentkeys.Mode, instance string) *contentkeys.Service {
		service, err := contentkeys.Start(context.Background(), contentkeys.Config{
			Mode: mode, Keys: "1:" + key, ActiveVersion: "1", EscrowConfirmed: fingerprint, InstanceID: instance,
		}, contentkeys.NewDatabase(s.db), audit)
		s.Require().NoError(err)
		s.T().Cleanup(service.Close)
		return service
	}
	s.decrypt = start(contentkeys.ModeDecrypt, "replica-decrypt")
	s.on = start(contentkeys.ModeOn, "replica-on")
}

func (s *DatabaseEncryptionMigrationTestSuite) seed(db *bun.DB) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			panic(err)
		}
	}
	exec(`insert into users (id, name, account_type) values (?, 'Ada', 'ANONYMOUS')`, s.user)
	exec(`insert into boards (id, name) values (?, 'Retro'), (?, 'Planning')`, s.board, s.otherBoard)
	exec(`insert into columns (id, board, name, color, visible, "index") values (?, ?, 'Went well', 'backlog-blue', true, 0), (?, ?, 'Ideas', 'backlog-blue', true, 0)`,
		s.column, s.board, s.otherColumn, s.otherBoard)
}

// plaintextNotes writes count plaintext notes on the board, like a server in mode off.
func (s *DatabaseEncryptionMigrationTestSuite) plaintextNotes(board, column uuid.UUID, count int) []DatabaseNote {
	database := NewNotesDatabase(s.db, PlaintextCipher{})
	var created []DatabaseNote
	for i := range count {
		note, err := database.CreateNote(context.Background(), DatabaseNoteInsert{
			Author: s.user, Board: board, Column: column, Text: fmt.Sprintf("%s %d", secretText, i),
		})
		s.Require().NoError(err)
		created = append(created, note)
	}
	return created
}

type migrationColumns struct {
	Text       *string
	TextEnc    []byte
	TextLength *int
}

func (s *DatabaseEncryptionMigrationTestSuite) stored(id uuid.UUID) migrationColumns {
	var row migrationColumns
	err := s.db.NewSelect().Table("notes").Column("text", "text_enc", "text_length").Where("id = ?", id).Scan(context.Background(), &row)
	s.Require().NoError(err)
	return row
}

func (s *DatabaseEncryptionMigrationTestSuite) count(where string) int {
	n, err := s.db.NewSelect().Table("notes").Where(where).Count(context.Background())
	s.Require().NoError(err)
	return int(n)
}

func (s *DatabaseEncryptionMigrationTestSuite) boardKeys() int {
	n, err := s.db.NewSelect().Table("board_keys").Count(context.Background())
	s.Require().NoError(err)
	return int(n)
}

// readAll reads the notes of the board through the notes path of a server in mode on.
func (s *DatabaseEncryptionMigrationTestSuite) readAll(board uuid.UUID) map[uuid.UUID]string {
	notes, err := NewNotesDatabase(s.db, s.on).GetAll(context.Background(), board)
	s.Require().NoError(err)
	texts := map[uuid.UUID]string{}
	for _, n := range notes {
		texts[n.ID] = n.Text
	}
	return texts
}

func texts(notes []DatabaseNote) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, n := range notes {
		out[n.ID] = n.Text
	}
	return out
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_MigrateEncryptsAllPlaintextNotesAndCountsThem() {
	first := s.plaintextNotes(s.board, s.column, 3)
	second := s.plaintextNotes(s.otherBoard, s.otherColumn, 2)
	var progress []ConversionProgress

	result, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{
		BatchSize: 2, // more than one batch per board
		Progress:  func(p ConversionProgress) { progress = append(progress, p) },
	})

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 2, Notes: 5}, result)
	s.Zero(s.count("text IS NOT NULL"), "no plaintext is left")
	s.Equal(5, s.count("text_enc IS NOT NULL"))
	for _, note := range append(first, second...) {
		row := s.stored(note.ID)
		s.Nil(row.Text)
		s.NotContains(string(row.TextEnc), secretText)
		s.Require().NotNil(row.TextLength)
		s.Equal(len([]rune(note.Text)), *row.TextLength)
	}
	s.Equal(texts(first), s.readAll(s.board), "the notes read the same afterwards")
	s.Equal(texts(second), s.readAll(s.otherBoard))
	s.Equal(2, s.boardKeys(), "each board got its key")
	s.Require().NotEmpty(progress)
	s.Equal(ConversionProgress{Boards: 2, Notes: 5}, progress[len(progress)-1])
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_MigrateIsRepeatable() {
	s.plaintextNotes(s.board, s.column, 2)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	added := s.plaintextNotes(s.otherBoard, s.otherColumn, 1) // e.g. written by a replica still in mode decrypt

	result, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 1, Notes: 1}, result, "only what is still plaintext is converted")
	s.Nil(s.stored(added[0].ID).Text)

	again, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	s.Equal(ConversionResult{}, again)
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_MigrateWithSeveralWorkers() {
	s.plaintextNotes(s.board, s.column, 4)
	s.plaintextNotes(s.otherBoard, s.otherColumn, 3)

	result, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{Workers: 3, BatchSize: 2, MaxRowsPerSecond: 1000})

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 2, Notes: 7}, result)
	s.Zero(s.count("text IS NOT NULL"))
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_MigrateSkipsABoardAnotherRunHolds() {
	held := s.plaintextNotes(s.board, s.column, 2)
	s.plaintextNotes(s.otherBoard, s.otherColumn, 1)
	tx, err := s.db.BeginTx(context.Background(), nil)
	s.Require().NoError(err)
	locked, err := lockBoardForConversion(context.Background(), tx, s.board)
	s.Require().NoError(err)
	s.Require().True(locked)

	result, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 1, LockedBoards: 1, Notes: 1, Remaining: 2}, result)
	s.NotNil(s.stored(held[0].ID).Text, "the held board stays as it is")

	s.Require().NoError(tx.Rollback())
	next, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 1, Notes: 2}, next, "the next run converts the skipped board")
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_MigrateKeepsANoteChangedMeanwhile() {
	notes := s.plaintextNotes(s.board, s.column, 2)
	changed := notes[0].ID
	hooks := conversionHooks{beforeUpdate: func(ctx context.Context, note uuid.UUID) {
		if note != changed {
			return
		}
		// a server in mode decrypt saves an edit between reading and updating the note
		_, err := s.db.NewUpdate().Table("notes").Set("text = ?", "edited meanwhile").Set("text_length = 16").Where("id = ?", note).Exec(ctx)
		s.Require().NoError(err)
	}}

	result, err := convertStoredNotes(context.Background(), s.db, s.on, true, ConversionOptions{}, hooks)

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 1, Notes: 1, Changed: 1, Remaining: 1}, result)
	row := s.stored(changed)
	s.Require().NotNil(row.Text)
	s.Equal("edited meanwhile", *row.Text, "the edit is not overwritten with the old text")
	s.Nil(row.TextEnc)

	next, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	s.Equal(1, next.Notes, "the next run encrypts the edited note")
	s.Equal("edited meanwhile", s.readAll(s.board)[changed])
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_MigrateDryRunWritesNothing() {
	s.plaintextNotes(s.board, s.column, 2)
	s.plaintextNotes(s.otherBoard, s.otherColumn, 1)

	result, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{DryRun: true})

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 2, Notes: 3, Remaining: 3}, result)
	s.Equal(3, s.count("text IS NOT NULL"))
	s.Zero(s.boardKeys(), "a dry run creates no board key")
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_DecryptRestoresThePlaintext() {
	notes := s.plaintextNotes(s.board, s.column, 3)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)

	result, err := DecryptStoredNotes(context.Background(), s.db, s.decrypt, ConversionOptions{BatchSize: 2})

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 1, Notes: 3}, result)
	s.Zero(s.count("text_enc IS NOT NULL"))
	for _, note := range notes {
		row := s.stored(note.ID)
		s.Require().NotNil(row.Text)
		s.Equal(note.Text, *row.Text)
		s.Nil(row.TextEnc)
		s.Require().NotNil(row.TextLength, "the length stays for the statistics")
	}

	again, err := DecryptStoredNotes(context.Background(), s.db, s.decrypt, ConversionOptions{})
	s.Require().NoError(err)
	s.Equal(ConversionResult{}, again, "decrypting is repeatable")
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_DecryptKeepsANoteChangedMeanwhile() {
	notes := s.plaintextNotes(s.board, s.column, 2)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	changed := notes[1].ID
	hooks := conversionHooks{beforeUpdate: func(ctx context.Context, note uuid.UUID) {
		if note != changed {
			return
		}
		_, err := s.db.NewUpdate().Table("notes").Set("text = ?", "edited meanwhile").Set("text_enc = NULL").Where("id = ?", note).Exec(ctx)
		s.Require().NoError(err)
	}}

	result, err := convertStoredNotes(context.Background(), s.db, s.decrypt, false, ConversionOptions{}, hooks)

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 1, Notes: 1, Changed: 1}, result)
	s.Equal("edited meanwhile", *s.stored(changed).Text)
}

// readyToDeleteBoardKeys stores mode decrypt and stops the replica in mode on, whose last heartbeat is age old.
func (s *DatabaseEncryptionMigrationTestSuite) readyToDeleteBoardKeys(age string) {
	s.on.Close() // stops its heartbeat
	_, err := s.db.ExecContext(context.Background(), "update encryption_settings set mode = 'decrypt'")
	s.Require().NoError(err)
	_, err = s.db.ExecContext(context.Background(),
		"update encryption_replicas set last_seen = now() - ?::interval where mode = 'on'", age)
	s.Require().NoError(err)
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_BoardKeysAreOnlyDeletedWithoutEncryptedNotes() {
	s.plaintextNotes(s.board, s.column, 1)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	s.readyToDeleteBoardKeys("1 hour")

	_, err = DeleteBoardKeys(context.Background(), s.db, DeleteBoardKeysOptions{})
	s.ErrorIs(err, ErrEncryptedNotesRemain)
	s.Equal(1, s.boardKeys(), "keys of encrypted notes are kept")

	_, err = DecryptStoredNotes(context.Background(), s.db, s.decrypt, ConversionOptions{})
	s.Require().NoError(err)
	deleted, err := DeleteBoardKeys(context.Background(), s.db, DeleteBoardKeysOptions{})
	s.Require().NoError(err)
	s.Equal(1, deleted)
	s.Zero(s.boardKeys())
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_BoardKeysAreOnlyDeletedInModeDecrypt() {
	s.plaintextNotes(s.board, s.column, 1)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	_, err = DecryptStoredNotes(context.Background(), s.db, s.decrypt, ConversionOptions{})
	s.Require().NoError(err)
	// the replica in mode on started last, so mode on is stored

	_, err = DeleteBoardKeys(context.Background(), s.db, DeleteBoardKeysOptions{})

	s.ErrorIs(err, ErrModeNotDecrypt)
	s.Equal(1, s.boardKeys())
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_BoardKeysAreKeptWhileAReplicaInModeOnMayRun() {
	s.plaintextNotes(s.board, s.column, 1)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	_, err = DecryptStoredNotes(context.Background(), s.db, s.decrypt, ConversionOptions{})
	s.Require().NoError(err)

	for _, age := range []string{"0 seconds", "3 minutes"} { // 3 minutes: stale for status, but within the window
		s.readyToDeleteBoardKeys(age)

		_, err = DeleteBoardKeys(context.Background(), s.db, DeleteBoardKeysOptions{})

		s.ErrorIs(err, ErrReplicaInModeOn, age)
		s.ErrorContains(err, "replica-on", "the error names the replica")
		s.Equal(1, s.boardKeys(), age)
	}

	s.readyToDeleteBoardKeys("3 minutes")
	deleted, err := DeleteBoardKeys(context.Background(), s.db, DeleteBoardKeysOptions{ReplicaWindow: time.Minute})
	s.Require().NoError(err, "the window is configurable")
	s.Equal(1, deleted)
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_MigrateSkipsABoardDeletedMeanwhile() {
	s.plaintextNotes(s.board, s.column, 2)
	s.plaintextNotes(s.otherBoard, s.otherColumn, 1)
	deleted := false
	hooks := conversionHooks{beforeConvert: func(ctx context.Context, _ uuid.UUID) {
		if deleted {
			return
		}
		deleted = true
		// the first board (by id) is deleted before its key is created
		_, err := s.db.ExecContext(ctx, "delete from boards where id = ?", s.board)
		s.Require().NoError(err)
	}}

	result, err := convertStoredNotes(context.Background(), s.db, s.on, true, ConversionOptions{}, hooks)

	s.Require().NoError(err, "a deleted board does not stop the run")
	s.Equal(ConversionResult{Boards: 1, DeletedBoards: 1, Notes: 1}, result)
	s.Zero(s.count("text IS NOT NULL"))
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_DecryptCountsADefectiveNoteAndContinues() {
	notes := s.plaintextNotes(s.board, s.column, 3)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	broken := notes[1].ID
	_, err = s.db.NewUpdate().Table("notes").Set("text_enc = ?", []byte{1, 0, 0, 0, 1, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9, 9}).
		Where("id = ?", broken).Exec(context.Background())
	s.Require().NoError(err)
	var failures []ConversionFailure

	result, err := DecryptStoredNotes(context.Background(), s.db, s.decrypt, ConversionOptions{
		Failure: func(f ConversionFailure) { failures = append(failures, f) },
	})

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 1, Notes: 2, Failed: 1, Remaining: 1}, result)
	s.Require().Len(failures, 1)
	s.Equal(broken, failures[0].Note)
	s.Equal(s.board, failures[0].Board)
	s.Contains(failures[0].Err.Error(), broken.String())
	s.NotContains(failures[0].Err.Error(), secretText)
	s.NotNil(s.stored(broken).TextEnc, "the defective note stays as it is")
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_DecryptCountsTheNotesOfABoardWithoutKey() {
	s.plaintextNotes(s.board, s.column, 2)
	s.plaintextNotes(s.otherBoard, s.otherColumn, 1)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)
	_, err = s.db.ExecContext(context.Background(), "delete from board_keys where board = ?", s.board)
	s.Require().NoError(err)
	failed := 0

	result, err := DecryptStoredNotes(context.Background(), s.db, s.decrypt, ConversionOptions{
		Failure: func(f ConversionFailure) {
			failed++
			s.ErrorIs(f.Err, contentkeys.ErrBoardKeyMissing)
		},
	})

	s.Require().NoError(err)
	s.Equal(ConversionResult{Boards: 1, Notes: 1, Failed: 2, Remaining: 2}, result)
	s.Equal(2, failed)
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_LockRemovesItselfWhenPlaintextAppearsBeforeTheValidation() {
	hooks := lockHooks{afterCheck: func(ctx context.Context) {
		// a server in mode decrypt writes a plaintext note after the check, before the constraint exists
		s.plaintextNotes(s.board, s.column, 1)
	}}

	changed, err := lockPlaintext(context.Background(), s.db, 5*time.Second, hooks)

	s.ErrorIs(err, ErrPlaintextNotesRemain)
	s.False(changed)
	state, err := GetPlaintextLock(context.Background(), s.db)
	s.Require().NoError(err)
	s.Equal(PlaintextLockState{}, state, "the constraint that failed its validation is removed again")
	s.Equal(1, s.count("text IS NOT NULL"))
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_LockValidatesALockThatWasNotValidatedYet() {
	_, err := s.db.ExecContext(context.Background(),
		"alter table notes add constraint "+PlaintextLockConstraint+" check (text is null) not valid")
	s.Require().NoError(err)
	state, err := GetPlaintextLock(context.Background(), s.db)
	s.Require().NoError(err)
	s.Require().Equal(PlaintextLockState{Present: true}, state)

	changed, err := LockPlaintext(context.Background(), s.db, 5*time.Second)

	s.Require().NoError(err)
	s.True(changed)
	state, err = GetPlaintextLock(context.Background(), s.db)
	s.Require().NoError(err)
	s.Equal(PlaintextLockState{Present: true, Validated: true}, state)
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_LockIsRefusedWhilePlaintextNotesExist() {
	s.plaintextNotes(s.board, s.column, 1)

	changed, err := LockPlaintext(context.Background(), s.db, 5*time.Second)

	s.ErrorIs(err, ErrPlaintextNotesRemain)
	s.False(changed)
	state, err := GetPlaintextLock(context.Background(), s.db)
	s.Require().NoError(err)
	s.Equal(PlaintextLockState{}, state, "a refused lock leaves no constraint behind")
}

func (s *DatabaseEncryptionMigrationTestSuite) Test_Database_LockRefusesPlaintextWritesUntilUnlocked() {
	s.plaintextNotes(s.board, s.column, 1)
	_, err := EncryptStoredNotes(context.Background(), s.db, s.on, ConversionOptions{})
	s.Require().NoError(err)

	changed, err := LockPlaintext(context.Background(), s.db, 5*time.Second)
	s.Require().NoError(err)
	s.True(changed)
	state, err := GetPlaintextLock(context.Background(), s.db)
	s.Require().NoError(err)
	s.Equal(PlaintextLockState{Present: true, Validated: true}, state)

	_, err = NewNotesDatabase(s.db, PlaintextCipher{}).CreateNote(context.Background(),
		DatabaseNoteInsert{Author: s.user, Board: s.board, Column: s.column, Text: "plaintext"})
	s.Error(err, "the lock refuses a plaintext note")
	_, err = NewNotesDatabase(s.db, s.on).CreateNote(context.Background(),
		DatabaseNoteInsert{Author: s.user, Board: s.board, Column: s.column, Text: "encrypted"})
	s.NoError(err, "encrypted notes are written as before")

	again, err := LockPlaintext(context.Background(), s.db, 5*time.Second)
	s.Require().NoError(err)
	s.False(again, "locking twice changes nothing")

	removed, err := UnlockPlaintext(context.Background(), s.db, 5*time.Second)
	s.Require().NoError(err)
	s.True(removed)
	_, err = NewNotesDatabase(s.db, PlaintextCipher{}).CreateNote(context.Background(),
		DatabaseNoteInsert{Author: s.user, Board: s.board, Column: s.column, Text: "plaintext again"})
	s.NoError(err, "after unlock plaintext notes can be written again")

	removedAgain, err := UnlockPlaintext(context.Background(), s.db, 5*time.Second)
	s.Require().NoError(err)
	s.False(removedAgain)
}
