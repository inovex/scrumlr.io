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
// TestNoteTextIsOnlyAccessedInTheNotesPackage keeps it that way. Outside of this package it fails for
//   - SQL in string literals that names the text column of notes (qualified with any alias, by itself in a statement
//     on notes or public.notes) or selects or returns all columns of notes,
//   - bun query chains on the table notes (Table, TableExpr, ModelTableExpr or Model of a notes model) that name the
//     text column or all columns,
//   - structs mapped to the table notes with columns (a model with only bun.BaseModel names the table, no column),
//   - the use of the exported note types of this package that carry the text (DatabaseNote and friends),
// except for the documented places in noteTextAccessAllowlist.

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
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

// noteTextTypes are the exported types of this package that carry the text of a note as it is stored.
var noteTextTypes = map[string]bool{
	"DatabaseNote":       true,
	"DatabaseNoteInsert": true,
	"DatabaseNoteImport": true,
	"DatabaseNoteUpdate": true,
}

const notesImportPath = "scrumlr.io/server/notes"

var (
	// a qualified text column of notes: notes.text, note.text, n.text, "note"."text" (not text_enc or text_length)
	qualifiedNoteText = regexp.MustCompile(`(?i)\b"?(notes|note|n)"?\."?text\b"?(?:[^_]|$)`)
	// a statement on the notes table, also in the schema public
	notesTable = regexp.MustCompile(`(?i)\b(from|into|update|join|table)\s+(?:"?public"?\.)?"?notes"?(?:[^\w.]|$)|table:notes\b`)
	// the text column by itself (not text_enc, text_length or a cast to text)
	bareText = regexp.MustCompile(`(?i)(?:^|[^:\w.])"?text"?(?:[^\w]|$)`)
	// the text column with any alias: nt.text, "x"."text"
	aliasedText = regexp.MustCompile(`(?i)\w"?\."?text"?(?:[^\w]|$)`)
	// all columns of notes: select * from notes, select n.* from notes n
	allNoteColumns = regexp.MustCompile(`(?i)\bselect\s+(?:distinct\s+)?(?:"?\w+"?\.)?\*\s+from\s+(?:"?public"?\.)?"?notes"?(?:[^\w.]|$)`)
	// a statement that changes notes and returns all columns
	returningAllOfNotes = regexp.MustCompile(`(?is)\b(?:update|into|from)\s+(?:"?public"?\.)?"?notes"?(?:[^\w.]|$).*\breturning\s+(?:"?\w+"?\.)?\*`)
	// the table notes as the argument of Table, TableExpr or ModelTableExpr: notes, public.notes, notes AS n
	notesTableArgument = regexp.MustCompile(`(?i)^\s*(?:"?public"?\.)?"?notes"?(?:\s+(?:as\s+)?"?\w+"?)?\s*$`)
)

// noteTextAccess reports whether a string literal of Go code names the text column of notes.
func noteTextAccess(literal string) bool {
	if qualifiedNoteText.MatchString(literal) || allNoteColumns.MatchString(literal) || returningAllOfNotes.MatchString(literal) {
		return true
	}
	return notesTable.MatchString(literal) && (bareText.MatchString(literal) || aliasedText.MatchString(literal))
}

// namesTextOrAllColumns reports whether an argument of a query on notes names the text column or all columns.
func namesTextOrAllColumns(argument string) bool {
	trimmed := strings.TrimSpace(argument)
	if trimmed == "*" || strings.HasSuffix(trimmed, ".*") {
		return true
	}
	return bareText.MatchString(argument) || aliasedText.MatchString(argument)
}

// stringArguments returns the string literals among the arguments of a call.
func stringArguments(call *ast.CallExpr) []string {
	var values []string
	for _, argument := range call.Args {
		literal, ok := argument.(*ast.BasicLit)
		if !ok || literal.Kind != token.STRING {
			continue
		}
		value, err := strconv.Unquote(literal.Value)
		if err != nil {
			value = literal.Value
		}
		values = append(values, value)
	}
	return values
}

// mentionsNotesModel reports whether an expression names a struct mapped to the table notes, like
// (*common.DatabaseNote)(nil) or &note.
func mentionsNotesModel(expression ast.Expr, notesModels map[string]bool) bool {
	found := false
	ast.Inspect(expression, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.Ident:
			found = found || notesModels[n.Name]
		case *ast.SelectorExpr:
			found = found || notesModels[n.Sel.Name]
		}
		return !found
	})
	return found
}

// notesTableTag reports whether a struct tag maps the struct to the table notes.
func notesTableTag(tag *ast.BasicLit) bool {
	if tag == nil {
		return false
	}
	value, err := strconv.Unquote(tag.Value)
	if err != nil {
		return false
	}
	for _, option := range strings.Split(reflect.StructTag(value).Get("bun"), ",") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(option), "table:"); ok {
			return strings.Trim(name, `"`) == "notes" || strings.Trim(name, `"`) == "public.notes"
		}
	}
	return false
}

// notesModelsIn returns the names of the struct types of a file that are mapped to the table notes.
func notesModelsIn(file *ast.File) map[string]bool {
	models := map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		spec, ok := node.(*ast.TypeSpec)
		if !ok {
			return true
		}
		if structType, ok := spec.Type.(*ast.StructType); ok {
			for _, field := range structType.Fields.List {
				if notesTableTag(field.Tag) {
					models[spec.Name.Name] = true
				}
			}
		}
		return true
	})
	return models
}

// noteTextAccessIn returns the places of a Go source file that read or write the text of notes. notesModels are
// the names of all structs mapped to the table notes in the server.
func noteTextAccessIn(source string, notesModels map[string]bool) ([]string, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "source.go", source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}

	notesPackage := ""
	for _, spec := range file.Imports {
		if path, _ := strconv.Unquote(spec.Path.Value); path == notesImportPath {
			notesPackage = "notes"
			if spec.Name != nil {
				notesPackage = spec.Name.Name
			}
		}
	}

	var found []string
	inChain := map[*ast.CallExpr]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.BasicLit:
			if n.Kind != token.STRING {
				return true
			}
			value, err := strconv.Unquote(n.Value)
			if err != nil {
				value = n.Value
			}
			if noteTextAccess(value) {
				found = append(found, "SQL "+strings.Join(strings.Fields(value), " "))
			}
		case *ast.TypeSpec:
			structType, ok := n.Type.(*ast.StructType)
			if !ok {
				return true
			}
			mapped, columns := false, 0
			for _, field := range structType.Fields.List {
				if notesTableTag(field.Tag) {
					mapped = true
					continue
				}
				columns++
			}
			if mapped && columns > 0 {
				found = append(found, "struct "+n.Name.Name+" with columns of the table notes")
			}
		case *ast.SelectorExpr:
			if ident, ok := n.X.(*ast.Ident); ok && notesPackage != "" && ident.Name == notesPackage && noteTextTypes[n.Sel.Name] {
				found = append(found, "type "+notesPackage+"."+n.Sel.Name)
			}
		case *ast.CallExpr:
			if inChain[n] {
				return true
			}
			onNotes, text := false, ""
			for call := n; call != nil; {
				inChain[call] = true
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					break
				}
				arguments := stringArguments(call)
				switch selector.Sel.Name {
				case "Table", "TableExpr", "ModelTableExpr":
					for _, argument := range arguments {
						onNotes = onNotes || notesTableArgument.MatchString(argument)
					}
				case "Model":
					for _, argument := range call.Args {
						onNotes = onNotes || mentionsNotesModel(argument, notesModels)
					}
				}
				switch selector.Sel.Name {
				case "Table", "TableExpr", "ModelTableExpr", "Model", "Where", "WhereOr", "With":
				default:
					for _, argument := range arguments {
						if namesTextOrAllColumns(argument) {
							text = selector.Sel.Name + "(" + strconv.Quote(argument) + ")"
						}
					}
				}
				call, _ = selector.X.(*ast.CallExpr)
			}
			if onNotes && text != "" {
				found = append(found, "query on notes with "+text)
			}
		}
		return true
	})
	return found, nil
}

func TestNoteTextAccessDetector(t *testing.T) {
	tests := map[string]bool{
		`SELECT n.text FROM notes n`:                                                               true,
		`select "note"."text" from "notes" as "note"`:                                              true,
		`update notes set text = ? where id = ?`:                                                   true,
		`INSERT INTO notes ("id", "board", "text") VALUES (?, ?, ?)`:                               true,
		`select notes.text from votes join notes on notes.id = votes.note`:                         true,
		`bun:"table:notes,alias:note" text`:                                                        true,
		`select nt.text from notes nt`:                                                             true,
		`select x.text from notes as x`:                                                            true,
		`SELECT text FROM public.notes`:                                                            true,
		`select * from notes`:                                                                      true,
		`select n.* from notes n where board = ?`:                                                  true,
		`update notes set rank = 0 where id = ? returning *`:                                       true,
		`select count(*) from notes where author = ?`:                                              false,
		`select id from notes where text_enc is not null`:                                          false,
		`update notes set text_length = 3`:                                                         false,
		`select n.text_enc from notes n`:                                                           false,
		`select name::text from boards`:                                                            false,
		`"text": "Scrumlr hat neues Feedback erhalten!"`:                                           false,
		`delete from notes where author = ?`:                                                       false,
		`(SELECT COUNT(*) FROM notes AS n INNER JOIN (SELECT * FROM votes) as v ON n.id = v.note)`: false,
	}
	for literal, expected := range tests {
		t.Run(literal, func(t *testing.T) {
			assert.Equal(t, expected, noteTextAccess(literal))
		})
	}
}

func TestNoteTextAccessDetector_FindsGoConstructs(t *testing.T) {
	models := map[string]bool{"DatabaseNote": true}
	tests := map[string]struct {
		source string
		found  bool
	}{
		"Returning all columns of a query on the table notes": {`package p
func f() { db.NewUpdate().Table("notes").Set("rank = 0").Returning("*").Exec(ctx) }`, true},
		"Returning all columns of a query on a notes model": {`package p
func f() { db.NewDelete().Model((*common.DatabaseNote)(nil)).Where("id = ?", id).Returning("*").Exec(ctx) }`, true},
		"the text column of the table notes": {`package p
func f() { db.NewSelect().Table("notes").Column("text").Scan(ctx, &texts) }`, true},
		"the text column of the table notes with an alias": {`package p
func f() { db.NewSelect().TableExpr("notes AS n").ColumnExpr("n.text").Scan(ctx, &texts) }`, true},
		"a struct mapped to the table notes with a text":                     {"package p\ntype row struct {\n\tbun.BaseModel `bun:\"table:notes\"`\n\tText string\n}", true},
		"a struct mapped to the table notes with an alias and other columns": {"package p\ntype row struct {\n\tbun.BaseModel `bun:\"table:notes,alias:n\"`\n\tID uuid.UUID\n}", true},
		"the note type of the notes package": {`package p
import "scrumlr.io/server/notes"
func f(n notes.DatabaseNote) {}`, true},
		"the note type of the notes package imported with another name": {`package p
import n "scrumlr.io/server/notes"
var x []n.DatabaseNoteUpdate`, true},
		"a model of the table notes without columns": {"package p\ntype DatabaseNote struct {\n\tbun.BaseModel `bun:\"table:notes,alias:note\"`\n}", false},
		"counting notes": {`package p
func f() { db.NewSelect().Model((*common.DatabaseNote)(nil)).ColumnExpr("count(*)").Where("board = ?", id).Scan(ctx, &n) }`, false},
		"the rank of notes": {`package p
func f() { db.NewUpdate().Model((*DatabaseNote)(nil)).Set("rank = rank-1").Where("id = ?", id).Exec(ctx) }`, false},
		"the text of another table": {`package p
func f() { db.NewSelect().Table("feedback").Column("text").Scan(ctx, &texts) }`, false},
		"the notes service": {`package p
import "scrumlr.io/server/notes"
func f(s notes.NotesService) { s.GetAll(ctx, board) }`, false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			found, err := noteTextAccessIn(test.source, models)
			require.NoError(t, err)
			if test.found {
				assert.NotEmpty(t, found)
			} else {
				assert.Empty(t, found)
			}
		})
	}
}

func TestNoteTextIsOnlyAccessedInTheNotesPackage(t *testing.T) {
	root, err := filepath.Abs("..")
	require.NoError(t, err)

	sources := map[string]string{}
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
		sources[relative] = string(source)
		return nil
	})
	require.NoError(t, err)

	// the models of the table notes anywhere in the server, so queries on them are recognized in every package
	notesModels := map[string]bool{}
	for relative, source := range sources {
		file, err := parser.ParseFile(token.NewFileSet(), relative, source, parser.SkipObjectResolution)
		require.NoError(t, err)
		for name := range notesModelsIn(file) {
			notesModels[name] = true
		}
	}
	for name := range noteTextTypes {
		notesModels[name] = true
	}

	var found []string
	for relative, source := range sources {
		places, err := noteTextAccessIn(source, notesModels)
		require.NoError(t, err)
		for _, place := range places {
			found = append(found, relative+": "+place)
		}
	}

	sort.Strings(found)
	assert.Empty(t, found, "only the notes package may read or write notes.text; go through notes.NotesService, "+
		"which seals and opens the text, or add the place with its reason to noteTextAccessAllowlist")
}
