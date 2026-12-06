package notes

// Places in the server that read or write the text of notes, and how they reach it:
//
//   - notes/database.go: the only place with SQL on notes.text, notes.text_enc and notes.text_length. Create,
//     Import, Get, GetAll, GetChildNotes, GetStack, GetByUserAndBoard, UpdateNote (text alone, with position, with
//     stack) and DeleteNote (RETURNING) seal and open the text there.
//   - notes/service.go, notes/api (dto.go): plaintext only, through NotesDatabase.
//   - boards/service.go: board import (notes.NotesService.Import with a new note per imported note), export as JSON
//     and CSV and the board overview, FullBoard and the notes sync after a board change (notes.NotesService.GetAll).
//     The server has no board duplication and no template from a board; a copy always goes through Import and is
//     sealed for the target board with a new note id.
//   - sessions/service.go: the notes sync after a session change (GetAll).
//   - columns/service.go, users/service.go (DeleteUserNotesFromBoard), votings and api/votings.go (note texts of
//     voting results), events/events.go, dataprotection/notifier.go: through notes.NotesService only.
//   - dataprotection/database.go: raw SQL on notes for counts, stacks, shared notes and the deletion of the notes of
//     a user; it never selects or writes the text. Board deletions (boards/service.go Delete, dataprotection
//     DeleteBoard and DeleteUser) forget the board key after the commit.
//   - adminlookup/database.go, reactions/database.go, columns/database.go, common/database.go: notes only in
//     counts, joins on ids and the column of the shared note.
//   - feedback: no note texts (its "text" is the feedback text). Analytics: the trigger of deleted boards
//     (migration 35) averages COALESCE(LENGTH(text), text_length).
//   - contentkeys/database.go: only checks whether text_enc is set anywhere.
//   - cmd/boards (CLI): deletes boards in its own process without a key cache.
//   - test helpers: initialize/testDbTemplates/insertHelper.go (InsertNote writes a plaintext note) and the
//     migration tests.
//
// TestNoteTextIsOnlyAccessedInTheNotesPackage keeps it that way: it fails when SQL outside of this package names
// the text column of notes, except for the documented places below.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// noteTextAccessAllowlist names the files outside of notes/ that may name the text of notes, with the reason.
// Paths are relative to server/src.
var noteTextAccessAllowlist = map[string]string{
	// writes plaintext notes for database tests, like an instance in mode off
	"initialize/testDbTemplates/insertHelper.go": "test helper",
	// the field name "notes.text" is part of the associated data of a sealed note text, not SQL
	"contentcrypto/seal.go": "field name of sealed values",
}

// skippedNoteTextPaths are not checked at all: tests, migrations and generated API documentation.
var skippedNoteTextPaths = []string{
	"notes/",
	"initialize/migrations/",
	"swagger/",
}

var (
	// a qualified text column of notes: notes.text, note.text, n.text, "note"."text" (not text_enc or text_length)
	qualifiedNoteText = regexp.MustCompile(`(?i)\b"?(notes|note|n)"?\."?text\b"?(?:[^_]|$)`)
	// a statement on the notes table
	notesTable = regexp.MustCompile(`(?i)\b(from|into|update|join|table)\s+"?notes"?\b|table:notes`)
	// the text column by itself (not text_enc, text_length or a cast to text)
	bareText = regexp.MustCompile(`(?i)(?:^|[^:\w.])"?text"?(?:[^\w]|$)`)
)

// noteTextAccess reports whether a string literal of Go code names the text column of notes.
func noteTextAccess(literal string) bool {
	if qualifiedNoteText.MatchString(literal) {
		return true
	}
	return notesTable.MatchString(literal) && bareText.MatchString(literal)
}

func TestNoteTextAccessDetector(t *testing.T) {
	tests := map[string]bool{
		`SELECT n.text FROM notes n`:                                       true,
		`select "note"."text" from "notes" as "note"`:                      true,
		`update notes set text = ? where id = ?`:                           true,
		`INSERT INTO notes ("id", "board", "text") VALUES (?, ?, ?)`:       true,
		`select notes.text from votes join notes on notes.id = votes.note`: true,
		`bun:"table:notes,alias:note" text`:                                true,
		`select count(*) from notes where author = ?`:                      false,
		`select id from notes where text_enc is not null`:                  false,
		`update notes set text_length = 3`:                                 false,
		`select n.text_enc from notes n`:                                   false,
		`select name::text from boards`:                                    false,
		`"text": "Scrumlr hat neues Feedback erhalten!"`:                   false,
		`delete from notes where author = ?`:                               false,
	}
	for literal, expected := range tests {
		t.Run(literal, func(t *testing.T) {
			assert.Equal(t, expected, noteTextAccess(literal))
		})
	}
}

func TestNoteTextIsOnlyAccessedInTheNotesPackage(t *testing.T) {
	root, err := filepath.Abs("..")
	require.NoError(t, err)

	var found []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if entry.IsDir() {
			for _, skipped := range skippedNoteTextPaths {
				if relative+"/" == skipped {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !strings.HasSuffix(relative, ".go") || strings.HasSuffix(relative, "_test.go") {
			return nil
		}
		if _, allowed := noteTextAccessAllowlist[relative]; allowed {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, source, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(literal.Value)
			if err != nil {
				value = literal.Value
			}
			if noteTextAccess(value) {
				found = append(found, relative+": "+strings.Join(strings.Fields(value), " "))
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)

	sort.Strings(found)
	assert.Empty(t, found, "only the notes package may read or write notes.text; go through notes.NotesService, "+
		"which seals and opens the text, or add the place with its reason to noteTextAccessAllowlist")
}
