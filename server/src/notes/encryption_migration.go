package notes

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"
	"unicode/utf8"

	"uuid"

	"github.com/uptrace/bun"
	"golang.org/x/sync/errgroup"

	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
)

// Conversion of stored notes between plaintext and ciphertext, for the encryption command line.
//
// A conversion pages through the boards with notes in the old form and hands them to its workers. A worker
// converts the notes of a board in batches, each in a short transaction that first takes the advisory lock of the
// board for conversions without waiting (pg_try_advisory_xact_lock); a board held by another conversion is skipped
// and handled by a later run. Rows are never locked for longer than one update: a note is read, converted and then
// updated only while it still has the text that was read, so an edit saved by a server in the meantime is kept and
// counted as changed. Every update is complete on its own, so a conversion can run next to the servers, be stopped
// at any time and simply be repeated.

// MaxConversionBatchSize is the most notes a conversion reads and updates in one transaction.
const MaxConversionBatchSize = 500

// PlaintextLockConstraint is the name of the check constraint that refuses plaintext note texts once all notes are
// encrypted. Its name is fixed, so later migrations and the command line know it.
const PlaintextLockConstraint = contentkeys.PlaintextLockConstraint

// MaxConversionWorkers is the most boards a conversion converts at the same time.
const MaxConversionWorkers = 32

// DefaultReplicaWindow is how long DeleteBoardKeys counts a replica in mode on as running after its last heartbeat:
// ten heartbeat intervals instead of the two after which status calls a replica stale. Deleting the board keys cannot
// be undone, and a replica that still runs with a cached board key would write notes nobody can read any more, so a
// delayed heartbeat (a slow database, a paused pod) must not be mistaken for a stopped replica.
const DefaultReplicaWindow = 10 * contentkeys.DefaultHeartbeatInterval

// DefaultLockTimeout is the lock timeout of the schema changes of the plaintext lock and of DeleteBoardKeys when no
// positive timeout is given.
const DefaultLockTimeout = 5 * time.Second

// conversionLockClass is the first key of the advisory locks of conversions; the second key is the hash of the
// board id.
const conversionLockClass = 96986337

// boardPageSize is the number of boards a conversion reads at once.
const boardPageSize = 1000

var (
	// ErrConversionMode is returned when the cipher of a conversion does not work in the needed mode.
	ErrConversionMode = errors.New("the note text cipher has the wrong mode for this conversion")
	// ErrInvalidConversionOptions is returned for negative or too large conversion options.
	ErrInvalidConversionOptions = errors.New("invalid conversion options")
	// ErrPlaintextNotesRemain is returned by LockPlaintext while a note has a plaintext text.
	ErrPlaintextNotesRemain = errors.New("notes with a plaintext text remain")
	// ErrEncryptedNotesRemain is returned by DeleteBoardKeys while a note has an encrypted text.
	ErrEncryptedNotesRemain = errors.New("notes with an encrypted text remain")
	// ErrModeNotDecrypt is returned by DeleteBoardKeys unless the stored mode is decrypt.
	ErrModeNotDecrypt = errors.New("the stored content encryption mode is not decrypt")
	// ErrReplicaInModeOn is returned by DeleteBoardKeys while a replica in mode on may still run.
	ErrReplicaInModeOn = errors.New("a replica may still run in mode on")
)

// ConversionFailure is a note that could not be converted. Err never contains the text of the note.
type ConversionFailure struct {
	Board uuid.UUID
	Note  uuid.UUID
	Err   error
}

// DeleteBoardKeysOptions configures DeleteBoardKeys; zero values use DefaultLockTimeout and DefaultReplicaWindow.
type DeleteBoardKeysOptions struct {
	LockTimeout   time.Duration
	ReplicaWindow time.Duration
}

// ConversionOptions configures EncryptStoredNotes and DecryptStoredNotes.
type ConversionOptions struct {
	// DryRun only counts the notes and boards that would be converted; it writes nothing and creates no board key.
	DryRun bool
	// BatchSize is the number of notes read and updated per transaction; zero uses MaxConversionBatchSize.
	BatchSize int
	// MaxRowsPerSecond limits the converted notes per second over all workers; zero means no limit. A limit below
	// the batch size shrinks the batches, so a transaction never holds a board for long.
	MaxRowsPerSecond int
	// Workers is the number of boards converted at the same time; zero means one.
	Workers int
	// Progress, if set, is called after each board with the totals so far, never concurrently.
	Progress func(ConversionProgress)
	// Failure, if set, is called for each note that could not be converted, never concurrently.
	Failure func(ConversionFailure)
}

// ConversionProgress are the totals of a running conversion.
type ConversionProgress struct {
	Boards int
	Notes  int
}

// ConversionResult reports a conversion. In a dry run Boards and Notes count what would be converted.
type ConversionResult struct {
	// Boards is the number of boards with at least one converted note.
	Boards int
	// LockedBoards is the number of boards skipped because another conversion held them; a later run handles them.
	LockedBoards int
	// Notes is the number of converted notes.
	Notes int
	// Changed is the number of notes skipped because they changed while the conversion handled them.
	Changed int
	// Remaining is the number of notes still in the old form after the run; it is not determined after an error.
	Remaining int
	// DeletedBoards is the number of boards skipped because they were deleted while the conversion handled them.
	DeletedBoards int
	// Failed is the number of notes that could not be converted; they stay in the old form.
	Failed int
}

// PlaintextLockState describes the constraint PlaintextLockConstraint: Present when it exists, Validated when all
// existing notes were checked against it.
type PlaintextLockState struct {
	Present   bool
	Validated bool
}

// conversionHooks lets database tests act between reading and updating a note.
type conversionHooks struct {
	beforeConvert func(ctx context.Context, note uuid.UUID)
	beforeUpdate  func(ctx context.Context, note uuid.UUID)
}

// lockHooks lets database tests act between the check for plaintext notes and adding the plaintext lock.
type lockHooks struct {
	afterCheck func(ctx context.Context)
}

// EncryptStoredNotes encrypts the notes stored as plaintext with cipher, which must be in mode on: it sets text_enc
// and text_length and clears text. Board keys are created on first use like in the server.
func EncryptStoredNotes(ctx context.Context, db *bun.DB, cipher NoteTextCipher, opts ConversionOptions) (ConversionResult, error) {
	return convertStoredNotes(ctx, db, cipher, true, opts, conversionHooks{})
}

// DecryptStoredNotes stores the encrypted notes as plaintext again; cipher must be in mode decrypt. text_length
// stays, text_enc is cleared. Board keys are kept, see DeleteBoardKeys.
func DecryptStoredNotes(ctx context.Context, db *bun.DB, cipher NoteTextCipher, opts ConversionOptions) (ConversionResult, error) {
	return convertStoredNotes(ctx, db, cipher, false, opts, conversionHooks{})
}

func convertStoredNotes(ctx context.Context, db *bun.DB, cipher NoteTextCipher, encrypt bool, opts ConversionOptions, hooks conversionHooks) (ConversionResult, error) {
	needed := contentkeys.ModeDecrypt
	if encrypt {
		needed = contentkeys.ModeOn
	}
	if cipher == nil || cipher.Mode() != needed {
		return ConversionResult{}, fmt.Errorf("%w: the conversion needs mode %s", ErrConversionMode, needed)
	}
	opts, err := opts.normalized()
	if err != nil {
		return ConversionResult{}, err
	}

	c := &conversion{
		db:      db,
		cipher:  cipher,
		encrypt: encrypt,
		opts:    opts,
		hooks:   hooks,
		pacer:   &rowPacer{perSecond: opts.MaxRowsPerSecond, now: time.Now, sleep: sleepContext},
	}
	if opts.DryRun {
		return c.dryRun(ctx)
	}
	if err := c.run(ctx); err != nil {
		return c.totals(), err
	}
	result := c.totals()
	result.Remaining, err = c.count(ctx)
	if err != nil {
		return result, fmt.Errorf("unable to count the remaining notes: %w", err)
	}
	return result, nil
}

// conversion is one run of convertStoredNotes.
type conversion struct {
	db      *bun.DB
	cipher  NoteTextCipher
	encrypt bool
	opts    ConversionOptions
	hooks   conversionHooks
	pacer   *rowPacer

	mu     sync.Mutex
	result ConversionResult
}

// pending is the condition of the notes the conversion still has to convert, for the notes table with alias.
func (c *conversion) pending(alias string) string {
	if c.encrypt {
		return alias + ".text_enc IS NULL"
	}
	return alias + ".text_enc IS NOT NULL"
}

func (c *conversion) totals() ConversionResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.result
}

func (c *conversion) count(ctx context.Context) (int, error) {
	n, err := c.db.NewSelect().TableExpr("notes AS n").Where(c.pending("n")).Count(ctx)
	return int(n), err
}

func (c *conversion) dryRun(ctx context.Context) (ConversionResult, error) {
	var counts struct {
		Boards int `bun:"boards"`
		Notes  int `bun:"notes"`
	}
	err := c.db.NewSelect().
		TableExpr("notes AS n").
		ColumnExpr("count(DISTINCT n.board) AS boards").
		ColumnExpr("count(*) AS notes").
		Where(c.pending("n")).
		Scan(ctx, &counts)
	if err != nil {
		return ConversionResult{}, fmt.Errorf("unable to count the notes to convert: %w", err)
	}
	return ConversionResult{Boards: counts.Boards, Notes: counts.Notes, Remaining: counts.Notes}, nil
}

// run hands the boards with pending notes to the workers until all are handled or one fails.
func (c *conversion) run(ctx context.Context) error {
	group, ctx := errgroup.WithContext(ctx)
	boards := make(chan uuid.UUID)
	group.Go(func() error {
		defer close(boards)
		after := uuid.Nil()
		for {
			var page []struct {
				ID uuid.UUID `bun:"id"`
			}
			err := c.db.NewSelect().
				TableExpr("boards AS b").
				Column("b.id").
				Where("b.id > ?", after).
				Where("EXISTS (SELECT 1 FROM notes AS n WHERE n.board = b.id AND "+c.pending("n")+")").
				Order("b.id").
				Limit(int64(boardPageSize)).
				Scan(ctx, &page)
			if err != nil {
				return fmt.Errorf("unable to read the boards to convert: %w", err)
			}
			for _, board := range page {
				select {
				case boards <- board.ID:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			if len(page) < boardPageSize {
				return nil
			}
			after = page[len(page)-1].ID
		}
	})
	for range c.opts.Workers {
		group.Go(func() error {
			for board := range boards {
				if err := c.board(ctx, board); err != nil {
					return err
				}
			}
			return nil
		})
	}
	return group.Wait()
}

// conversionRow is a pending note as the conversion reads it.
type conversionRow struct {
	ID      uuid.UUID `bun:"id"`
	Text    *string   `bun:"text"`
	TextEnc []byte    `bun:"text_enc"`
}

// errBoardDeleted stops the conversion of a board that was deleted while the conversion handled it.
var errBoardDeleted = errors.New("the board was deleted")

// board converts the pending notes of the board in batches, each in its own transaction. A note that cannot be
// converted is counted as failed and reported to opts.Failure; it stays in the old form and the board goes on. A
// board deleted in the meantime is counted and skipped.
func (c *conversion) board(ctx context.Context, board uuid.UUID) error {
	after := uuid.Nil()
	converted, locked, deleted := 0, false, false
	for {
		var rows []conversionRow
		batchConverted, batchChanged := 0, 0
		var batchFailures []ConversionFailure
		err := c.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			got, err := lockBoardForConversion(ctx, tx, board)
			if err != nil {
				return err
			}
			if !got {
				locked = true
				return nil
			}
			err = tx.NewSelect().
				TableExpr("notes AS n").
				Column("n.id", "n.text", "n.text_enc").
				Where("n.board = ?", board).
				Where(c.pending("n")).
				Where("n.id > ?", after).
				Order("n.id").
				Limit(int64(c.opts.BatchSize)).
				Scan(ctx, &rows)
			if err != nil {
				return fmt.Errorf("unable to read the notes: %w", err)
			}
			for _, row := range rows {
				updated, err := c.convert(ctx, tx, board, row)
				var failure *noteFailure
				switch {
				case errors.Is(err, errBoardDeleted):
					deleted = true
					return nil
				case errors.As(err, &failure):
					batchFailures = append(batchFailures, ConversionFailure{Board: board, Note: row.ID, Err: failure.err})
				case err != nil:
					return err
				case updated:
					batchConverted++
				default:
					batchChanged++
				}
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("board %s: %w", board, err)
		}
		if locked {
			break
		}
		converted += batchConverted
		c.mu.Lock()
		c.result.Notes += batchConverted
		c.result.Changed += batchChanged
		c.result.Failed += len(batchFailures)
		if c.opts.Failure != nil {
			for _, f := range batchFailures {
				c.opts.Failure(f)
			}
		}
		c.mu.Unlock()
		if deleted {
			break
		}
		if err := c.pacer.wait(ctx, len(rows)); err != nil {
			return err
		}
		if len(rows) < c.opts.BatchSize {
			break
		}
		after = rows[len(rows)-1].ID
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if converted > 0 {
		c.result.Boards++
	}
	if locked {
		c.result.LockedBoards++
	}
	if deleted {
		c.result.DeletedBoards++
	}
	if c.opts.Progress != nil {
		c.opts.Progress(ConversionProgress{Boards: c.result.Boards, Notes: c.result.Notes})
	}
	return nil
}

// noteFailure is a note the cipher could not convert; the conversion counts it and goes on.
type noteFailure struct {
	err error
}

func (f *noteFailure) Error() string { return f.err.Error() }
func (f *noteFailure) Unwrap() error { return f.err }

// cipherFailure classifies an error of the cipher: a stopped context stops the run, a missing board (the board key
// cannot be stored for a deleted board) skips the board, every other error is a failure of the note.
func cipherFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if sqlState(err) == "23503" {
		return errBoardDeleted
	}
	return &noteFailure{err: err}
}

// convert converts one note and updates it only while it still has the text that was read. It reports whether the
// note was updated. Errors name the note, never its text. An error of the cipher is errBoardDeleted, a
// *noteFailure or the error of the stopped context.
func (c *conversion) convert(ctx context.Context, tx bun.Tx, board uuid.UUID, row conversionRow) (bool, error) {
	update := tx.NewUpdate().Table("notes").Where("id = ?", row.ID)
	if c.encrypt {
		if row.Text == nil {
			return false, nil
		}
		if c.hooks.beforeConvert != nil {
			c.hooks.beforeConvert(ctx, row.ID)
		}
		sealed, err := c.cipher.Seal(ctx, contentcrypto.FieldNoteText, board, row.ID, *row.Text)
		if err != nil {
			return false, cipherFailure(ctx, fmt.Errorf("unable to encrypt the text of note %s: %w", row.ID, err))
		}
		update = update.
			Set("text = NULL").
			Set("text_enc = ?", sealed).
			Set("text_length = ?", utf8.RuneCountInString(*row.Text)).
			Where("text_enc IS NULL").
			Where("text = ?", *row.Text)
	} else {
		if c.hooks.beforeConvert != nil {
			c.hooks.beforeConvert(ctx, row.ID)
		}
		text, err := c.cipher.Open(ctx, contentcrypto.FieldNoteText, board, row.ID, row.TextEnc)
		if err != nil {
			return false, cipherFailure(ctx, fmt.Errorf("unable to decrypt the text of note %s: %w", row.ID, err))
		}
		update = update.
			Set("text = ?", text).
			Set("text_enc = NULL").
			Set("text_length = ?", utf8.RuneCountInString(text)).
			Where("text IS NULL").
			Where("text_enc = ?", row.TextEnc)
	}
	if c.hooks.beforeUpdate != nil {
		c.hooks.beforeUpdate(ctx, row.ID)
	}
	res, err := update.Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("unable to store note %s: %w", row.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n == 1, nil
}

// lockBoardForConversion takes the transaction level advisory lock of the board for conversions, without waiting.
func lockBoardForConversion(ctx context.Context, tx bun.IDB, board uuid.UUID) (bool, error) {
	var locked bool
	err := tx.NewRaw("SELECT pg_try_advisory_xact_lock(?, hashtext(?::text))", conversionLockClass, board.String()).Scan(ctx, &locked)
	if err != nil {
		return false, fmt.Errorf("unable to lock the board for the conversion: %w", err)
	}
	return locked, nil
}

// normalized returns the options with defaults or ErrInvalidConversionOptions.
func (o ConversionOptions) normalized() (ConversionOptions, error) {
	if o.BatchSize < 0 || o.BatchSize > MaxConversionBatchSize {
		return o, fmt.Errorf("%w: the batch size must be between 1 and %d", ErrInvalidConversionOptions, MaxConversionBatchSize)
	}
	if o.Workers < 0 || o.Workers > MaxConversionWorkers {
		return o, fmt.Errorf("%w: the number of workers must be between 1 and %d", ErrInvalidConversionOptions, MaxConversionWorkers)
	}
	if o.MaxRowsPerSecond < 0 {
		return o, fmt.Errorf("%w: the rate limit cannot be negative", ErrInvalidConversionOptions)
	}
	if o.BatchSize == 0 {
		o.BatchSize = MaxConversionBatchSize
	}
	if o.Workers == 0 {
		o.Workers = 1
	}
	if o.MaxRowsPerSecond > 0 && o.MaxRowsPerSecond < o.BatchSize {
		o.BatchSize = o.MaxRowsPerSecond
	}
	return o, nil
}

// DeleteBoardKeys deletes all board keys and returns their number. It checks and deletes in one transaction that
// waits at most opts.LockTimeout (DefaultLockTimeout when zero or less) for each lock:
//
//   - notes are locked in SHARE mode, so no note can be written until the transaction ends;
//   - the stored mode is read FOR SHARE and must be decrypt (ErrModeNotDecrypt), so no server switches to mode on
//     meanwhile;
//   - board_keys are locked in SHARE ROW EXCLUSIVE mode, so no board key is created meanwhile;
//   - no note may have an encrypted text (ErrEncryptedNotesRemain);
//   - no replica may have reported mode on within opts.ReplicaWindow (DefaultReplicaWindow when zero or less), by
//     the clock of the database (ErrReplicaInModeOn).
func DeleteBoardKeys(ctx context.Context, db *bun.DB, opts DeleteBoardKeysOptions) (int, error) {
	window := opts.ReplicaWindow
	if window <= 0 {
		window = DefaultReplicaWindow
	}
	deleted := 0
	err := db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := setLockTimeout(ctx, tx, opts.LockTimeout); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "LOCK TABLE notes IN SHARE MODE"); err != nil {
			return fmt.Errorf("unable to lock the notes: %w", err)
		}
		var mode []string
		if err := tx.NewRaw("SELECT mode FROM encryption_settings WHERE id FOR SHARE").Scan(ctx, &mode); err != nil {
			return fmt.Errorf("unable to read the content encryption mode: %w", err)
		}
		if len(mode) != 1 || contentkeys.Mode(mode[0]) != contentkeys.ModeDecrypt {
			stored := contentkeys.ModeOff
			if len(mode) == 1 && mode[0] != "" {
				stored = contentkeys.Mode(mode[0])
			}
			return fmt.Errorf("%w: mode %s is stored; roll out mode decrypt first", ErrModeNotDecrypt, stored)
		}
		if _, err := tx.ExecContext(ctx, "LOCK TABLE board_keys IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return fmt.Errorf("unable to lock the board keys: %w", err)
		}
		encrypted, err := tx.NewSelect().TableExpr("notes AS n").Where("n.text_enc IS NOT NULL").Exists(ctx)
		if err != nil {
			return fmt.Errorf("unable to check for encrypted notes: %w", err)
		}
		if encrypted {
			return ErrEncryptedNotesRemain
		}
		var replicas []struct {
			InstanceID string  `bun:"instance_id"`
			AgeSeconds float64 `bun:"age_seconds"`
		}
		err = tx.NewRaw("SELECT instance_id, extract(epoch FROM now() - last_seen)::float8 AS age_seconds "+
			"FROM encryption_replicas WHERE mode = ? AND last_seen > now() - ?::interval ORDER BY instance_id",
			string(contentkeys.ModeOn), fmt.Sprintf("%d milliseconds", window.Milliseconds())).Scan(ctx, &replicas)
		if err != nil {
			return fmt.Errorf("unable to read the replicas: %w", err)
		}
		if len(replicas) > 0 {
			r := replicas[0]
			return fmt.Errorf("%w: replica %s reported mode on %s ago; stop it or wait until its last heartbeat is "+
				"older than %s", ErrReplicaInModeOn, r.InstanceID,
				(time.Duration(r.AgeSeconds) * time.Second).String(), window)
		}
		res, err := tx.NewDelete().TableExpr("board_keys").Where("TRUE").Exec(ctx)
		if err != nil {
			return fmt.Errorf("unable to delete the board keys: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		deleted = int(n)
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

// GetPlaintextLock returns the state of the constraint PlaintextLockConstraint.
func GetPlaintextLock(ctx context.Context, db bun.IDB) (PlaintextLockState, error) {
	var validated bool
	err := db.NewRaw("SELECT convalidated FROM pg_constraint WHERE conrelid = 'notes'::regclass AND conname = ?",
		PlaintextLockConstraint).Scan(ctx, &validated)
	if errors.Is(err, sql.ErrNoRows) {
		return PlaintextLockState{}, nil
	}
	if err != nil {
		return PlaintextLockState{}, fmt.Errorf("unable to read the plaintext lock: %w", err)
	}
	return PlaintextLockState{Present: true, Validated: validated}, nil
}

// LockPlaintext sets the constraint PlaintextLockConstraint (CHECK (text IS NULL)) and reports whether it changed
// anything. It refuses with ErrPlaintextNotesRemain while a note has a plaintext text.
//
// The constraint is added NOT VALID in a first transaction, which needs the exclusive lock on notes only for a
// moment, and validated in a second one, which scans the notes without blocking reads and writes. Both wait at most
// lockTimeout (DefaultLockTimeout when zero or less) for their lock. If a plaintext note appeared in between, the
// validation fails, the constraint is removed again and ErrPlaintextNotesRemain is returned. A lock that was added
// but not validated is validated by the next call.
func LockPlaintext(ctx context.Context, db *bun.DB, lockTimeout time.Duration) (bool, error) {
	return lockPlaintext(ctx, db, lockTimeout, lockHooks{})
}

func lockPlaintext(ctx context.Context, db *bun.DB, lockTimeout time.Duration, hooks lockHooks) (bool, error) {
	state, err := GetPlaintextLock(ctx, db)
	if err != nil {
		return false, err
	}
	if state.Present && state.Validated {
		return false, nil
	}
	plaintext, err := db.NewSelect().TableExpr("notes AS n").Where("n.text IS NOT NULL").Exists(ctx)
	if err != nil {
		return false, fmt.Errorf("unable to check for plaintext notes: %w", err)
	}
	if plaintext {
		return false, ErrPlaintextNotesRemain
	}
	if hooks.afterCheck != nil {
		hooks.afterCheck(ctx)
	}

	if !state.Present {
		err = db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			if err := setLockTimeout(ctx, tx, lockTimeout); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, "ALTER TABLE notes ADD CONSTRAINT "+PlaintextLockConstraint+" CHECK (text IS NULL) NOT VALID")
			return err
		})
		if err != nil {
			return false, fmt.Errorf("unable to add the plaintext lock: %w", err)
		}
	}

	err = db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := setLockTimeout(ctx, tx, lockTimeout); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "ALTER TABLE notes VALIDATE CONSTRAINT "+PlaintextLockConstraint)
		return err
	})
	if sqlState(err) == "23514" {
		if _, unlockErr := UnlockPlaintext(ctx, db, lockTimeout); unlockErr != nil {
			return false, fmt.Errorf("%w; the lock could not be removed again: %w", ErrPlaintextNotesRemain, unlockErr)
		}
		return false, ErrPlaintextNotesRemain
	}
	if err != nil {
		return false, fmt.Errorf("unable to validate the plaintext lock, it refuses new plaintext but is not validated; "+
			"run lock again or unlock: %w", err)
	}
	return true, nil
}

// UnlockPlaintext removes the constraint PlaintextLockConstraint and reports whether it existed. It waits at most
// lockTimeout (DefaultLockTimeout when zero or less) for the exclusive lock on notes.
func UnlockPlaintext(ctx context.Context, db *bun.DB, lockTimeout time.Duration) (bool, error) {
	state, err := GetPlaintextLock(ctx, db)
	if err != nil {
		return false, err
	}
	if !state.Present {
		return false, nil
	}
	err = db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := setLockTimeout(ctx, tx, lockTimeout); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "ALTER TABLE notes DROP CONSTRAINT IF EXISTS "+PlaintextLockConstraint)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("unable to remove the plaintext lock: %w", err)
	}
	return true, nil
}

// setLockTimeout limits the wait for locks to the rest of the transaction.
func setLockTimeout(ctx context.Context, tx bun.Tx, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = DefaultLockTimeout
	}
	_, err := tx.ExecContext(ctx, "SELECT set_config('lock_timeout', ?, true)", fmt.Sprintf("%dms", timeout.Milliseconds()))
	if err != nil {
		return fmt.Errorf("unable to set the lock timeout: %w", err)
	}
	return nil
}

// sqlState returns the SQLSTATE of a database error or "".
func sqlState(err error) string {
	var driver interface{ SQLState() string }
	if err == nil || !errors.As(err, &driver) {
		return ""
	}
	return driver.SQLState()
}

// rowPacer limits rows per second over all workers. Each batch is accounted after it was converted: it may not end
// before its rows fit into the rate, counted from the end of the previous batch. A slow batch needs no pause, but it
// is no credit for a burst afterwards.
type rowPacer struct {
	perSecond int
	now       func() time.Time
	sleep     func(ctx context.Context, d time.Duration) error

	mu   sync.Mutex
	last time.Time
}

// wait accounts n rows that were just converted and waits until they fit into the rate.
func (p *rowPacer) wait(ctx context.Context, n int) error {
	if p == nil || p.perSecond <= 0 || n <= 0 {
		return nil
	}
	p.mu.Lock()
	now := p.now()
	if p.last.IsZero() {
		p.last = now
	}
	due := p.last.Add(time.Duration(n) * time.Second / time.Duration(p.perSecond))
	p.last = due
	if due.Before(now) {
		p.last = now
	}
	p.mu.Unlock()
	if wait := due.Sub(now); wait > 0 {
		return p.sleep(ctx, wait)
	}
	return nil
}

// sleepContext waits for d or until ctx is done.
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
