// Package encryption is the command line for the content encryption: create keys, report the status, encrypt and
// decrypt the stored notes, rewrap board keys and lock or unlock plaintext note texts.
//
// The commands read the database and key flags of the server. They print for humans, or JSON with --json; progress
// and warnings go to the error output. Nothing they print contains key material, except the new key of keygen.
package encryption

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/urfave/cli/v3"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
	"scrumlr.io/server/notes"
)

// Backend is what the encryption commands need from the database. Tests replace it.
type Backend interface {
	// StoredMode returns the mode stored by the server that started last.
	StoredMode(ctx context.Context) (contentkeys.Mode, error)
	// Status reports the content encryption; keyring may be nil.
	Status(ctx context.Context, keyring *contentcrypto.Keyring) (contentkeys.StatusReport, error)
	// PlaintextLock returns the state of the constraint that refuses plaintext note texts.
	PlaintextLock(ctx context.Context) (notes.PlaintextLockState, error)
	// Rewrap wraps the board keys anew with the active key of keyring.
	Rewrap(ctx context.Context, keyring *contentcrypto.Keyring, opts contentkeys.RewrapOptions) (contentkeys.RewrapResult, error)
	// EncryptNotes encrypts the plaintext notes with the keys of keys.
	EncryptNotes(ctx context.Context, keys contentkeys.Config, opts notes.ConversionOptions) (notes.ConversionResult, error)
	// DecryptNotes stores the encrypted notes as plaintext with the keys of keys.
	DecryptNotes(ctx context.Context, keys contentkeys.Config, opts notes.ConversionOptions) (notes.ConversionResult, error)
	// Replicas returns the heartbeats of the replicas.
	Replicas(ctx context.Context) ([]contentkeys.ReplicaStatus, error)
	// DeleteBoardKeys deletes all board keys once no note is encrypted, the stored mode is decrypt and no replica in
	// mode on may still run.
	DeleteBoardKeys(ctx context.Context, lockTimeout time.Duration) (int, error)
	// LockPlaintext sets the constraint that refuses plaintext note texts.
	LockPlaintext(ctx context.Context, lockTimeout time.Duration) (bool, error)
	// UnlockPlaintext removes the constraint that refuses plaintext note texts.
	UnlockPlaintext(ctx context.Context, lockTimeout time.Duration) (bool, error)
	// WriteAudit records an entry in the audit log.
	WriteAudit(ctx context.Context, entry auditlog.Entry) error
	// Close closes the database connection.
	Close() error
}

// newBackend opens the database from the global database flags of cmd. Tests replace it.
var newBackend = openBackend

func jsonFlag() cli.Flag {
	return &cli.BoolFlag{Name: "json", Usage: "print the result as JSON"}
}

func lockTimeoutFlag() cli.Flag {
	return &cli.DurationFlag{
		Name:  "lock-timeout",
		Usage: "the longest `duration` to wait for each lock on the notes and board keys tables",
		Value: notes.DefaultLockTimeout,
	}
}

func conversionFlags() []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{Name: "dry-run", Usage: "only count what would be converted, change nothing"},
		&cli.IntFlag{Name: "batch-size", Usage: fmt.Sprintf("`notes` per transaction (1 to %d)", notes.MaxConversionBatchSize), Value: notes.MaxConversionBatchSize},
		&cli.IntFlag{Name: "max-rows-per-sec", Usage: "converted `notes` per second over all workers, 0 for no limit"},
		&cli.IntFlag{Name: "workers", Usage: fmt.Sprintf("`number` of boards converted at the same time (1 to %d)", notes.MaxConversionWorkers), Value: 1},
		jsonFlag(),
	}
}

// Command returns the "encryption" command with its sub commands.
func Command() *cli.Command {
	return &cli.Command{
		Name:      "encryption",
		Usage:     "Manage the encryption of board contents",
		UsageText: "scrumlr encryption [sub command] [options]",
		Category:  "management",
		Writer:    os.Stdout,
		Commands: []*cli.Command{
			{
				Name:      "keygen",
				Usage:     "Create a new content encryption key and print it with its fingerprint (needs no database)",
				UsageText: "scrumlr encryption keygen [--version N] [--json]",
				Action:    interruptible(keygen),
				Flags: []cli.Flag{
					&cli.UintFlag{Name: "version", Usage: "also print the key as keyring entry of this `version`"},
					jsonFlag(),
				},
			},
			{
				Name:      "status",
				Usage:     "Report the mode, the keys, the board keys, the notes per form, the replicas and the plaintext lock",
				UsageText: "scrumlr encryption status [--json]",
				Action:    interruptible(status),
				Flags:     []cli.Flag{jsonFlag()},
			},
			{
				Name:      "migrate",
				Usage:     "Encrypt the notes stored as plaintext (needs the stored mode on)",
				UsageText: "scrumlr encryption migrate [--dry-run] [--batch-size N] [--max-rows-per-sec N] [--workers N] [--json]",
				Action:    interruptible(migrate),
				Flags:     conversionFlags(),
			},
			{
				Name:      "decrypt",
				Usage:     "Store the encrypted notes as plaintext again (needs the stored mode decrypt)",
				UsageText: "scrumlr encryption decrypt [--delete-board-keys [--lock-timeout 5s]] [--dry-run] [--batch-size N] [--max-rows-per-sec N] [--workers N] [--json]",
				Action:    interruptible(decrypt),
				Flags: append(conversionFlags(), &cli.BoolFlag{
					Name: "delete-board-keys",
					Usage: "delete all board keys afterwards when no note is encrypted any more, the stored mode is decrypt " +
						"and no replica reported mode on recently, so the mode can be set to off",
				}, lockTimeoutFlag()),
			},
			{
				Name:      "rewrap",
				Usage:     "Wrap the board keys anew with the active key, e.g. after a rotation",
				UsageText: "scrumlr encryption rewrap [--dry-run] [--batch-size N] [--max-rows-per-sec N] [--json]",
				Action:    interruptible(rewrap),
				Flags: []cli.Flag{
					&cli.BoolFlag{Name: "dry-run", Usage: "only count and check the board keys that would be rewrapped"},
					&cli.IntFlag{Name: "batch-size", Usage: "board `keys` read per batch", Value: contentkeys.DefaultRewrapBatchSize},
					&cli.IntFlag{Name: "max-rows-per-sec", Usage: "rewrapped board `keys` per second, 0 for no limit"},
					jsonFlag(),
				},
			},
			{
				Name:      "lock",
				Usage:     "Refuse plaintext note texts in the database once all notes are encrypted (needs the stored mode on)",
				UsageText: "scrumlr encryption lock [--lock-timeout 5s] [--json]",
				Action:    interruptible(lock),
				Flags:     []cli.Flag{lockTimeoutFlag(), jsonFlag()},
			},
			{
				Name:      "unlock",
				Usage:     "Allow plaintext note texts again; needed before the mode decrypt",
				UsageText: "scrumlr encryption unlock [--lock-timeout 5s] [--json]",
				Action:    interruptible(unlock),
				Flags:     []cli.Flag{lockTimeoutFlag(), jsonFlag()},
			},
		},
	}
}

// out and errOut are the writers of the root command.
func out(cmd *cli.Command) io.Writer {
	return cmd.Root().Writer
}

func errOut(cmd *cli.Command) io.Writer {
	if w := cmd.Root().ErrWriter; w != nil {
		return w
	}
	return os.Stderr
}

func writeJSON(cmd *cli.Command, value any) error {
	encoder := json.NewEncoder(out(cmd))
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

// keyConfig reads the key flags of the server.
func keyConfig(cmd *cli.Command) contentkeys.Config {
	return contentkeys.Config{
		Keys:          cmd.String("content-encryption-keys"),
		KeysFile:      cmd.String("content-encryption-keys-file"),
		ActiveVersion: cmd.String("content-encryption-active-key"),
	}
}

// requireKeyring loads the keyring of the key flags and fails when none is configured.
func requireKeyring(cmd *cli.Command) (*contentcrypto.Keyring, error) {
	ring, err := contentkeys.LoadKeyring(keyConfig(cmd))
	if err != nil {
		return nil, err
	}
	if ring == nil {
		return nil, fmt.Errorf("%w: set --content-encryption-keys-file or --content-encryption-keys (and the active key) "+
			"like on the servers", contentkeys.ErrKeyringRequired)
	}
	return ring, nil
}

// interruptible runs action with a context that is cancelled by SIGINT or SIGTERM, so a conversion stops after its
// current batch and still records how far it got.
func interruptible(action cli.ActionFunc) cli.ActionFunc {
	return func(ctx context.Context, cmd *cli.Command) error {
		ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		return action(ctx, cmd)
	}
}

// withBackend opens the backend, runs fn and closes the backend.
func withBackend(ctx context.Context, cmd *cli.Command, fn func(Backend) error) error {
	backend, err := newBackend(ctx, cmd)
	if err != nil {
		return fmt.Errorf("failed to connect to the database: %w", err)
	}
	defer func() { _ = backend.Close() }()
	return fn(backend)
}

// record writes an audit entry after the change was made. If it cannot be recorded, the operator is told on the error
// output and the change still succeeds. It is written even when ctx was cancelled by an interrupt, because it records
// what was changed until then.
func record(ctx context.Context, cmd *cli.Command, backend Backend, entry auditlog.Entry) {
	if err := backend.WriteAudit(context.WithoutCancel(ctx), entry); err != nil {
		_, _ = fmt.Fprintf(errOut(cmd), "warning: the change was made but could not be recorded in the audit log: %v\n", err)
	}
}

type keygenOutput struct {
	Key          string `json:"key"`
	Fingerprint  string `json:"fingerprint"`
	Version      uint32 `json:"version,omitempty"`
	KeyringEntry string `json:"keyringEntry,omitempty"`
}

func keygen(_ context.Context, cmd *cli.Command) error {
	var version uint32
	if cmd.IsSet("version") {
		v := cmd.Uint("version")
		if v == 0 || v > math.MaxUint32 {
			return fmt.Errorf("the version must be between 1 and %d", uint32(math.MaxUint32))
		}
		version = uint32(v)
	}
	key, fingerprint, err := contentcrypto.GenerateKey()
	if err != nil {
		return err
	}
	result := keygenOutput{Key: key, Fingerprint: fingerprint}
	if version > 0 {
		result.Version = version
		result.KeyringEntry = fmt.Sprintf("%d:%s", version, key)
	}

	if cmd.Bool("json") {
		if err := writeJSON(cmd, result); err != nil {
			return err
		}
	} else {
		w := out(cmd)
		_, _ = fmt.Fprintf(w, "key:           %s\n", key)
		_, _ = fmt.Fprintf(w, "fingerprint:   %s\n", fingerprint)
		if version > 0 {
			_, _ = fmt.Fprintf(w, "keyring entry: %s\n", result.KeyringEntry)
		}
	}
	_, err = fmt.Fprintf(errOut(cmd), "\nStore the key now in a safe place apart from the database backups (e.g. a vault or a password "+
		"manager with restricted access). Whoever has a backup and the key can read the notes; without the key the "+
		"encrypted notes are lost for good.\nThen confirm the escrow on every server with\n  "+
		"SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED=%s\nwhen this key is the active one. Keep the key as long as backups need it.\n", fingerprint)
	return err
}

// statusOutput is the JSON form of the status. It holds fingerprints, never keys.
type statusOutput struct {
	Mode          string             `json:"mode"`
	Keyring       keyringOutput      `json:"keyring"`
	KeyChecks     []keyCheckOutput   `json:"keyChecks"`
	BoardKeys     []boardKeysOutput  `json:"boardKeys"`
	Notes         notesOutput        `json:"notes"`
	Replicas      []replicaOutput    `json:"replicas"`
	LiveReplicas  int                `json:"liveReplicas"`
	ReplicasAgree bool               `json:"replicasAgree"`
	PlaintextLock plaintextLockState `json:"plaintextLock"`
}

type keyringOutput struct {
	Verified      bool     `json:"verified"`
	ActiveVersion uint32   `json:"activeVersion,omitempty"`
	Versions      []uint32 `json:"versions"`
}

type keyCheckOutput struct {
	Version            uint32 `json:"version"`
	State              string `json:"state"`
	StoredFingerprint  string `json:"storedFingerprint,omitempty"`
	KeyringFingerprint string `json:"keyringFingerprint,omitempty"`
}

type boardKeysOutput struct {
	Version           uint32     `json:"version"`
	BoardKeys         int        `json:"boardKeys"`
	OldestCreatedAt   time.Time  `json:"oldestCreatedAt"`
	OldestRewrappedAt *time.Time `json:"oldestRewrappedAt,omitempty"`
	Active            bool       `json:"active"`
	InKeyring         bool       `json:"inKeyring"`
}

type notesOutput struct {
	Plaintext int `json:"plaintext"`
	Encrypted int `json:"encrypted"`
}

type replicaOutput struct {
	InstanceID    string    `json:"instanceId"`
	Release       string    `json:"release"`
	Mode          string    `json:"mode"`
	Fingerprint   *string   `json:"fingerprint,omitempty"`
	ActiveVersion *uint32   `json:"activeVersion,omitempty"`
	LastSeen      time.Time `json:"lastSeen"`
	Stale         bool      `json:"stale"`
}

type plaintextLockState struct {
	Constraint string `json:"constraint"`
	Present    bool   `json:"present"`
	Validated  bool   `json:"validated"`
}

func toStatusOutput(report contentkeys.StatusReport, lock notes.PlaintextLockState) statusOutput {
	result := statusOutput{
		Mode: string(report.Mode),
		Keyring: keyringOutput{
			Verified:      report.KeyringVerified,
			ActiveVersion: report.ActiveVersion,
			Versions:      append([]uint32{}, report.KeyringVersions...),
		},
		KeyChecks:     []keyCheckOutput{},
		BoardKeys:     []boardKeysOutput{},
		Notes:         notesOutput{Plaintext: report.PlaintextNotes, Encrypted: report.EncryptedNotes},
		Replicas:      []replicaOutput{},
		LiveReplicas:  report.LiveReplicas,
		ReplicasAgree: report.ReplicasAgree,
		PlaintextLock: plaintextLockState{Constraint: notes.PlaintextLockConstraint, Present: lock.Present, Validated: lock.Validated},
	}
	for _, c := range report.KeyChecks {
		result.KeyChecks = append(result.KeyChecks, keyCheckOutput{
			Version: c.Version, State: string(c.State), StoredFingerprint: c.StoredFingerprint, KeyringFingerprint: c.KeyringFingerprint,
		})
	}
	for _, k := range report.BoardKeys {
		result.BoardKeys = append(result.BoardKeys, boardKeysOutput{
			Version: k.Version, BoardKeys: k.BoardKeys, OldestCreatedAt: k.OldestCreatedAt, OldestRewrappedAt: k.OldestRewrappedAt,
			Active: k.Active, InKeyring: k.InKeyring,
		})
	}
	for _, r := range report.Replicas {
		result.Replicas = append(result.Replicas, replicaOutput{
			InstanceID: r.InstanceID, Release: r.Release, Mode: string(r.Mode), Fingerprint: r.Fingerprint,
			ActiveVersion: r.ActiveVersion, LastSeen: r.LastSeen, Stale: r.Stale,
		})
	}
	return result
}

func status(ctx context.Context, cmd *cli.Command) error {
	ring, err := contentkeys.LoadKeyring(keyConfig(cmd))
	if err != nil {
		return err
	}
	if ring != nil {
		defer ring.Close()
	}
	return withBackend(ctx, cmd, func(backend Backend) error {
		report, err := backend.Status(ctx, ring)
		if err != nil {
			return err
		}
		lock, err := backend.PlaintextLock(ctx)
		if err != nil {
			return err
		}
		result := toStatusOutput(report, lock)
		if cmd.Bool("json") {
			return writeJSON(cmd, result)
		}
		printStatus(out(cmd), result)
		return nil
	})
}

func joinVersions(versions []uint32) string {
	parts := make([]string, len(versions))
	for i, v := range versions {
		parts[i] = fmt.Sprint(v)
	}
	return strings.Join(parts, ", ")
}

func printStatus(w io.Writer, s statusOutput) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }
	p("mode:            %s\n", s.Mode)
	if s.Keyring.Verified {
		p("keyring:         active version %d, versions %s\n", s.Keyring.ActiveVersion, joinVersions(s.Keyring.Versions))
	} else {
		p("keyring:         not configured, the stored check values are not verified\n")
	}
	p("check values:\n")
	if len(s.KeyChecks) == 0 {
		p("  none stored\n")
	}
	for _, c := range s.KeyChecks {
		p("  version %d:     %s", c.Version, c.State)
		if c.StoredFingerprint != "" {
			p(", stored %s", c.StoredFingerprint)
		}
		if c.KeyringFingerprint != "" && c.KeyringFingerprint != c.StoredFingerprint {
			p(", keyring %s", c.KeyringFingerprint)
		}
		p("\n")
	}
	p("board keys:\n")
	if len(s.BoardKeys) == 0 {
		p("  none\n")
	}
	for _, k := range s.BoardKeys {
		p("  version %d:     %d board keys, oldest created %s", k.Version, k.BoardKeys, k.OldestCreatedAt.Format(time.RFC3339))
		if k.OldestRewrappedAt != nil {
			p(", oldest rewrap %s", k.OldestRewrappedAt.Format(time.RFC3339))
		}
		switch {
		case k.Active:
			p(", active")
		case s.Keyring.Verified && !k.InKeyring:
			p(", MISSING from the keyring")
		case s.Keyring.Verified:
			p(", rewrap pending")
		}
		p("\n")
	}
	p("notes:           %d plaintext, %d encrypted\n", s.Notes.Plaintext, s.Notes.Encrypted)
	switch {
	case s.PlaintextLock.Present && s.PlaintextLock.Validated:
		p("plaintext lock:  set (%s)\n", s.PlaintextLock.Constraint)
	case s.PlaintextLock.Present:
		p("plaintext lock:  set but not validated (%s), run `scrumlr encryption lock` again\n", s.PlaintextLock.Constraint)
	default:
		p("plaintext lock:  not set\n")
	}
	agree := "keyrings differ"
	if s.ReplicasAgree {
		agree = "keyrings agree"
	}
	p("replicas:        %d live, %s\n", s.LiveReplicas, agree)
	for _, r := range s.Replicas {
		p("  %s  release %s, mode %s", r.InstanceID, r.Release, r.Mode)
		if r.ActiveVersion != nil {
			p(", active version %d", *r.ActiveVersion)
		}
		if r.Fingerprint != nil {
			p(", fingerprint %s", *r.Fingerprint)
		}
		p(", last seen %s", r.LastSeen.Format(time.RFC3339))
		if r.Stale {
			p(" (stale)")
		}
		p("\n")
	}
	if s.Mode == string(contentkeys.ModeOn) && s.Notes.Plaintext > 0 {
		p("\n%d notes are still plaintext: run `scrumlr encryption migrate`.\n", s.Notes.Plaintext)
	}
}

// conversionOptions reads and checks the flags of migrate and decrypt.
func conversionOptions(cmd *cli.Command) (notes.ConversionOptions, error) {
	opts := notes.ConversionOptions{
		DryRun:           cmd.Bool("dry-run"),
		BatchSize:        int(cmd.Int("batch-size")),
		MaxRowsPerSecond: int(cmd.Int("max-rows-per-sec")),
		Workers:          int(cmd.Int("workers")),
	}
	switch {
	case opts.BatchSize < 1 || opts.BatchSize > notes.MaxConversionBatchSize:
		return opts, fmt.Errorf("--batch-size must be between 1 and %d", notes.MaxConversionBatchSize)
	case opts.Workers < 1 || opts.Workers > notes.MaxConversionWorkers:
		return opts, fmt.Errorf("--workers must be between 1 and %d", notes.MaxConversionWorkers)
	case opts.MaxRowsPerSecond < 0:
		return opts, errors.New("--max-rows-per-sec cannot be negative")
	}
	return opts, nil
}

// conversionOutput is the result of migrate and decrypt.
// Completed is false when the run stopped early (StoppedBy says why) or notes could not be converted (Failed).
type conversionOutput struct {
	Direction        string `json:"direction"`
	DryRun           bool   `json:"dryRun"`
	Completed        bool   `json:"completed"`
	StoppedBy        string `json:"stoppedBy,omitempty"`
	Boards           int    `json:"boards"`
	LockedBoards     int    `json:"lockedBoards"`
	DeletedBoards    int    `json:"deletedBoards"`
	Notes            int    `json:"notes"`
	Changed          int    `json:"changed"`
	Failed           int    `json:"failed"`
	Remaining        int    `json:"remaining"`
	BoardKeysDeleted int    `json:"boardKeysDeleted"`
}

func migrate(ctx context.Context, cmd *cli.Command) error {
	return convert(ctx, cmd, true)
}

func decrypt(ctx context.Context, cmd *cli.Command) error {
	return convert(ctx, cmd, false)
}

// convert runs migrate (encrypt) or decrypt.
func convert(ctx context.Context, cmd *cli.Command, encrypt bool) error {
	opts, err := conversionOptions(cmd)
	if err != nil {
		return err
	}
	keys := keyConfig(cmd)
	ring, err := requireKeyring(cmd)
	if err != nil {
		return err
	}
	ring.Close() // only checked here, the backend opens the keys itself

	direction, needed, verb := auditlog.EncryptionDirectionEncrypt, contentkeys.ModeOn, "encrypted"
	if !encrypt {
		direction, needed, verb = auditlog.EncryptionDirectionDecrypt, contentkeys.ModeDecrypt, "decrypted"
	}

	return withBackend(ctx, cmd, func(backend Backend) error {
		stored, err := backend.StoredMode(ctx)
		if err != nil {
			return err
		}
		if stored != needed {
			if encrypt {
				return fmt.Errorf("the stored content encryption mode is %s, but migrate needs mode on: roll out mode decrypt "+
					"to all servers, then mode on, and run migrate afterwards", stored)
			}
			return fmt.Errorf("the stored content encryption mode is %s, but decrypt needs mode decrypt: roll out mode "+
				"decrypt to all servers first", stored)
		}
		if !encrypt {
			lock, err := backend.PlaintextLock(ctx)
			if err != nil {
				return err
			}
			if lock.Present {
				return fmt.Errorf("the plaintext lock %s refuses plaintext note texts: run `scrumlr encryption unlock` first",
					notes.PlaintextLockConstraint)
			}
		}

		progress := errOut(cmd)
		opts.Progress = func(p notes.ConversionProgress) {
			_, _ = fmt.Fprintf(progress, "%s %d notes on %d boards so far\n", verb, p.Notes, p.Boards)
		}
		opts.Failure = func(f notes.ConversionFailure) {
			// the error names the note, never its text
			_, _ = fmt.Fprintf(progress, "note %s on board %s could not be %s: %v\n", f.Note, f.Board, verb, f.Err)
		}

		if !opts.DryRun {
			if err := backend.WriteAudit(ctx, auditlog.EncryptionMigrationStarted(direction, opts.Workers, opts.MaxRowsPerSecond)); err != nil {
				return fmt.Errorf("unable to record the start in the audit log, nothing was changed: %w", err)
			}
		}

		var result notes.ConversionResult
		var runErr error
		if encrypt {
			result, runErr = backend.EncryptNotes(ctx, keys, opts)
		} else {
			result, runErr = backend.DecryptNotes(ctx, keys, opts)
		}
		stoppedBy := ""
		if runErr != nil {
			stoppedBy = auditlog.EncryptionStoppedByError
			if ctx.Err() != nil {
				stoppedBy = auditlog.EncryptionStoppedByInterrupt
			}
		}

		deleted := 0
		var deleteErr error
		deleteKeys := !encrypt && cmd.Bool("delete-board-keys") && !opts.DryRun && runErr == nil &&
			result.Failed == 0 && result.Remaining == 0
		if deleteKeys {
			deleted, deleteErr = backend.DeleteBoardKeys(ctx, cmd.Duration("lock-timeout"))
		}

		output := conversionOutput{
			Direction: direction, DryRun: opts.DryRun, Completed: runErr == nil && result.Failed == 0, StoppedBy: stoppedBy,
			Boards: result.Boards, LockedBoards: result.LockedBoards, DeletedBoards: result.DeletedBoards, Notes: result.Notes,
			Changed: result.Changed, Failed: result.Failed, Remaining: result.Remaining, BoardKeysDeleted: deleted,
		}
		if !opts.DryRun {
			record(ctx, cmd, backend, auditlog.EncryptionMigrationFinished(auditlog.EncryptionMigrationFinishedDetails{
				Direction: direction, Completed: output.Completed, StoppedBy: stoppedBy, Boards: output.Boards,
				LockedBoards: output.LockedBoards, DeletedBoards: output.DeletedBoards, Notes: output.Notes,
				Changed: output.Changed, Failed: output.Failed, Remaining: output.Remaining, BoardKeysDeleted: deleted,
			}))
		}

		err = runErr
		switch {
		case err != nil:
		case result.Failed > 0:
			command := "migrate"
			if !encrypt {
				command = "decrypt"
			}
			err = fmt.Errorf("%d notes could not be %s, their ids are on the error output; fix the cause and run "+
				"`scrumlr encryption %s` again", result.Failed, verb, command)
		case deleteErr != nil:
			err = fmt.Errorf("all notes are decrypted, but the board keys were not deleted: %w; once the cause is resolved, "+
				"`scrumlr encryption decrypt --delete-board-keys` deletes them", deleteErr)
		}

		if cmd.Bool("json") {
			if jsonErr := writeJSON(cmd, output); jsonErr != nil {
				return errors.Join(err, jsonErr)
			}
		} else {
			printConversion(out(cmd), output, encrypt, cmd.Bool("delete-board-keys"), deleteErr != nil)
		}
		return err
	})
}

func printConversion(w io.Writer, o conversionOutput, encrypt, deleteKeysRequested, deleteFailed bool) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }
	verb, form, command := "encrypted", "plaintext", "migrate"
	if !encrypt {
		verb, form, command = "decrypted", "encrypted", "decrypt"
	}
	if o.DryRun {
		p("dry run: %d notes on %d boards would be %s, nothing was changed\n", o.Notes, o.Boards, verb)
		return
	}
	if o.StoppedBy != "" {
		p("stopped after %d %s notes on %d boards\n", o.Notes, verb, o.Boards)
	} else {
		p("%s %d notes on %d boards\n", verb, o.Notes, o.Boards)
	}
	if o.Changed > 0 {
		p("%d notes changed meanwhile and were skipped\n", o.Changed)
	}
	if o.LockedBoards > 0 {
		p("%d boards were held by another run and skipped\n", o.LockedBoards)
	}
	if o.DeletedBoards > 0 {
		p("%d boards were deleted meanwhile and skipped\n", o.DeletedBoards)
	}
	if o.Failed > 0 {
		p("%d notes could not be %s, their ids are on the error output\n", o.Failed, verb)
	}
	if o.StoppedBy != "" {
		p("run `scrumlr encryption %s` again to continue\n", command)
		return
	}
	p("%d notes remain %s\n", o.Remaining, form)
	switch {
	case o.Remaining > 0:
		p("run `scrumlr encryption %s` again to convert them\n", command)
	case encrypt:
		p("all notes are encrypted. Optionally refuse plaintext from now on with `scrumlr encryption lock`. Old plaintext " +
			"stays in dead tuples until VACUUM and in WAL archives and backups until their retention ends.\n")
	case deleteFailed:
		p("all notes are decrypted, but the board keys were not deleted; the reason follows as error\n")
	case o.BoardKeysDeleted > 0:
		p("deleted %d board keys; the servers can now be switched to mode off\n", o.BoardKeysDeleted)
	case !deleteKeysRequested:
		p("the board keys are kept; before switching to mode off run `scrumlr encryption decrypt --delete-board-keys`\n")
	}
}

type rewrapOutput struct {
	DryRun    bool           `json:"dryRun"`
	Rewrapped int            `json:"rewrapped"`
	Skipped   int            `json:"skipped"`
	Remaining int            `json:"remaining"`
	ByVersion map[uint32]int `json:"byVersion"`
}

func rewrap(ctx context.Context, cmd *cli.Command) error {
	batchSize := int(cmd.Int("batch-size"))
	maxPerSecond := int(cmd.Int("max-rows-per-sec"))
	if batchSize < 1 {
		return errors.New("--batch-size must be at least 1")
	}
	if maxPerSecond < 0 {
		return errors.New("--max-rows-per-sec cannot be negative")
	}
	ring, err := requireKeyring(cmd)
	if err != nil {
		return err
	}
	defer ring.Close()

	return withBackend(ctx, cmd, func(backend Backend) error {
		dryRun := cmd.Bool("dry-run")
		result, err := backend.Rewrap(ctx, ring, contentkeys.RewrapOptions{BatchSize: batchSize, DryRun: dryRun, MaxPerSecond: maxPerSecond})
		// a dry run changes nothing; a stopped run is recorded when it wrapped board keys anew
		if !dryRun && (err == nil || result.Rewrapped > 0) {
			record(ctx, cmd, backend, auditlog.EncryptionRewrapped(auditlog.EncryptionRewrappedDetails{
				ActiveVersion: ring.ActiveVersion(), Completed: err == nil, Rewrapped: result.Rewrapped,
				Skipped: result.Skipped, Remaining: result.Remaining,
			}))
		}
		if err != nil {
			if result.Rewrapped > 0 || result.Skipped > 0 {
				_, _ = fmt.Fprintf(errOut(cmd), "stopped after %d rewrapped and %d skipped board keys; run rewrap again to continue\n",
					result.Rewrapped, result.Skipped)
			}
			return err
		}
		output := rewrapOutput{DryRun: dryRun, Rewrapped: result.Rewrapped, Skipped: result.Skipped, Remaining: result.Remaining,
			ByVersion: result.ByVersion}
		if output.ByVersion == nil {
			output.ByVersion = map[uint32]int{}
		}
		if cmd.Bool("json") {
			return writeJSON(cmd, output)
		}
		printRewrap(out(cmd), output)
		return nil
	})
}

func printRewrap(w io.Writer, o rewrapOutput) {
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }
	versions := make([]uint32, 0, len(o.ByVersion))
	for v := range o.ByVersion {
		versions = append(versions, v)
	}
	slices.Sort(versions)
	var from []string
	total := 0
	for _, v := range versions {
		from = append(from, fmt.Sprintf("version %d: %d", v, o.ByVersion[v]))
		total += o.ByVersion[v]
	}
	if o.DryRun {
		p("dry run: %d board keys would be rewrapped with the active key", total)
	} else {
		p("rewrapped %d board keys with the active key", o.Rewrapped)
	}
	if len(from) > 0 {
		p(" (from %s)", strings.Join(from, ", "))
	}
	p("\n")
	if o.Skipped > 0 {
		p("%d board keys changed meanwhile and were skipped\n", o.Skipped)
	}
	p("%d board keys are not wrapped with the active key\n", o.Remaining)
	p("Next: check `scrumlr encryption status`. Remove an old key version from the keyring only when no board key uses " +
		"it and no live replica has it active; destroy it only after the retention of the backups that need it.\n")
}

type lockOutput struct {
	Constraint string `json:"constraint"`
	Changed    bool   `json:"changed"`
}

func lock(ctx context.Context, cmd *cli.Command) error {
	return withBackend(ctx, cmd, func(backend Backend) error {
		stored, err := backend.StoredMode(ctx)
		if err != nil {
			return err
		}
		if stored != contentkeys.ModeOn {
			return fmt.Errorf("the stored content encryption mode is %s, but the plaintext lock needs mode on: servers in "+
				"other modes write plaintext notes", stored)
		}
		replicas, err := backend.Replicas(ctx)
		if err != nil {
			return err
		}
		// a replica that still runs in mode off or decrypt would fail on every write of a note once the lock is set
		if i := slices.IndexFunc(replicas, func(r contentkeys.ReplicaStatus) bool {
			return !r.Stale && r.Mode != contentkeys.ModeOn
		}); i >= 0 {
			return fmt.Errorf("replica %s still runs in mode %s and writes plaintext notes; roll out mode on to all servers "+
				"before setting the plaintext lock", replicas[i].InstanceID, replicas[i].Mode)
		}
		changed, err := backend.LockPlaintext(ctx, cmd.Duration("lock-timeout"))
		if errors.Is(err, notes.ErrPlaintextNotesRemain) {
			return fmt.Errorf("%w: run `scrumlr encryption migrate` until no plaintext note remains", err)
		}
		if err != nil {
			return err
		}
		if changed {
			record(ctx, cmd, backend, auditlog.EncryptionLocked(notes.PlaintextLockConstraint))
		}
		if cmd.Bool("json") {
			return writeJSON(cmd, lockOutput{Constraint: notes.PlaintextLockConstraint, Changed: changed})
		}
		if changed {
			_, err = fmt.Fprintf(out(cmd), "plaintext lock %s set: the database refuses plaintext note texts. Run "+
				"`scrumlr encryption unlock` before switching to mode decrypt.\n", notes.PlaintextLockConstraint)
		} else {
			_, err = fmt.Fprintf(out(cmd), "plaintext lock %s is already set\n", notes.PlaintextLockConstraint)
		}
		return err
	})
}

func unlock(ctx context.Context, cmd *cli.Command) error {
	return withBackend(ctx, cmd, func(backend Backend) error {
		removed, err := backend.UnlockPlaintext(ctx, cmd.Duration("lock-timeout"))
		if err != nil {
			return err
		}
		if removed {
			record(ctx, cmd, backend, auditlog.EncryptionUnlocked(notes.PlaintextLockConstraint))
		}
		if cmd.Bool("json") {
			return writeJSON(cmd, lockOutput{Constraint: notes.PlaintextLockConstraint, Changed: removed})
		}
		if removed {
			_, err = fmt.Fprintf(out(cmd), "plaintext lock %s removed: plaintext note texts are allowed again\n", notes.PlaintextLockConstraint)
		} else {
			_, err = fmt.Fprintf(out(cmd), "plaintext lock %s was not set\n", notes.PlaintextLockConstraint)
		}
		return err
	})
}
