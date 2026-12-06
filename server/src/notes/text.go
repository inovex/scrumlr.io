package notes

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"uuid"

	"github.com/uptrace/bun"

	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
)

// maxNoteTextLength is the most characters a note text may have, like the check on notes.text_length.
const maxNoteTextLength = 2048

// errNoteTextLength is returned for an empty note text or one with more than maxNoteTextLength characters.
var errNoteTextLength = fmt.Errorf("note text must have between 1 and %d characters", maxNoteTextLength)

// errNoText is returned for a stored note that has neither a plaintext nor a ciphertext.
var errNoText = errors.New("note has neither a text nor an encrypted text")

// errCiphertextWhileOff is returned when a note text is encrypted although content encryption is off.
var errCiphertextWhileOff = errors.New("note text is encrypted but content encryption is off")

// databaseNoteRow is a row of the notes table with the text as it is stored: as plaintext (Text) or as ciphertext
// (TextEnc), never both. It is only used inside this package; everything else sees DatabaseNote with the plaintext.
type databaseNoteRow struct {
	bun.BaseModel `bun:"table:notes,alias:note"`
	ID            uuid.UUID
	CreatedAt     time.Time
	Author        uuid.UUID
	Board         uuid.UUID
	Column        uuid.UUID
	Text          *string
	TextEnc       []byte
	TextLength    *int
	Stack         *uuid.UUID
	Rank          int
	Edited        bool
}

// databaseNoteWrite is a new row of the notes table. The id is generated in Go, so a text can be sealed for it.
type databaseNoteWrite struct {
	bun.BaseModel `bun:"table:notes,alias:note"`
	ID            uuid.UUID
	Author        uuid.UUID
	Board         uuid.UUID
	Column        uuid.UUID
	Text          *string
	TextEnc       []byte
	TextLength    int
	Stack         *uuid.UUID
	Rank          int
}

// storedText is a note text as it is written to the database.
type storedText struct {
	Text    *string
	TextEnc []byte
	Length  int
}

func (d *DB) mode() contentkeys.Mode {
	return d.cipher.Mode()
}

// storeText checks the length of a note text and returns how it is stored: sealed for the board and the note in
// mode on, as plaintext otherwise.
func (d *DB) storeText(ctx context.Context, board, note uuid.UUID, text string) (storedText, error) {
	length := utf8.RuneCountInString(text)
	if length < 1 || length > maxNoteTextLength {
		return storedText{}, errNoteTextLength
	}
	if d.mode() != contentkeys.ModeOn {
		return storedText{Text: &text, Length: length}, nil
	}
	sealed, err := d.cipher.Seal(ctx, contentcrypto.FieldNoteText, board, note, text)
	if err != nil {
		return storedText{}, fmt.Errorf("unable to encrypt note text: %w", err)
	}
	return storedText{TextEnc: sealed, Length: length}, nil
}

// readText returns the plaintext of a stored note: the opened ciphertext if there is one, the plaintext otherwise.
func (d *DB) readText(ctx context.Context, row databaseNoteRow) (string, error) {
	if row.TextEnc == nil {
		if row.Text == nil {
			return "", fmt.Errorf("note %s: %w", row.ID, errNoText)
		}
		return *row.Text, nil
	}
	if d.mode() == contentkeys.ModeOff {
		return "", fmt.Errorf("note %s: %w", row.ID, errCiphertextWhileOff)
	}
	text, err := d.cipher.Open(ctx, contentcrypto.FieldNoteText, row.Board, row.ID, row.TextEnc)
	if err != nil {
		return "", fmt.Errorf("unable to decrypt the text of note %s: %w", row.ID, err)
	}
	return text, nil
}

// toNote returns the note of a row with its plaintext.
func (d *DB) toNote(ctx context.Context, row databaseNoteRow) (DatabaseNote, error) {
	text, err := d.readText(ctx, row)
	if err != nil {
		return DatabaseNote{}, err
	}
	return row.note(text), nil
}

// toNotes returns the notes of rows with their plaintexts; one text that cannot be read fails all of them.
func (d *DB) toNotes(ctx context.Context, rows []databaseNoteRow) ([]DatabaseNote, error) {
	if rows == nil {
		return nil, nil
	}
	notes := make([]DatabaseNote, 0, len(rows))
	for _, row := range rows {
		note, err := d.toNote(ctx, row)
		if err != nil {
			return nil, err
		}
		notes = append(notes, note)
	}
	return notes, nil
}

func (row databaseNoteRow) note(text string) DatabaseNote {
	return DatabaseNote{
		ID:        row.ID,
		CreatedAt: row.CreatedAt,
		Author:    row.Author,
		Board:     row.Board,
		Column:    row.Column,
		Text:      text,
		Stack:     row.Stack,
		Rank:      row.Rank,
		Edited:    row.Edited,
	}
}
