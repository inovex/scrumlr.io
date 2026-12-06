package notes

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
)

// The notes database stores a note text depending on the mode of the cipher:
//   - on: only as ciphertext (text NULL, text_enc sealed for the board and the note id),
//   - off and decrypt: only as plaintext (text set, text_enc NULL).
//
// text_length is the number of characters in every mode. Reads open text_enc when it is set and use text otherwise;
// a failure to open is an error, never an empty text or a missing note.

// the text contains characters of more than one byte, so a byte count differs from the character count
const secretText = "Gehälter über Teamgrenzen offenlegen 🙈"

var secretTextLength = int64(utf8.RuneCountInString(secretText))

var allModes = []contentkeys.Mode{contentkeys.ModeOff, contentkeys.ModeDecrypt, contentkeys.ModeOn}

var plaintextModes = []contentkeys.Mode{contentkeys.ModeOff, contentkeys.ModeDecrypt}

var _ NoteTextCipher = (*contentkeys.Service)(nil)

type textFixture struct {
	store    *fakeStore
	cipher   *fakeCipher
	database NotesDatabase
	board    uuid.UUID
	column   uuid.UUID
	author   uuid.UUID
}

func newTextFixture(t *testing.T, mode contentkeys.Mode) *textFixture {
	t.Helper()
	store := newFakeStore(t)
	cipher := newFakeCipher(mode)
	return &textFixture{
		store:    store,
		cipher:   cipher,
		database: NewNotesDatabase(store.bunDB(), cipher),
		board:    uuid.New(),
		column:   uuid.New(),
		author:   uuid.New(),
	}
}

// plaintextNote stores a note with a plaintext text, as written in the modes off and decrypt or before encryption.
func (f *textFixture) plaintextNote(text string) storedNote {
	length := int64(utf8.RuneCountInString(text))
	return f.store.put(storedNote{ID: uuid.New(), Author: f.author, Board: f.board, Column: f.column, Text: &text, TextLength: &length})
}

// encryptedNote stores a note whose text is sealed for its board and id, as written in mode on.
func (f *textFixture) encryptedNote(text string) storedNote {
	id := uuid.New()
	length := int64(utf8.RuneCountInString(text))
	return f.store.put(storedNote{
		ID: id, Author: f.author, Board: f.board, Column: f.column,
		TextEnc: sealedValue(contentcrypto.FieldNoteText, f.board, id, text), TextLength: &length,
	})
}

func (f *textFixture) create(text string) (DatabaseNote, error) {
	return f.database.CreateNote(context.Background(), DatabaseNoteInsert{Author: f.author, Board: f.board, Column: f.column, Text: text})
}

func (f *textFixture) importNote(text string) (DatabaseNote, error) {
	return f.database.ImportNote(context.Background(), DatabaseNoteImport{
		Author: f.author, Board: f.board, Text: text, Position: &NoteUpdatePosition{Column: f.column},
	})
}

func (f *textFixture) updateText(id uuid.UUID, text string) (DatabaseNote, error) {
	f.store.target = id
	return f.database.UpdateNote(context.Background(), f.author, DatabaseNoteUpdate{ID: id, Board: f.board, Text: &text, Edited: true})
}

func (f *textFixture) requireCiphertextFor(t *testing.T, id uuid.UUID, text string) {
	t.Helper()
	stored, ok := f.store.get(id)
	require.True(t, ok, "the note is stored")
	assert.Nil(t, stored.Text, "no plaintext is stored")
	assert.Equal(t, sealedValue(contentcrypto.FieldNoteText, f.board, id, text), stored.TextEnc,
		"the text is sealed for the board and the id of the note")
	if assert.NotNil(t, stored.TextLength, "text_length is stored") {
		assert.Equal(t, int64(utf8.RuneCountInString(text)), *stored.TextLength, "text_length counts characters")
	}
}

func (f *textFixture) requirePlaintextFor(t *testing.T, id uuid.UUID, text string) {
	t.Helper()
	stored, ok := f.store.get(id)
	require.True(t, ok, "the note is stored")
	if assert.NotNil(t, stored.Text, "the plaintext is stored") {
		assert.Equal(t, text, *stored.Text)
	}
	assert.Nil(t, stored.TextEnc, "no ciphertext is stored")
	if assert.NotNil(t, stored.TextLength, "text_length is stored") {
		assert.Equal(t, int64(utf8.RuneCountInString(text)), *stored.TextLength, "text_length counts characters")
	}
}

// Writing

func TestCreateNote_InModeOnStoresOnlyCiphertextSealedWithTheIdOfTheNewNote(t *testing.T) {
	f := newTextFixture(t, contentkeys.ModeOn)

	note, err := f.create(secretText)

	require.NoError(t, err)
	assert.NotEqual(t, uuid.UUID{}, note.ID)
	assert.Equal(t, secretText, note.Text, "the caller gets the plaintext")
	f.requireCiphertextFor(t, note.ID, secretText)
	seals := f.cipher.sealCalls()
	require.Len(t, seals, 1)
	assert.Equal(t, sealCall{Field: contentcrypto.FieldNoteText, Board: f.board, Record: note.ID, Plaintext: secretText}, seals[0])
	requireNoPlaintextIn(t, f.store.recorded(), secretText)
}

func TestCreateNote_GeneratesTheIdOfTheNoteBeforeStoringIt(t *testing.T) {
	for _, mode := range allModes {
		t.Run(string(mode), func(t *testing.T) {
			f := newTextFixture(t, mode)

			note, err := f.create(secretText)

			require.NoError(t, err)
			statements := f.store.recorded()
			require.NotEmpty(t, statements)
			assert.Contains(t, strings.Join(statements, "\n"), note.ID.String(), "the insert names the id of the note instead of the column default")
		})
	}
}

func TestCreateNote_InModesOffAndDecryptStoresPlaintextWithItsLength(t *testing.T) {
	for _, mode := range plaintextModes {
		t.Run(string(mode), func(t *testing.T) {
			store := newFakeStore(t)
			cipher := NewMockNoteTextCipher(t)
			cipher.EXPECT().Mode().Return(mode).Maybe()
			f := &textFixture{store: store, database: NewNotesDatabase(store.bunDB(), cipher), board: uuid.New(), column: uuid.New(), author: uuid.New()}

			note, err := f.create(secretText)

			require.NoError(t, err)
			assert.Equal(t, secretText, note.Text)
			f.requirePlaintextFor(t, note.ID, secretText)
			cipher.AssertNotCalled(t, "Seal", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func TestCreateNote_FailsWithoutStoringWhenSealingFails(t *testing.T) {
	store := newFakeStore(t)
	cipher := NewMockNoteTextCipher(t)
	cipher.EXPECT().Mode().Return(contentkeys.ModeOn).Maybe()
	sealErr := errors.New("key service unavailable")
	cipher.EXPECT().Seal(mock.Anything, contentcrypto.FieldNoteText, mock.Anything, mock.Anything, secretText).Return(nil, sealErr)
	database := NewNotesDatabase(store.bunDB(), cipher)

	_, err := database.CreateNote(context.Background(), DatabaseNoteInsert{Author: uuid.New(), Board: uuid.New(), Column: uuid.New(), Text: secretText})

	require.ErrorIs(t, err, sealErr)
	assert.Empty(t, store.all(), "nothing is stored")
	for _, statement := range store.recorded() {
		assert.NotContains(t, statement, secretText)
	}
}

func TestImportNote_StoresTheTextLikeCreateInEveryMode(t *testing.T) {
	for _, mode := range allModes {
		t.Run(string(mode), func(t *testing.T) {
			f := newTextFixture(t, mode)

			note, err := f.importNote(secretText)

			require.NoError(t, err)
			assert.Equal(t, secretText, note.Text)
			assert.Contains(t, strings.Join(f.store.recorded(), "\n"), note.ID.String(), "the id is generated before the insert")
			if mode == contentkeys.ModeOn {
				f.requireCiphertextFor(t, note.ID, secretText)
				requireNoPlaintextIn(t, f.store.recorded(), secretText)
			} else {
				f.requirePlaintextFor(t, note.ID, secretText)
				assert.Empty(t, f.cipher.sealCalls())
			}
		})
	}
}

func TestImportNote_SealsEveryCopyForTheTargetBoardWithANewId(t *testing.T) {
	f := newTextFixture(t, contentkeys.ModeOn)

	first, err := f.importNote(secretText)
	require.NoError(t, err)
	second, err := f.importNote(secretText)
	require.NoError(t, err)

	assert.NotEqual(t, first.ID, second.ID)
	seals := f.cipher.sealCalls()
	require.Len(t, seals, 2, "every copy is sealed on its own")
	assert.Equal(t, []sealCall{
		{Field: contentcrypto.FieldNoteText, Board: f.board, Record: first.ID, Plaintext: secretText},
		{Field: contentcrypto.FieldNoteText, Board: f.board, Record: second.ID, Plaintext: secretText},
	}, seals)
	storedFirst, _ := f.store.get(first.ID)
	storedSecond, _ := f.store.get(second.ID)
	assert.NotEqual(t, storedFirst.TextEnc, storedSecond.TextEnc, "no ciphertext is shared between notes")
}

func TestWritingNoteTexts_ChecksTheLengthInCharactersBeforeSealing(t *testing.T) {
	longest := strings.Repeat("ü", 2048)
	tooLong := strings.Repeat("ü", 2049)
	writes := map[string]func(f *textFixture, text string) (DatabaseNote, error){
		"create": (*textFixture).create,
		"import": (*textFixture).importNote,
	}
	for _, mode := range allModes {
		for name, write := range writes {
			t.Run(string(mode)+" "+name+" accepts 2048 characters of two bytes each", func(t *testing.T) {
				f := newTextFixture(t, mode)

				note, err := write(f, longest)

				require.NoError(t, err)
				stored, _ := f.store.get(note.ID)
				if assert.NotNil(t, stored.TextLength) {
					assert.Equal(t, int64(2048), *stored.TextLength)
				}
			})
			for textName, text := range map[string]string{"empty": "", "2049 characters": tooLong} {
				t.Run(string(mode)+" "+name+" rejects "+textName, func(t *testing.T) {
					f := newTextFixture(t, mode)

					_, err := write(f, text)

					require.Error(t, err)
					assert.Empty(t, f.cipher.sealCalls(), "the text is not sealed")
					assert.Empty(t, f.store.all(), "nothing is stored")
				})
			}
		}
	}
}

func TestUpdateNote_TextInModeOnReplacesAPlaintextWithCiphertext(t *testing.T) {
	f := newTextFixture(t, contentkeys.ModeOn)
	existing := f.plaintextNote("old plaintext")

	note, err := f.updateText(existing.ID, secretText)

	require.NoError(t, err)
	assert.Equal(t, secretText, note.Text)
	f.requireCiphertextFor(t, existing.ID, secretText)
	requireNoPlaintextIn(t, f.store.recorded(), secretText)
	seals := f.cipher.sealCalls()
	require.Len(t, seals, 1)
	assert.Equal(t, sealCall{Field: contentcrypto.FieldNoteText, Board: f.board, Record: existing.ID, Plaintext: secretText}, seals[0])
}

func TestUpdateNote_TextInModeOnReplacesTheCiphertext(t *testing.T) {
	f := newTextFixture(t, contentkeys.ModeOn)
	existing := f.encryptedNote("old secret")

	note, err := f.updateText(existing.ID, secretText)

	require.NoError(t, err)
	assert.Equal(t, secretText, note.Text)
	f.requireCiphertextFor(t, existing.ID, secretText)
}

func TestUpdateNote_TextInModesOffAndDecryptStoresPlaintextAndDropsTheCiphertext(t *testing.T) {
	for _, mode := range plaintextModes {
		t.Run(string(mode), func(t *testing.T) {
			f := newTextFixture(t, mode)
			existing := f.plaintextNote("old plaintext")
			if mode == contentkeys.ModeDecrypt {
				existing = f.encryptedNote("old secret")
			}

			note, err := f.updateText(existing.ID, secretText)

			require.NoError(t, err)
			assert.Equal(t, secretText, note.Text)
			f.requirePlaintextFor(t, existing.ID, secretText)
			assert.Empty(t, f.cipher.sealCalls())
		})
	}
}

func TestUpdateNote_TextTogetherWithThePositionInModeOnStoresOnlyCiphertext(t *testing.T) {
	f := newTextFixture(t, contentkeys.ModeOn)
	existing := f.encryptedNote("old secret")
	f.store.target = existing.ID
	text := secretText

	note, err := f.database.UpdateNote(context.Background(), f.author, DatabaseNoteUpdate{
		ID: existing.ID, Board: f.board, Text: &text, Edited: true,
		Position: &NoteUpdatePosition{Column: f.column, Rank: 0},
	})

	require.NoError(t, err)
	assert.Equal(t, secretText, note.Text)
	f.requireCiphertextFor(t, existing.ID, secretText)
	requireNoPlaintextIn(t, f.store.recorded(), secretText)
}

func TestUpdateNote_MovingAnEncryptedNoteReturnsItsPlaintextWithoutSealing(t *testing.T) {
	f := newTextFixture(t, contentkeys.ModeOn)
	existing := f.encryptedNote(secretText)
	f.store.target = existing.ID

	note, err := f.database.UpdateNote(context.Background(), f.author, DatabaseNoteUpdate{
		ID: existing.ID, Board: f.board, Position: &NoteUpdatePosition{Column: f.column, Rank: 1},
	})

	require.NoError(t, err)
	assert.Equal(t, secretText, note.Text)
	assert.Empty(t, f.cipher.sealCalls(), "a move does not seal the text again")
	stored, _ := f.store.get(existing.ID)
	assert.Equal(t, existing.TextEnc, stored.TextEnc)
}

func TestUpdateNote_RejectsTooLongTextsBeforeSealing(t *testing.T) {
	for _, mode := range allModes {
		t.Run(string(mode), func(t *testing.T) {
			f := newTextFixture(t, mode)
			existing := f.plaintextNote("old plaintext")

			_, err := f.updateText(existing.ID, strings.Repeat("a", 2049))

			require.Error(t, err)
			assert.Empty(t, f.cipher.sealCalls())
			stored, _ := f.store.get(existing.ID)
			assert.Equal(t, existing, stored, "the note is unchanged")
		})
	}
}

// Reading

// noteReads are all reads of the notes database that return notes; they answer with the notes of the store.
var noteReads = map[string]func(f *textFixture, ids []uuid.UUID) ([]DatabaseNote, error){
	"Get": func(f *textFixture, ids []uuid.UUID) ([]DatabaseNote, error) {
		var notes []DatabaseNote
		for _, id := range ids {
			f.store.selected = []uuid.UUID{id}
			note, err := f.database.Get(context.Background(), id)
			if err != nil {
				return nil, err
			}
			notes = append(notes, note)
		}
		return notes, nil
	},
	"GetAll": func(f *textFixture, ids []uuid.UUID) ([]DatabaseNote, error) {
		f.store.selected = ids
		return f.database.GetAll(context.Background(), f.board)
	},
	"GetAll of columns": func(f *textFixture, ids []uuid.UUID) ([]DatabaseNote, error) {
		f.store.selected = ids
		return f.database.GetAll(context.Background(), f.board, f.column)
	},
	"GetChildNotes": func(f *textFixture, ids []uuid.UUID) ([]DatabaseNote, error) {
		f.store.selected = ids
		return f.database.GetChildNotes(context.Background(), uuid.New())
	},
	"GetStack": func(f *textFixture, ids []uuid.UUID) ([]DatabaseNote, error) {
		f.store.selected = ids
		return f.database.GetStack(context.Background(), ids[0])
	},
	"GetByUserAndBoard": func(f *textFixture, ids []uuid.UUID) ([]DatabaseNote, error) {
		f.store.selected = ids
		return f.database.GetByUserAndBoard(context.Background(), f.author, f.board)
	},
}

func TestReadingNotes_OpensCiphertextAndReadsPlaintextInTheModesOnAndDecrypt(t *testing.T) {
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOn, contentkeys.ModeDecrypt} {
		for name, read := range noteReads {
			t.Run(string(mode)+" "+name, func(t *testing.T) {
				f := newTextFixture(t, mode)
				encrypted := f.encryptedNote(secretText)
				plaintext := f.plaintextNote("written before the encryption")

				notes, err := read(f, []uuid.UUID{encrypted.ID, plaintext.ID})

				require.NoError(t, err)
				require.Len(t, notes, 2)
				assert.Equal(t, encrypted.ID, notes[0].ID)
				assert.Equal(t, secretText, notes[0].Text)
				assert.Equal(t, plaintext.ID, notes[1].ID)
				assert.Equal(t, "written before the encryption", notes[1].Text)
				assert.Empty(t, f.cipher.sealCalls(), "reading never writes")
			})
		}
	}
}

func TestReadingNotes_InModeOffReadsPlaintextWithoutTheCipher(t *testing.T) {
	for name, read := range noteReads {
		t.Run(name, func(t *testing.T) {
			store := newFakeStore(t)
			cipher := NewMockNoteTextCipher(t)
			cipher.EXPECT().Mode().Return(contentkeys.ModeOff).Maybe()
			f := &textFixture{store: store, database: NewNotesDatabase(store.bunDB(), cipher), board: uuid.New(), column: uuid.New(), author: uuid.New()}
			note := f.plaintextNote(secretText)

			notes, err := read(f, []uuid.UUID{note.ID})

			require.NoError(t, err)
			require.Len(t, notes, 1)
			assert.Equal(t, secretText, notes[0].Text)
			cipher.AssertNotCalled(t, "Open", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func TestReadingNotes_FailsWhenACiphertextCannotBeOpened(t *testing.T) {
	failures := map[string]func(f *textFixture) storedNote{
		"the key service cannot open it": func(f *textFixture) storedNote {
			note := f.encryptedNote(secretText)
			f.cipher.failOpen[note.ID] = true
			return note
		},
		"it was sealed for another note": func(f *textFixture) storedNote {
			other := uuid.New()
			length := int64(1)
			return f.store.put(storedNote{
				ID: uuid.New(), Author: f.author, Board: f.board, Column: f.column, TextLength: &length,
				TextEnc: sealedValue(contentcrypto.FieldNoteText, f.board, other, "x"),
			})
		},
		"it was sealed for another board": func(f *textFixture) storedNote {
			id := uuid.New()
			length := int64(1)
			return f.store.put(storedNote{
				ID: id, Author: f.author, Board: f.board, Column: f.column, TextLength: &length,
				TextEnc: sealedValue(contentcrypto.FieldNoteText, uuid.New(), id, "x"),
			})
		},
	}
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOn, contentkeys.ModeDecrypt} {
		for failure, broken := range failures {
			for name, read := range noteReads {
				t.Run(string(mode)+" "+failure+" "+name, func(t *testing.T) {
					f := newTextFixture(t, mode)
					readable := f.plaintextNote("still readable")
					note := broken(f)

					notes, err := read(f, []uuid.UUID{note.ID, readable.ID})

					require.Error(t, err, "the note is neither returned with an empty text nor left out")
					assert.Empty(t, notes)
				})
			}
		}
	}
}

func TestReadingNotes_InModeOffFailsForCiphertext(t *testing.T) {
	for name, read := range noteReads {
		t.Run(name, func(t *testing.T) {
			f := newTextFixture(t, contentkeys.ModeOff)
			note := f.encryptedNote(secretText)

			notes, err := read(f, []uuid.UUID{note.ID})

			require.Error(t, err)
			assert.Empty(t, notes)
		})
	}
}

func TestReadingNotes_PassesOnTheErrorOfTheCipher(t *testing.T) {
	f := newTextFixture(t, contentkeys.ModeOn)
	note := f.encryptedNote(secretText)
	f.cipher.failOpen[note.ID] = true
	f.store.selected = []uuid.UUID{note.ID}

	_, err := f.database.Get(context.Background(), note.ID)

	assert.ErrorIs(t, err, errFakeOpen)
}

// Deleting

func TestDeleteNote_DeletesAnEncryptedNote(t *testing.T) {
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOn, contentkeys.ModeDecrypt} {
		for _, deleteStack := range []bool{false, true} {
			t.Run(string(mode), func(t *testing.T) {
				f := newTextFixture(t, mode)
				note := f.encryptedNote(secretText)
				f.store.target = note.ID

				err := f.database.DeleteNote(context.Background(), f.author, f.board, note.ID, deleteStack)

				require.NoError(t, err, "the returned row of the deleted note is read like every other note")
				_, stillStored := f.store.get(note.ID)
				assert.False(t, stillStored)
			})
		}
	}
}

func TestReadingNotes_FailsForANoteWithoutText(t *testing.T) {
	for _, mode := range allModes {
		for name, read := range noteReads {
			t.Run(string(mode)+" "+name, func(t *testing.T) {
				f := newTextFixture(t, mode)
				length := int64(3)
				note := f.store.put(storedNote{ID: uuid.New(), Author: f.author, Board: f.board, Column: f.column, TextLength: &length})

				notes, err := read(f, []uuid.UUID{note.ID})

				require.Error(t, err, "neither text nor text_enc is set: the note is not returned with an empty text")
				assert.Empty(t, notes)
			})
		}
	}
}

// Configuration

func TestNewNotesDatabase_RefusesAMissingCipher(t *testing.T) {
	store := newFakeStore(t)

	assert.Panics(t, func() { NewNotesDatabase(store.bunDB(), nil) }, "without a cipher the mode is unknown; it must not fall back to plaintext")
}

func TestPlaintextCipher_StoresAndReadsPlaintextLikeModeOff(t *testing.T) {
	store := newFakeStore(t)
	database := NewNotesDatabase(store.bunDB(), PlaintextCipher{})
	board := uuid.New()

	note, err := database.CreateNote(context.Background(), DatabaseNoteInsert{Author: uuid.New(), Board: board, Column: uuid.New(), Text: secretText})

	require.NoError(t, err)
	stored, _ := store.get(note.ID)
	if assert.NotNil(t, stored.Text) {
		assert.Equal(t, secretText, *stored.Text)
	}
	assert.Nil(t, stored.TextEnc)
	assert.Equal(t, contentkeys.ModeOff, PlaintextCipher{}.Mode())
	_, err = PlaintextCipher{}.Seal(context.Background(), contentcrypto.FieldNoteText, board, note.ID, secretText)
	assert.ErrorIs(t, err, contentkeys.ErrNotWriting)
	_, err = PlaintextCipher{}.Open(context.Background(), contentcrypto.FieldNoteText, board, note.ID, []byte("sealed"))
	assert.ErrorIs(t, err, contentkeys.ErrEncryptionOff)
}
