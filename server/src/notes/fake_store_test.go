package notes

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"

	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
)

// This file holds the test doubles for the note text tests that run without a database:
//
//   - fakeCipher seals a text into an opaque value that is bound to field, board and note id like the real
//     cipher, so opening it with another board or note id fails.
//   - fakeStore is a tiny in-memory stand-in for the notes table behind a database/sql driver. bun formats all
//     values into the statement text, so the store reads the inserted and updated columns from the statements,
//     keeps the rows and answers RETURNING and SELECT with them. Every statement is recorded, so tests can check
//     that a plaintext never reaches the database. Transactions are accepted and ignored.

// noteColumns are the columns of the notes table after the migration for encrypted note texts.
var noteColumns = []string{"id", "created_at", "author", "board", "column", "text", "text_enc", "text_length", "stack", "rank", "edited"}

// storedNote is a row of the notes table as the database keeps it.
type storedNote struct {
	ID         uuid.UUID
	CreatedAt  time.Time
	Author     uuid.UUID
	Board      uuid.UUID
	Column     uuid.UUID
	Text       *string
	TextEnc    []byte
	TextLength *int64
	Stack      *uuid.UUID
	Rank       int64
	Edited     bool
}

func (n storedNote) value(column string) driver.Value {
	switch column {
	case "id":
		return n.ID.String()
	case "created_at":
		return n.CreatedAt
	case "author":
		return n.Author.String()
	case "board":
		return n.Board.String()
	case "column":
		return n.Column.String()
	case "text":
		if n.Text == nil {
			return nil
		}
		return *n.Text
	case "text_enc":
		if n.TextEnc == nil {
			return nil
		}
		return n.TextEnc
	case "text_length":
		if n.TextLength == nil {
			return nil
		}
		return *n.TextLength
	case "stack":
		if n.Stack == nil {
			return nil
		}
		return n.Stack.String()
	case "rank":
		return n.Rank
	case "edited":
		return n.Edited
	}
	return nil
}

type fakeStore struct {
	t  *testing.T
	mu sync.Mutex

	notes      map[uuid.UUID]*storedNote
	statements []string

	// selected are the notes every SELECT on notes answers with, in this order
	selected []uuid.UUID
	// target is the note an UPDATE or DELETE ... RETURNING changes and returns
	target uuid.UUID
}

func newFakeStore(t *testing.T) *fakeStore {
	return &fakeStore{t: t, notes: map[uuid.UUID]*storedNote{}}
}

// bunDB returns a bun database on top of the store.
func (s *fakeStore) bunDB() *bun.DB {
	db := bun.NewDB(sql.OpenDB(fakeConnector{store: s}), pgdialect.New())
	s.t.Cleanup(func() { _ = db.Close() })
	return db
}

// put stores a note as it would already be in the database.
func (s *fakeStore) put(note storedNote) storedNote {
	s.mu.Lock()
	defer s.mu.Unlock()
	if note.CreatedAt.IsZero() {
		note.CreatedAt = time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC)
	}
	stored := note
	s.notes[note.ID] = &stored
	return stored
}

func (s *fakeStore) get(id uuid.UUID) (storedNote, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	note, ok := s.notes[id]
	if !ok {
		return storedNote{}, false
	}
	return *note, true
}

func (s *fakeStore) all() []storedNote {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]storedNote, 0, len(s.notes))
	for _, note := range s.notes {
		result = append(result, *note)
	}
	return result
}

func (s *fakeStore) recorded() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.statements...)
}

var (
	insertNotesPattern = regexp.MustCompile(`(?is)^\s*(?:WITH .*?)?INSERT INTO "?notes"?(?:\s+AS\s+"?\w+"?)?\s*\(`)
	updateNotesPattern = regexp.MustCompile(`(?is)UPDATE "?notes"?`)
	deleteNotesPattern = regexp.MustCompile(`(?is)DELETE FROM "?notes"?`)
	selectNotesPattern = regexp.MustCompile(`(?is)^\s*(?:WITH .*?)?SELECT .*FROM "?notes"?`)
	returningPattern   = regexp.MustCompile(`(?is)\sRETURNING\s+(.*)$`)
	assignmentPattern  = func(column string) *regexp.Regexp {
		return regexp.MustCompile(`(?is)(?:^|[\s,(.])"?` + column + `"?\s*=\s*(NULL|DEFAULT|'(?:[^']|'')*'|-?\d+|TRUE|FALSE)`)
	}
	textAssignment       = assignmentPattern("text")
	textEncAssignment    = assignmentPattern("text_enc")
	textLengthAssignment = assignmentPattern("text_length")
	editedAssignment     = assignmentPattern("edited")
)

// handle answers one statement: columns and rows, or the number of affected rows for statements without rows.
func (s *fakeStore) handle(query string) ([]string, [][]driver.Value, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.statements = append(s.statements, query)

	switch {
	case insertNotesPattern.MatchString(query):
		note, err := s.insert(query)
		if err != nil {
			return nil, nil, err
		}
		return s.answer(returningColumns(query), []*storedNote{note})
	case deleteNotesPattern.MatchString(query):
		note, ok := s.notes[s.target]
		if !ok {
			return returningColumns(query), nil, nil
		}
		delete(s.notes, s.target)
		return s.answer(returningColumns(query), []*storedNote{note})
	case updateNotesPattern.MatchString(query) && returningPattern.MatchString(query):
		note, ok := s.notes[s.target]
		if !ok {
			return returningColumns(query), nil, nil
		}
		if err := applyAssignments(note, mainUpdate(query)); err != nil {
			return nil, nil, err
		}
		return s.answer(returningColumns(query), []*storedNote{note})
	case updateNotesPattern.MatchString(query):
		if note, ok := s.notes[s.target]; ok {
			if err := applyAssignments(note, mainUpdate(query)); err != nil {
				return nil, nil, err
			}
		}
		return nil, nil, nil
	case selectNotesPattern.MatchString(query):
		rows := make([]*storedNote, 0, len(s.selected))
		for _, id := range s.selected {
			if note, ok := s.notes[id]; ok {
				rows = append(rows, note)
			}
		}
		return s.answer(selectedColumns(query), rows)
	}
	return nil, nil, fmt.Errorf("fake store: unexpected statement %s", query)
}

func (s *fakeStore) answer(columns []string, notes []*storedNote) ([]string, [][]driver.Value, error) {
	rows := make([][]driver.Value, 0, len(notes))
	for _, note := range notes {
		row := make([]driver.Value, len(columns))
		for i, column := range columns {
			row[i] = note.value(column)
		}
		rows = append(rows, row)
	}
	return columns, rows, nil
}

// insert stores the row of an INSERT INTO notes. A missing id gets a random one, like the column default would.
func (s *fakeStore) insert(query string) (*storedNote, error) {
	columns, values, err := parseInsert(query)
	if err != nil {
		return nil, err
	}
	note := &storedNote{ID: uuid.New(), CreatedAt: time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)}
	for i, column := range columns {
		if err := assign(note, column, values[i]); err != nil {
			return nil, err
		}
	}
	if _, exists := s.notes[note.ID]; exists {
		return nil, fmt.Errorf("fake store: duplicate note id %s", note.ID)
	}
	s.notes[note.ID] = note
	return note, nil
}

// mainUpdate is the statement without its WITH clauses: bun writes them first and the changed note last.
func mainUpdate(query string) string {
	matches := updateNotesPattern.FindAllStringIndex(query, -1)
	return query[matches[len(matches)-1][0]:]
}

func applyAssignments(note *storedNote, update string) error {
	for column, pattern := range map[string]*regexp.Regexp{
		"text": textAssignment, "text_enc": textEncAssignment, "text_length": textLengthAssignment, "edited": editedAssignment,
	} {
		if match := pattern.FindStringSubmatch(update); match != nil {
			if err := assign(note, column, match[1]); err != nil {
				return err
			}
		}
	}
	return nil
}

func assign(note *storedNote, column, literal string) error {
	// the columns without a default get NULL for DEFAULT, like in postgres; id keeps its random default
	if strings.EqualFold(literal, "DEFAULT") {
		if column == "id" || column == "created_at" || column == "rank" || column == "edited" {
			return nil
		}
		literal = "NULL"
	}
	isNull := strings.EqualFold(literal, "NULL")
	parseID := func() (uuid.UUID, error) { return uuid.Parse(unquote(literal)) }
	var err error
	switch column {
	case "id":
		note.ID, err = parseID()
	case "author":
		note.Author, err = parseID()
	case "board":
		note.Board, err = parseID()
	case "column":
		note.Column, err = parseID()
	case "stack":
		note.Stack = nil
		if !isNull {
			var id uuid.UUID
			id, err = parseID()
			note.Stack = &id
		}
	case "text":
		note.Text = nil
		if !isNull {
			text := unquote(literal)
			note.Text = &text
		}
	case "text_enc":
		note.TextEnc = nil
		if !isNull {
			note.TextEnc, err = decodeBytea(unquote(literal))
		}
	case "text_length":
		note.TextLength = nil
		if !isNull {
			var length int64
			length, err = strconv.ParseInt(literal, 10, 64)
			note.TextLength = &length
		}
	case "rank":
		// computed by a sub-select in the real database
		if n, parseErr := strconv.ParseInt(literal, 10, 64); parseErr == nil {
			note.Rank = n
		}
	case "edited":
		note.Edited = strings.EqualFold(literal, "TRUE")
	}
	if err != nil {
		return fmt.Errorf("fake store: column %s value %s: %w", column, literal, err)
	}
	return nil
}

func unquote(literal string) string {
	literal = strings.TrimPrefix(literal, "E")
	if len(literal) >= 2 && literal[0] == '\'' && literal[len(literal)-1] == '\'' {
		literal = literal[1 : len(literal)-1]
	}
	return strings.ReplaceAll(literal, "''", "'")
}

func decodeBytea(value string) ([]byte, error) {
	value = strings.TrimPrefix(value, `\\`)
	value = strings.TrimPrefix(value, `\`)
	if !strings.HasPrefix(value, "x") {
		return nil, fmt.Errorf("fake store: unsupported bytea literal %q", value)
	}
	return hex.DecodeString(value[1:])
}

// encodeBytea is how a value appears in a statement, to search statements for it.
func encodeBytea(value []byte) string {
	return hex.EncodeToString(value)
}

// parseInsert reads the column list and the first row of values of an INSERT statement.
func parseInsert(query string) ([]string, []string, error) {
	loc := insertNotesPattern.FindStringIndex(query)
	rest := query[loc[1]-1:]
	columnList, rest, err := parenthesized(rest)
	if err != nil {
		return nil, nil, err
	}
	index := strings.Index(strings.ToUpper(rest), "VALUES")
	if index < 0 {
		return nil, nil, fmt.Errorf("fake store: insert without VALUES: %s", query)
	}
	valueList, _, err := parenthesized(strings.TrimSpace(rest[index+len("VALUES"):]))
	if err != nil {
		return nil, nil, err
	}
	columns := splitTopLevel(columnList)
	values := splitTopLevel(valueList)
	if len(columns) != len(values) {
		return nil, nil, fmt.Errorf("fake store: %d columns but %d values: %s", len(columns), len(values), query)
	}
	for i := range columns {
		columns[i] = strings.Trim(strings.TrimSpace(columns[i]), `"`)
		values[i] = strings.TrimSpace(values[i])
	}
	return columns, values, nil
}

// parenthesized returns the content of the parentheses s starts with and the text after them.
func parenthesized(s string) (string, string, error) {
	if !strings.HasPrefix(s, "(") {
		return "", "", fmt.Errorf("fake store: expected ( in %q", s)
	}
	depth := 0
	inString := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'':
			inString = !inString
		case inString:
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return s[1:i], s[i+1:], nil
			}
		}
	}
	return "", "", fmt.Errorf("fake store: unbalanced parentheses in %q", s)
}

// splitTopLevel splits at commas outside of strings and parentheses.
func splitTopLevel(s string) []string {
	var parts []string
	depth, start := 0, 0
	inString := false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\'':
			inString = !inString
		case inString:
		case c == '(':
			depth++
		case c == ')':
			depth--
		case c == ',' && depth == 0:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

// listedColumns returns the note columns named in a select or returning list; * names all of them.
func listedColumns(list string) []string {
	if strings.Contains(list, "*") {
		return noteColumns
	}
	var columns []string
	for _, part := range splitTopLevel(list) {
		part = strings.TrimSpace(part)
		if alias := regexp.MustCompile(`(?i)\sAS\s+"?(\w+)"?$`).FindStringSubmatch(part); alias != nil {
			part = alias[1]
		}
		fields := strings.Split(part, ".")
		name := strings.Trim(fields[len(fields)-1], `" `)
		for _, column := range noteColumns {
			if column == name {
				columns = append(columns, name)
			}
		}
	}
	return columns
}

func returningColumns(query string) []string {
	match := returningPattern.FindStringSubmatch(query)
	if match == nil {
		return nil
	}
	return listedColumns(match[1])
}

func selectedColumns(query string) []string {
	main := query
	if matches := regexp.MustCompile(`(?is)SELECT `).FindAllStringIndex(query, -1); len(matches) > 0 {
		main = query[matches[len(matches)-1][0]:]
	}
	from := regexp.MustCompile(`(?is)^SELECT\s+(.*?)\s+FROM\s`).FindStringSubmatch(main)
	if from == nil {
		return noteColumns
	}
	return listedColumns(from[1])
}

// database/sql driver of the fake store

type fakeConnector struct{ store *fakeStore }

func (c fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return &fakeConn{store: c.store}, nil
}
func (c fakeConnector) Driver() driver.Driver { return fakeDriver{} }

type fakeDriver struct{}

func (fakeDriver) Open(string) (driver.Conn, error) {
	return nil, errors.New("fake store: use the connector")
}

type fakeConn struct{ store *fakeStore }

func (c *fakeConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("fake store: prepared statements are not supported")
}
func (c *fakeConn) Close() error              { return nil }
func (c *fakeConn) Begin() (driver.Tx, error) { return fakeTx{}, nil }
func (c *fakeConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return fakeTx{}, nil
}

func (c *fakeConn) QueryContext(_ context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if len(args) > 0 {
		return nil, errors.New("fake store: arguments are not supported")
	}
	columns, rows, err := c.store.handle(query)
	if err != nil {
		return nil, err
	}
	return &fakeRows{columns: columns, rows: rows}, nil
}

func (c *fakeConn) ExecContext(_ context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if len(args) > 0 {
		return nil, errors.New("fake store: arguments are not supported")
	}
	_, rows, err := c.store.handle(query)
	if err != nil {
		return nil, err
	}
	return driver.RowsAffected(max(len(rows), 1)), nil
}

type fakeTx struct{}

func (fakeTx) Commit() error   { return nil }
func (fakeTx) Rollback() error { return nil }

type fakeRows struct {
	columns []string
	rows    [][]driver.Value
	next    int
}

func (r *fakeRows) Columns() []string { return r.columns }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.next >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.next])
	r.next++
	return nil
}

// fake cipher

var errFakeOpen = errors.New("fake cipher: cannot open")

type sealCall struct {
	Field     contentcrypto.Field
	Board     uuid.UUID
	Record    uuid.UUID
	Plaintext string
}

type fakeCipher struct {
	mu    sync.Mutex
	mode  contentkeys.Mode
	seals []sealCall
	opens []sealCall
	// failOpen makes Open of these notes fail, like a manipulated value or a missing board key
	failOpen map[uuid.UUID]bool
}

func newFakeCipher(mode contentkeys.Mode) *fakeCipher {
	return &fakeCipher{mode: mode, failOpen: map[uuid.UUID]bool{}}
}

// plaintextCipher is the cipher of mode off, in which notes are stored as before.
func plaintextCipher(*testing.T) NoteTextCipher {
	return newFakeCipher(contentkeys.ModeOff)
}

func (c *fakeCipher) Mode() contentkeys.Mode { return c.mode }

// sealed is the value Seal returns: it does not contain the plaintext and only opens with the same context.
func sealedValue(field contentcrypto.Field, board, record uuid.UUID, plaintext string) []byte {
	return []byte("sealed|" + string(field) + "|" + board.String() + "|" + record.String() + "|" +
		base64.StdEncoding.EncodeToString([]byte(plaintext)))
}

func (c *fakeCipher) Seal(_ context.Context, field contentcrypto.Field, board, record uuid.UUID, plaintext string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mode != contentkeys.ModeOn {
		return nil, contentkeys.ErrNotWriting
	}
	if board == (uuid.UUID{}) || record == (uuid.UUID{}) {
		return nil, contentcrypto.ErrNilID
	}
	if plaintext == "" {
		return nil, contentcrypto.ErrEmptyPlaintext
	}
	c.seals = append(c.seals, sealCall{Field: field, Board: board, Record: record, Plaintext: plaintext})
	return sealedValue(field, board, record, plaintext), nil
}

func (c *fakeCipher) Open(_ context.Context, field contentcrypto.Field, board, record uuid.UUID, sealed []byte) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.opens = append(c.opens, sealCall{Field: field, Board: board, Record: record})
	if c.mode == contentkeys.ModeOff {
		return "", contentkeys.ErrEncryptionOff
	}
	if c.failOpen[record] {
		return "", errFakeOpen
	}
	prefix := "sealed|" + string(field) + "|" + board.String() + "|" + record.String() + "|"
	if !strings.HasPrefix(string(sealed), prefix) {
		return "", contentcrypto.ErrDecrypt
	}
	plaintext, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(string(sealed), prefix))
	if err != nil {
		return "", contentcrypto.ErrDecrypt
	}
	return string(plaintext), nil
}

func (c *fakeCipher) sealCalls() []sealCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]sealCall(nil), c.seals...)
}

// requireNoPlaintextIn fails when a recorded statement contains the plaintext.
func requireNoPlaintextIn(t *testing.T, statements []string, plaintext string) {
	t.Helper()
	require.NotEmpty(t, statements, "the database was used")
	for _, statement := range statements {
		require.NotContains(t, statement, plaintext, "a statement sends the plaintext to the database")
	}
}
