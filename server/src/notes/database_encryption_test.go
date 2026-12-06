package notes

import (
	"context"
	"testing"
	"unicode/utf8"

	"uuid"

	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
	"scrumlr.io/server/initialize/testDbTemplates"
)

// DatabaseNoteEncryptionTestSuite stores and reads note texts with the real key service against a migrated Postgres
// database (testcontainers).
type DatabaseNoteEncryptionTestSuite struct {
	suite.Suite
	db *bun.DB

	user, board, otherBoard, column, otherColumn uuid.UUID

	// decrypt and on are key services of the same keyring, started in this order like a rollout
	decrypt, on *contentkeys.Service
}

func TestDatabaseNoteEncryptionTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseNoteEncryptionTestSuite))
}

func (s *DatabaseNoteEncryptionTestSuite) SetupTest() {
	// fixed ids: the seeded template database is cached by the seed name
	s.user = uuid.MustParse("e7c0de00-0000-4000-8000-000000000001")
	s.board = uuid.MustParse("e7c0de00-0000-4000-8000-000000000002")
	s.otherBoard = uuid.MustParse("e7c0de00-0000-4000-8000-000000000003")
	s.column = uuid.MustParse("e7c0de00-0000-4000-8000-000000000004")
	s.otherColumn = uuid.MustParse("e7c0de00-0000-4000-8000-000000000005")
	s.db = testDbTemplates.NewBaseTestDB(s.T(), false, testDbTemplates.AdditionalSeed{
		Name: "note_encryption_database_test_data",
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

func (s *DatabaseNoteEncryptionTestSuite) seed(db *bun.DB) {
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

type storedColumns struct {
	Text       *string
	TextEnc    []byte
	TextLength *int
}

func (s *DatabaseNoteEncryptionTestSuite) stored(id uuid.UUID) storedColumns {
	var row storedColumns
	err := s.db.NewSelect().Table("notes").Column("text", "text_enc", "text_length").Where("id = ?", id).Scan(context.Background(), &row)
	s.Require().NoError(err)
	return row
}

func (s *DatabaseNoteEncryptionTestSuite) create(database NotesDatabase, board, column uuid.UUID, text string) DatabaseNote {
	note, err := database.CreateNote(context.Background(), DatabaseNoteInsert{Author: s.user, Board: board, Column: column, Text: text})
	s.Require().NoError(err)
	return note
}

func (s *DatabaseNoteEncryptionTestSuite) Test_Database_ModeOnStoresOnlyCiphertextAndReadsItBack() {
	database := NewNotesDatabase(s.db, s.on)

	note := s.create(database, s.board, s.column, secretText)

	s.Equal(secretText, note.Text)
	row := s.stored(note.ID)
	s.Nil(row.Text, "text IS NULL")
	s.NotEmpty(row.TextEnc, "text_enc is set")
	s.NotContains(string(row.TextEnc), secretText)
	s.Require().NotNil(row.TextLength)
	s.Equal(int(secretTextLength), *row.TextLength)

	read, err := database.Get(context.Background(), note.ID)
	s.Require().NoError(err)
	s.Equal(secretText, read.Text)
	all, err := database.GetAll(context.Background(), s.board)
	s.Require().NoError(err)
	s.Require().Len(all, 1)
	s.Equal(secretText, all[0].Text)
}

func (s *DatabaseNoteEncryptionTestSuite) Test_Database_ModeOnEncryptsAnUpdatedPlaintextNote() {
	plain := s.create(NewNotesDatabase(s.db, s.decrypt), s.board, s.column, "written in mode decrypt")
	database := NewNotesDatabase(s.db, s.on)

	updated, err := database.UpdateNote(context.Background(), s.user, DatabaseNoteUpdate{ID: plain.ID, Board: s.board, Text: new("now a secret"), Edited: true})

	s.Require().NoError(err)
	s.Equal("now a secret", updated.Text)
	row := s.stored(plain.ID)
	s.Nil(row.Text)
	s.NotEmpty(row.TextEnc)
	s.Require().NotNil(row.TextLength)
	s.Equal(len("now a secret"), *row.TextLength)
}

func (s *DatabaseNoteEncryptionTestSuite) Test_Database_ModeDecryptReadsBothFormsAndWritesPlaintext() {
	encrypted := s.create(NewNotesDatabase(s.db, s.on), s.board, s.column, secretText)
	database := NewNotesDatabase(s.db, s.decrypt)
	plain := s.create(database, s.board, s.column, "plain note")

	row := s.stored(plain.ID)
	s.Require().NotNil(row.Text)
	s.Equal("plain note", *row.Text)
	s.Nil(row.TextEnc)
	s.Require().NotNil(row.TextLength)
	s.Equal(len("plain note"), *row.TextLength)

	all, err := database.GetAll(context.Background(), s.board)
	s.Require().NoError(err)
	texts := map[uuid.UUID]string{}
	for _, note := range all {
		texts[note.ID] = note.Text
	}
	s.Equal(map[uuid.UUID]string{encrypted.ID: secretText, plain.ID: "plain note"}, texts)

	updated, err := database.UpdateNote(context.Background(), s.user, DatabaseNoteUpdate{ID: encrypted.ID, Board: s.board, Text: new("decrypted again"), Edited: true})
	s.Require().NoError(err)
	s.Equal("decrypted again", updated.Text)
	row = s.stored(encrypted.ID)
	s.Require().NotNil(row.Text)
	s.Equal("decrypted again", *row.Text)
	s.Nil(row.TextEnc, "text_enc is dropped")
}

func (s *DatabaseNoteEncryptionTestSuite) Test_Database_CiphertextMovedToAnotherNoteCannotBeRead() {
	database := NewNotesDatabase(s.db, s.on)
	source := s.create(database, s.board, s.column, secretText)
	target := s.create(database, s.otherBoard, s.otherColumn, "other board")

	_, err := s.db.NewUpdate().Table("notes").
		Set("text_enc = (select text_enc from notes where id = ?)", source.ID).
		Where("id = ?", target.ID).
		Exec(context.Background())
	s.Require().NoError(err)

	_, err = database.Get(context.Background(), target.ID)
	s.Error(err, "a ciphertext only opens for its own board and note")
	_, err = database.GetAll(context.Background(), s.otherBoard)
	s.Error(err)
}

func (s *DatabaseNoteEncryptionTestSuite) Test_Database_StatisticsOfDeletedBoardsCountEncryptedNotesWithTheirLength() {
	database := NewNotesDatabase(s.db, s.on)
	s.create(database, s.board, s.column, "1234")       // 4 characters
	s.create(database, s.board, s.column, "12345678ää") // 10 characters

	_, err := s.db.ExecContext(context.Background(), `delete from boards where id = ?`, s.board)
	s.Require().NoError(err)

	var average int
	err = s.db.NewSelect().Table("deleted_boards").Column("avg_chars_per_note").Where("id = ?", s.board).Scan(context.Background(), &average)
	s.Require().NoError(err)
	s.Equal(7, average)
}

func (s *DatabaseNoteEncryptionTestSuite) requireOnlyCiphertext(id uuid.UUID, text string) {
	row := s.stored(id)
	s.Nil(row.Text, "text IS NULL")
	s.NotEmpty(row.TextEnc, "text_enc is set")
	s.NotContains(string(row.TextEnc), text)
	s.Require().NotNil(row.TextLength)
	s.Equal(utf8.RuneCountInString(text), *row.TextLength)
}

func (s *DatabaseNoteEncryptionTestSuite) Test_Database_ModeOnEncryptsATextChangedTogetherWithThePosition() {
	database := NewNotesDatabase(s.db, s.on)
	first := s.create(database, s.board, s.column, "first")   // rank 0
	second := s.create(database, s.board, s.column, "second") // rank 1

	moved, err := database.UpdateNote(context.Background(), s.user, DatabaseNoteUpdate{
		ID: first.ID, Board: s.board, Text: new(secretText), Edited: true,
		Position: &NoteUpdatePosition{Column: s.column, Rank: 1},
	})

	s.Require().NoError(err)
	s.Equal(secretText, moved.Text)
	s.Equal(1, moved.Rank)
	s.Nil(moved.Stack)
	s.requireOnlyCiphertext(first.ID, secretText)
	read, err := database.Get(context.Background(), first.ID)
	s.Require().NoError(err)
	s.Equal(secretText, read.Text)
	s.Equal(1, read.Rank)
	other, err := database.Get(context.Background(), second.ID)
	s.Require().NoError(err)
	s.Equal("second", other.Text)
	s.Equal(0, other.Rank, "the other note makes room")
}

func (s *DatabaseNoteEncryptionTestSuite) Test_Database_ModeOnEncryptsATextChangedWhileStackingTheNote() {
	database := NewNotesDatabase(s.db, s.on)
	parent := s.create(database, s.board, s.column, "parent") // rank 0
	child := s.create(database, s.board, s.column, "child")   // rank 1

	stacked, err := database.UpdateNote(context.Background(), s.user, DatabaseNoteUpdate{
		ID: child.ID, Board: s.board, Text: new(secretText), Edited: true,
		Position: &NoteUpdatePosition{Column: s.column, Stack: &parent.ID, Rank: 0},
	})

	s.Require().NoError(err)
	s.Equal(secretText, stacked.Text)
	s.Require().NotNil(stacked.Stack)
	s.Equal(parent.ID, *stacked.Stack)
	s.Equal(0, stacked.Rank)
	s.requireOnlyCiphertext(child.ID, secretText)
	stack, err := database.GetStack(context.Background(), parent.ID)
	s.Require().NoError(err)
	s.Require().Len(stack, 2)
	byID := map[uuid.UUID]DatabaseNote{}
	for _, note := range stack {
		byID[note.ID] = note
	}
	s.Equal("parent", byID[parent.ID].Text)
	s.Equal(0, byID[parent.ID].Rank, "the parent keeps its rank")
	s.Nil(byID[parent.ID].Stack)
	s.Equal(secretText, byID[child.ID].Text)
	s.Require().NotNil(byID[child.ID].Stack)
	s.Equal(parent.ID, *byID[child.ID].Stack)
}
