package encryption

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/contentkeys"
	"scrumlr.io/server/notes"
)

// result is the output of a command run.
type result struct {
	out    string
	errOut string
	err    error
}

// all is everything the command printed.
func (r result) all() string {
	return r.out + r.errOut
}

// run runs "scrumlr <args...>" with the encryption command against backend. A nil backend fails the test when the
// command opens one. The root command has the key flags of the server, so they can be given before "encryption".
func run(t *testing.T, backend Backend, args ...string) result {
	t.Helper()
	return runWithContext(t, context.Background(), backend, args...)
}

// runWithContext is run with the context of the caller, e.g. one that is cancelled like by SIGINT.
func runWithContext(t *testing.T, ctx context.Context, backend Backend, args ...string) result {
	t.Helper()
	original := newBackend
	t.Cleanup(func() { newBackend = original })
	newBackend = func(context.Context, *cli.Command) (Backend, error) {
		if backend == nil {
			t.Fatalf("the command must not open the database")
		}
		return backend, nil
	}

	var out, errOut bytes.Buffer
	root := &cli.Command{
		Name:           "scrumlr",
		Writer:         &out,
		ErrWriter:      &errOut,
		ExitErrHandler: func(context.Context, *cli.Command, error) {}, // never call os.Exit in tests
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "database"},
			&cli.StringFlag{Name: "content-encryption"},
			&cli.StringFlag{Name: "content-encryption-keys"},
			&cli.StringFlag{Name: "content-encryption-keys-file"},
			&cli.StringFlag{Name: "content-encryption-active-key"},
			&cli.StringFlag{Name: "content-key-escrow-confirmed"},
		},
		Commands: []*cli.Command{Command()},
	}
	err := root.Run(ctx, append([]string{"scrumlr"}, args...))
	return result{out: out.String(), errOut: errOut.String(), err: err}
}

// newBackendMock returns a backend that may be closed.
func newBackendMock(t *testing.T) *MockBackend {
	t.Helper()
	backend := NewMockBackend(t)
	backend.EXPECT().Close().Return(nil).Maybe()
	return backend
}

// testKey is a generated keyring with one version.
type testKey struct {
	key, fingerprint string
}

func newTestKey(t *testing.T) testKey {
	t.Helper()
	key, fingerprint, err := contentcrypto.GenerateKey()
	require.NoError(t, err)
	return testKey{key: key, fingerprint: fingerprint}
}

// flags are the global key flags with this key as version 1.
func (k testKey) flags() []string {
	return []string{"--content-encryption-keys", "1:" + k.key, "--content-encryption-active-key", "1"}
}

// assertNoKeyMaterial fails when any 12 characters of the key appear in the output.
func assertNoKeyMaterial(t *testing.T, r result, keys ...testKey) {
	t.Helper()
	for _, k := range keys {
		key := strings.TrimRight(k.key, "=")
		for i := 0; i+12 <= len(key); i++ {
			if strings.Contains(r.all(), key[i:i+12]) {
				t.Fatalf("the output contains key material")
			}
		}
	}
}

func args(prefix []string, rest ...string) []string {
	return append(append([]string{}, prefix...), rest...)
}

// entryWith matches an audit entry of the action.
func entryWith(action auditlog.Action) any {
	return mock.MatchedBy(func(e auditlog.Entry) bool { return e.Action == action })
}

func TestCommand_ProvidesAllSubCommands(t *testing.T) {
	command := Command()

	assert.Equal(t, "encryption", command.Name)
	for _, name := range []string{"keygen", "status", "migrate", "decrypt", "rewrap", "lock", "unlock"} {
		sub := command.Command(name)
		if assert.NotNil(t, sub, "missing sub command %q", name) {
			assert.NotNil(t, sub.Action, "sub command %q has no action", name)
		}
	}
}

func TestKeygen_PrintsANewKeyWithItsFingerprintWithoutADatabase(t *testing.T) {
	r := run(t, nil, "encryption", "keygen", "--json")

	require.NoError(t, r.err)
	var printed struct {
		Key          string `json:"key"`
		Fingerprint  string `json:"fingerprint"`
		KeyringEntry string `json:"keyringEntry"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.out), &printed), "--json prints only JSON on the output")
	raw, err := base64.StdEncoding.DecodeString(printed.Key)
	require.NoError(t, err)
	assert.Len(t, raw, 32)
	ring, err := contentcrypto.ParseKeyring("1:"+printed.Key, "")
	require.NoError(t, err)
	t.Cleanup(ring.Close)
	fingerprint, err := ring.Fingerprint(1)
	require.NoError(t, err)
	assert.Equal(t, fingerprint, printed.Fingerprint, "the fingerprint is the one the server checks")
	assert.Empty(t, printed.KeyringEntry, "without a version there is no keyring entry")
}

func TestKeygen_WithAVersionPrintsAReadyKeyringEntry(t *testing.T) {
	r := run(t, nil, "encryption", "keygen", "--version", "3", "--json")

	require.NoError(t, r.err)
	var printed struct {
		Key          string `json:"key"`
		Version      uint32 `json:"version"`
		KeyringEntry string `json:"keyringEntry"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.out), &printed))
	assert.Equal(t, uint32(3), printed.Version)
	assert.Equal(t, "3:"+printed.Key, printed.KeyringEntry)
	ring, err := contentcrypto.ParseKeyring(printed.KeyringEntry, "3")
	require.NoError(t, err, "the entry can be used in the keyring as it is")
	ring.Close()
}

func TestKeygen_TellsHowToStoreAndConfirmTheKey(t *testing.T) {
	r := run(t, nil, "encryption", "keygen", "--version", "2")

	require.NoError(t, r.err)
	assert.Contains(t, r.all(), "SCRUMLR_CONTENT_KEY_ESCROW_CONFIRMED=")
	assert.Contains(t, r.all(), "2:")
	assert.Contains(t, strings.ToLower(r.all()), "backups", "the key is kept apart from the database backups")
}

func TestKeygen_CreatesADifferentKeyEachTime(t *testing.T) {
	first := run(t, nil, "encryption", "keygen", "--json")
	second := run(t, nil, "encryption", "keygen", "--json")

	require.NoError(t, first.err)
	require.NoError(t, second.err)
	assert.NotEqual(t, first.out, second.out)
}

func TestKeygen_RefusesVersionZero(t *testing.T) {
	r := run(t, nil, "encryption", "keygen", "--version", "0")

	assert.Error(t, r.err)
}

func statusReport(k testKey) contentkeys.StatusReport {
	created := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	return contentkeys.StatusReport{
		Mode:            contentkeys.ModeOn,
		KeyringVerified: true,
		ActiveVersion:   1,
		KeyringVersions: []uint32{1},
		BoardKeys:       []contentkeys.KEKVersionStatus{{Version: 1, BoardKeys: 12, OldestCreatedAt: created, Active: true, InKeyring: true}},
		KeyChecks: []contentkeys.KeyCheckStatus{{
			Version: 1, State: contentkeys.KeyCheckMatches, StoredFingerprint: k.fingerprint, KeyringFingerprint: k.fingerprint,
		}},
		PlaintextNotes: 3,
		EncryptedNotes: 40,
		Replicas: []contentkeys.ReplicaStatus{{
			InstanceID: "scrumlr-backend-0", Release: "v4.2.0", Mode: contentkeys.ModeOn, Fingerprint: &k.fingerprint,
			ActiveVersion: new(uint32(1)), LastSeen: created,
		}},
		LiveReplicas:  1,
		ReplicasAgree: true,
	}
}

func TestStatus_ReportsModeKeysNotesReplicasAndLock(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().Status(mock.Anything, mock.MatchedBy(func(ring *contentcrypto.Keyring) bool {
		return ring != nil && ring.ActiveVersion() == 1
	})).Return(statusReport(k), nil)
	backend.EXPECT().PlaintextLock(mock.Anything).Return(notes.PlaintextLockState{Present: true, Validated: true}, nil)

	r := run(t, backend, args(k.flags(), "encryption", "status")...)

	require.NoError(t, r.err)
	for _, expected := range []string{"on", k.fingerprint, "12", "40", "scrumlr-backend-0", "v4.2.0", "matches"} {
		assert.Contains(t, r.out, expected)
	}
	assert.Contains(t, strings.ToLower(r.out), "lock")
	assertNoKeyMaterial(t, r, k)
}

func TestStatus_JSONHasTheWholeReport(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().Status(mock.Anything, mock.Anything).Return(statusReport(k), nil)
	backend.EXPECT().PlaintextLock(mock.Anything).Return(notes.PlaintextLockState{Present: true}, nil)

	r := run(t, backend, args(k.flags(), "encryption", "status", "--json")...)

	require.NoError(t, r.err)
	var printed struct {
		Mode  string `json:"mode"`
		Notes struct {
			Plaintext int `json:"plaintext"`
			Encrypted int `json:"encrypted"`
		} `json:"notes"`
		BoardKeys []struct {
			Version   uint32 `json:"version"`
			BoardKeys int    `json:"boardKeys"`
		} `json:"boardKeys"`
		KeyChecks []struct {
			Version uint32 `json:"version"`
			State   string `json:"state"`
		} `json:"keyChecks"`
		Replicas []struct {
			InstanceID string `json:"instanceId"`
		} `json:"replicas"`
		ReplicasAgree bool `json:"replicasAgree"`
		PlaintextLock struct {
			Present   bool `json:"present"`
			Validated bool `json:"validated"`
		} `json:"plaintextLock"`
	}
	require.NoError(t, json.Unmarshal([]byte(r.out), &printed))
	assert.Equal(t, "on", printed.Mode)
	assert.Equal(t, 3, printed.Notes.Plaintext)
	assert.Equal(t, 40, printed.Notes.Encrypted)
	require.Len(t, printed.BoardKeys, 1)
	assert.Equal(t, 12, printed.BoardKeys[0].BoardKeys)
	require.Len(t, printed.KeyChecks, 1)
	assert.Equal(t, "matches", printed.KeyChecks[0].State)
	require.Len(t, printed.Replicas, 1)
	assert.Equal(t, "scrumlr-backend-0", printed.Replicas[0].InstanceID)
	assert.True(t, printed.ReplicasAgree)
	assert.True(t, printed.PlaintextLock.Present)
	assert.False(t, printed.PlaintextLock.Validated)
	assertNoKeyMaterial(t, r, k)
}

func TestStatus_WithoutKeysReportsWithoutVerifying(t *testing.T) {
	backend := newBackendMock(t)
	backend.EXPECT().Status(mock.Anything, (*contentcrypto.Keyring)(nil)).Return(contentkeys.StatusReport{Mode: contentkeys.ModeOff}, nil)
	backend.EXPECT().PlaintextLock(mock.Anything).Return(notes.PlaintextLockState{}, nil)

	r := run(t, backend, "encryption", "status")

	require.NoError(t, r.err)
	assert.Contains(t, strings.ToLower(r.out), "not verified")
}

func TestStatus_RefusesABrokenKeyringWithoutShowingIt(t *testing.T) {
	r := run(t, nil, "--content-encryption-keys", "1:bm90IGEga2V5IG9mIDMyIGJ5dGVz", "encryption", "status")

	assert.ErrorIs(t, r.err, contentcrypto.ErrInvalidKeyring)
	assert.NotContains(t, r.all(), "bm90IGEga2V5IG9mIDMyIGJ5dGVz")
}

func TestMigrate_RefusesUnlessTheStoredModeIsOn(t *testing.T) {
	k := newTestKey(t)
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOff, contentkeys.ModeDecrypt} {
		t.Run(string(mode), func(t *testing.T) {
			backend := newBackendMock(t)
			backend.EXPECT().StoredMode(mock.Anything).Return(mode, nil)
			// no EncryptNotes and no audit entry expected

			r := run(t, backend, args(k.flags(), "encryption", "migrate")...)

			require.Error(t, r.err)
			assert.Contains(t, r.err.Error(), string(mode))
			assert.Contains(t, r.err.Error(), "mode on")
		})
	}
}

func TestMigrate_NeedsTheKeys(t *testing.T) {
	r := run(t, nil, "encryption", "migrate")

	assert.ErrorIs(t, r.err, contentkeys.ErrKeyringRequired)
}

func TestMigrate_EncryptsWithTheOptionsAndRecordsStartAndEnd(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	var recorded []auditlog.Entry
	backend.EXPECT().WriteAudit(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, e auditlog.Entry) error {
		recorded = append(recorded, e)
		return nil
	}).Times(2)
	backend.EXPECT().EncryptNotes(mock.Anything,
		mock.MatchedBy(func(cfg contentkeys.Config) bool { return cfg.Keys == "1:"+k.key && cfg.ActiveVersion == "1" }),
		mock.MatchedBy(func(o notes.ConversionOptions) bool {
			return !o.DryRun && o.Workers == 3 && o.BatchSize == 200 && o.MaxRowsPerSecond == 1000
		})).
		RunAndReturn(func(_ context.Context, _ contentkeys.Config, o notes.ConversionOptions) (notes.ConversionResult, error) {
			require.Len(t, recorded, 1, "the start is recorded before a note is touched")
			o.Progress(notes.ConversionProgress{Boards: 1, Notes: 4})
			return notes.ConversionResult{Boards: 2, LockedBoards: 1, Notes: 5, Changed: 1, Remaining: 3}, nil
		})

	r := run(t, backend, args(k.flags(), "encryption", "migrate", "--workers", "3", "--batch-size", "200", "--max-rows-per-sec", "1000")...)

	require.NoError(t, r.err)
	require.Len(t, recorded, 2)
	assert.Equal(t, auditlog.EncryptionMigrationStarted(auditlog.EncryptionDirectionEncrypt, 3, 1000), recorded[0])
	assert.Equal(t, auditlog.EncryptionMigrationFinished(auditlog.EncryptionMigrationFinishedDetails{
		Direction: auditlog.EncryptionDirectionEncrypt, Completed: true, Boards: 2, LockedBoards: 1, Notes: 5, Changed: 1, Remaining: 3,
	}), recorded[1])
	assert.Contains(t, r.out, "encrypted 5 notes on 2 boards\n")
	assert.Contains(t, r.out, "1 notes changed meanwhile and were skipped\n")
	assert.Contains(t, r.out, "1 boards were held by another run and skipped\n")
	assert.Contains(t, r.out, "3 notes remain plaintext\n")
	assert.Contains(t, r.out, "run `scrumlr encryption migrate` again to convert them\n")
	assert.Equal(t, "encrypted 4 notes on 1 boards so far\n", r.errOut, "only the progress goes to the error output")
	assertNoKeyMaterial(t, r, k)
}

func TestMigrate_JSONReportsTheCounters(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().WriteAudit(mock.Anything, mock.Anything).Return(nil)
	backend.EXPECT().EncryptNotes(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ contentkeys.Config, o notes.ConversionOptions) (notes.ConversionResult, error) {
			o.Progress(notes.ConversionProgress{Boards: 1, Notes: 2})
			return notes.ConversionResult{Boards: 2, Notes: 7}, nil
		})

	r := run(t, backend, args(k.flags(), "encryption", "migrate", "--json")...)

	require.NoError(t, r.err)
	assert.JSONEq(t, `{"direction":"encrypt","dryRun":false,"completed":true,"boards":2,"lockedBoards":0,"deletedBoards":0,`+
		`"notes":7,"changed":0,"failed":0,"remaining":0,"boardKeysDeleted":0}`, r.out)
}

func TestMigrate_DryRunRecordsNothing(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().EncryptNotes(mock.Anything, mock.Anything, mock.MatchedBy(func(o notes.ConversionOptions) bool { return o.DryRun })).
		Return(notes.ConversionResult{Boards: 2, Notes: 9, Remaining: 9}, nil)

	r := run(t, backend, args(k.flags(), "encryption", "migrate", "--dry-run")...)

	require.NoError(t, r.err)
	assert.Contains(t, strings.ToLower(r.out), "dry run")
	assert.Contains(t, r.out, "9")
}

func TestMigrate_RecordsAnIncompleteRunAndFails(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionMigrationStarted)).Return(nil)
	backend.EXPECT().WriteAudit(mock.Anything, mock.MatchedBy(func(e auditlog.Entry) bool {
		d, ok := e.Details.(auditlog.EncryptionMigrationFinishedDetails)
		return e.Action == auditlog.ActionEncryptionMigrationFinished && ok && !d.Completed && d.Notes == 4 &&
			d.StoppedBy == auditlog.EncryptionStoppedByError
	})).Return(nil)
	backend.EXPECT().EncryptNotes(mock.Anything, mock.Anything, mock.Anything).
		Return(notes.ConversionResult{Boards: 1, Notes: 4}, errors.New("connection reset"))

	r := run(t, backend, args(k.flags(), "encryption", "migrate")...)

	require.Error(t, r.err)
	assert.Contains(t, r.err.Error(), "connection reset")
	assert.Contains(t, r.out, "4", "the work done so far is reported")
}

func TestMigrate_DoesNotStartWhenTheStartCannotBeRecorded(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().WriteAudit(mock.Anything, mock.Anything).Return(errors.New("audit log unavailable"))

	r := run(t, backend, args(k.flags(), "encryption", "migrate")...)

	require.Error(t, r.err)
	assert.Contains(t, r.err.Error(), "audit log unavailable")
}

func TestMigrate_WarnsWhenTheEndCannotBeRecorded(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionMigrationStarted)).Return(nil)
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionMigrationFinished)).Return(errors.New("audit log unavailable"))
	backend.EXPECT().EncryptNotes(mock.Anything, mock.Anything, mock.Anything).Return(notes.ConversionResult{Boards: 1, Notes: 1}, nil)

	r := run(t, backend, args(k.flags(), "encryption", "migrate")...)

	require.NoError(t, r.err, "the notes are encrypted, so the run succeeded")
	assert.Contains(t, r.errOut, "audit log")
}

func TestMigrate_RefusesInvalidOptions(t *testing.T) {
	k := newTestKey(t)
	for name, flags := range map[string][]string{
		"no worker":             {"--workers", "0"},
		"batches above 500":     {"--batch-size", "501"},
		"empty batches":         {"--batch-size", "0"},
		"negative rate":         {"--max-rows-per-sec", "-1"},
		"negative worker count": {"--workers", "-2"},
		"more than 32 workers":  {"--workers", "33"},
	} {
		t.Run(name, func(t *testing.T) {
			r := run(t, nil, args(k.flags(), append([]string{"encryption", "migrate"}, flags...)...)...)

			assert.Error(t, r.err)
		})
	}
}

func TestDecrypt_RefusesUnlessTheStoredModeIsDecrypt(t *testing.T) {
	k := newTestKey(t)
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOff, contentkeys.ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			backend := newBackendMock(t)
			backend.EXPECT().StoredMode(mock.Anything).Return(mode, nil)

			r := run(t, backend, args(k.flags(), "encryption", "decrypt")...)

			require.Error(t, r.err)
			assert.Contains(t, r.err.Error(), "mode decrypt")
		})
	}
}

func TestDecrypt_RefusesWhileThePlaintextLockIsSet(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeDecrypt, nil)
	backend.EXPECT().PlaintextLock(mock.Anything).Return(notes.PlaintextLockState{Present: true, Validated: true}, nil)

	r := run(t, backend, args(k.flags(), "encryption", "decrypt")...)

	require.Error(t, r.err)
	assert.Contains(t, r.err.Error(), "scrumlr encryption unlock")
}

func decryptBackend(t *testing.T, result notes.ConversionResult) *MockBackend {
	t.Helper()
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeDecrypt, nil)
	backend.EXPECT().PlaintextLock(mock.Anything).Return(notes.PlaintextLockState{}, nil)
	backend.EXPECT().DecryptNotes(mock.Anything, mock.Anything, mock.Anything).Return(result, nil)
	return backend
}

func TestDecrypt_KeepsTheBoardKeysWithoutTheOption(t *testing.T) {
	k := newTestKey(t)
	backend := decryptBackend(t, notes.ConversionResult{Boards: 2, Notes: 8})
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionMigrationStarted)).Return(nil)
	backend.EXPECT().WriteAudit(mock.Anything, mock.MatchedBy(func(e auditlog.Entry) bool {
		d, ok := e.Details.(auditlog.EncryptionMigrationFinishedDetails)
		return ok && d.Direction == auditlog.EncryptionDirectionDecrypt && d.Completed && d.Notes == 8 && d.BoardKeysDeleted == 0
	})).Return(nil)
	// no DeleteBoardKeys expected

	r := run(t, backend, args(k.flags(), "encryption", "decrypt")...)

	require.NoError(t, r.err)
	assert.Contains(t, r.out, "8")
	assert.Contains(t, r.out, "--delete-board-keys", "the operator learns how to remove the board keys before mode off")
	assertNoKeyMaterial(t, r, k)
}

func TestDecrypt_DeletesTheBoardKeysWhenNothingIsEncryptedAnyMore(t *testing.T) {
	k := newTestKey(t)
	backend := decryptBackend(t, notes.ConversionResult{Boards: 2, Notes: 8})
	backend.EXPECT().DeleteBoardKeys(mock.Anything, 2*time.Second).Return(2, nil)
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionMigrationStarted)).Return(nil)
	backend.EXPECT().WriteAudit(mock.Anything, mock.MatchedBy(func(e auditlog.Entry) bool {
		d, ok := e.Details.(auditlog.EncryptionMigrationFinishedDetails)
		return ok && d.BoardKeysDeleted == 2
	})).Return(nil)

	r := run(t, backend, args(k.flags(), "encryption", "decrypt", "--delete-board-keys", "--lock-timeout", "2s", "--json")...)

	require.NoError(t, r.err)
	assert.JSONEq(t, `{"direction":"decrypt","dryRun":false,"completed":true,"boards":2,"lockedBoards":0,"deletedBoards":0,`+
		`"notes":8,"changed":0,"failed":0,"remaining":0,"boardKeysDeleted":2}`, r.out)
}

func TestDecrypt_ReportsARefusedDeletionApartFromTheFinishedDecryption(t *testing.T) {
	k := newTestKey(t)
	backend := decryptBackend(t, notes.ConversionResult{Boards: 1, Notes: 2})
	backend.EXPECT().DeleteBoardKeys(mock.Anything, notes.DefaultLockTimeout).
		Return(0, fmt.Errorf("%w: replica scrumlr-backend-1 reported mode on 40 seconds ago", notes.ErrReplicaInModeOn))
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionMigrationStarted)).Return(nil)
	backend.EXPECT().WriteAudit(mock.Anything, mock.MatchedBy(func(e auditlog.Entry) bool {
		d, ok := e.Details.(auditlog.EncryptionMigrationFinishedDetails)
		return ok && d.Completed && d.Notes == 2 && d.BoardKeysDeleted == 0
	})).Return(nil)

	r := run(t, backend, args(k.flags(), "encryption", "decrypt", "--delete-board-keys")...)

	require.Error(t, r.err, "the requested deletion did not happen")
	assert.ErrorIs(t, r.err, notes.ErrReplicaInModeOn)
	assert.Contains(t, r.err.Error(), "scrumlr-backend-1")
	assert.Contains(t, r.out, "decrypted 2 notes on 1 boards\n")
	assert.Contains(t, r.out, "all notes are decrypted, but the board keys were not deleted")
	assert.NotContains(t, r.out, "again to continue", "the decryption itself is complete")
}

func TestDecrypt_KeepsTheBoardKeysWhileEncryptedNotesRemain(t *testing.T) {
	k := newTestKey(t)
	backend := decryptBackend(t, notes.ConversionResult{Boards: 2, LockedBoards: 1, Notes: 8, Remaining: 3})
	backend.EXPECT().WriteAudit(mock.Anything, mock.Anything).Return(nil)
	// no DeleteBoardKeys expected

	r := run(t, backend, args(k.flags(), "encryption", "decrypt", "--delete-board-keys")...)

	require.NoError(t, r.err)
	assert.Contains(t, r.out, "3")
}

func TestDecrypt_DryRunDeletesNothing(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeDecrypt, nil)
	backend.EXPECT().PlaintextLock(mock.Anything).Return(notes.PlaintextLockState{}, nil)
	backend.EXPECT().DecryptNotes(mock.Anything, mock.Anything, mock.MatchedBy(func(o notes.ConversionOptions) bool { return o.DryRun })).
		Return(notes.ConversionResult{Boards: 1, Notes: 2, Remaining: 2}, nil)

	r := run(t, backend, args(k.flags(), "encryption", "decrypt", "--dry-run", "--delete-board-keys")...)

	require.NoError(t, r.err)
	assert.Contains(t, strings.ToLower(r.out), "dry run")
}

func TestRewrap_PassesTheOptionsAndReportsTheResult(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().Rewrap(mock.Anything,
		mock.MatchedBy(func(ring *contentcrypto.Keyring) bool { return ring != nil && ring.ActiveVersion() == 1 }),
		contentkeys.RewrapOptions{BatchSize: 100, DryRun: true, MaxPerSecond: 50}).
		Return(contentkeys.RewrapResult{Rewrapped: 0, Skipped: 1, Remaining: 6, ByVersion: map[uint32]int{2: 6}}, nil)

	r := run(t, backend, args(k.flags(), "encryption", "rewrap", "--dry-run", "--batch-size", "100", "--max-rows-per-sec", "50")...)

	require.NoError(t, r.err)
	assert.Contains(t, r.out, "6")
	assert.Contains(t, r.out, "scrumlr encryption status", "the next step is to check the status")
	assertNoKeyMaterial(t, r, k)
}

func TestRewrap_JSON(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().Rewrap(mock.Anything, mock.Anything, contentkeys.RewrapOptions{BatchSize: contentkeys.DefaultRewrapBatchSize}).
		Return(contentkeys.RewrapResult{Rewrapped: 4, Remaining: 0, ByVersion: map[uint32]int{1: 4}}, nil)
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionRewrapped)).Return(nil)

	r := run(t, backend, args(k.flags(), "encryption", "rewrap", "--json")...)

	require.NoError(t, r.err)
	assert.JSONEq(t, `{"dryRun":false,"rewrapped":4,"skipped":0,"remaining":0,"byVersion":{"1":4}}`, r.out)
}

func TestRewrap_NeedsTheKeys(t *testing.T) {
	r := run(t, nil, "encryption", "rewrap")

	assert.ErrorIs(t, r.err, contentkeys.ErrKeyringRequired)
}

func TestRewrap_ReturnsTheReasonItStopped(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().Rewrap(mock.Anything, mock.Anything, mock.Anything).
		Return(contentkeys.RewrapResult{ByVersion: map[uint32]int{}}, fmt.Errorf("rewrap: %w", contentkeys.ErrRolloutIncomplete))

	r := run(t, backend, args(k.flags(), "encryption", "rewrap")...)

	assert.ErrorIs(t, r.err, contentkeys.ErrRolloutIncomplete)
}

func TestLock_RefusesUnlessTheStoredModeIsOn(t *testing.T) {
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOff, contentkeys.ModeDecrypt} {
		t.Run(string(mode), func(t *testing.T) {
			backend := newBackendMock(t)
			backend.EXPECT().StoredMode(mock.Anything).Return(mode, nil)

			r := run(t, backend, "encryption", "lock")

			require.Error(t, r.err)
			assert.Contains(t, r.err.Error(), "mode on")
		})
	}
}

func TestLock_RefusesWhileALiveReplicaWritesPlaintext(t *testing.T) {
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOff, contentkeys.ModeDecrypt} {
		t.Run(string(mode), func(t *testing.T) {
			backend := newBackendMock(t)
			backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
			backend.EXPECT().Replicas(mock.Anything).Return([]contentkeys.ReplicaStatus{
				{InstanceID: "scrumlr-backend-0", Mode: contentkeys.ModeOn},
				{InstanceID: "scrumlr-backend-1", Mode: mode},
			}, nil)
			// no LockPlaintext expected

			r := run(t, backend, "encryption", "lock")

			require.Error(t, r.err)
			assert.Contains(t, r.err.Error(), "scrumlr-backend-1")
			assert.Contains(t, r.err.Error(), string(mode))
		})
	}
}

func TestLock_IgnoresStaleReplicasInOtherModes(t *testing.T) {
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().Replicas(mock.Anything).Return([]contentkeys.ReplicaStatus{
		{InstanceID: "old-pod", Mode: contentkeys.ModeDecrypt, Stale: true},
	}, nil)
	backend.EXPECT().LockPlaintext(mock.Anything, mock.Anything).Return(false, nil)

	r := run(t, backend, "encryption", "lock")

	require.NoError(t, r.err)
}

func TestLock_SetsTheLockAndRecordsIt(t *testing.T) {
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().Replicas(mock.Anything).Return(nil, nil)
	backend.EXPECT().LockPlaintext(mock.Anything, 2*time.Second).Return(true, nil)
	backend.EXPECT().WriteAudit(mock.Anything, auditlog.EncryptionLocked(notes.PlaintextLockConstraint)).Return(nil)

	r := run(t, backend, "encryption", "lock", "--lock-timeout", "2s")

	require.NoError(t, r.err)
	assert.Contains(t, r.out, notes.PlaintextLockConstraint)
}

func TestLock_UsesAShortLockTimeoutByDefault(t *testing.T) {
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().Replicas(mock.Anything).Return(nil, nil)
	backend.EXPECT().LockPlaintext(mock.Anything, 5*time.Second).Return(false, nil)
	// already locked: nothing changed, nothing recorded

	r := run(t, backend, "encryption", "lock", "--json")

	require.NoError(t, r.err)
	assert.JSONEq(t, `{"constraint":"notes_text_must_be_encrypted","changed":false}`, r.out)
}

func TestLock_RefusesWhilePlaintextNotesRemain(t *testing.T) {
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().Replicas(mock.Anything).Return(nil, nil)
	backend.EXPECT().LockPlaintext(mock.Anything, mock.Anything).Return(false, notes.ErrPlaintextNotesRemain)

	r := run(t, backend, "encryption", "lock")

	assert.ErrorIs(t, r.err, notes.ErrPlaintextNotesRemain)
	assert.Contains(t, r.err.Error(), "scrumlr encryption migrate")
}

func TestUnlock_RemovesTheLockInEveryModeAndRecordsIt(t *testing.T) {
	backend := newBackendMock(t)
	backend.EXPECT().UnlockPlaintext(mock.Anything, 5*time.Second).Return(true, nil)
	backend.EXPECT().WriteAudit(mock.Anything, auditlog.EncryptionUnlocked(notes.PlaintextLockConstraint)).Return(nil)

	r := run(t, backend, "encryption", "unlock")

	require.NoError(t, r.err)
	assert.Contains(t, r.out, notes.PlaintextLockConstraint)
}

func TestUnlock_WithoutALockChangesNothing(t *testing.T) {
	backend := newBackendMock(t)
	backend.EXPECT().UnlockPlaintext(mock.Anything, mock.Anything).Return(false, nil)

	r := run(t, backend, "encryption", "unlock", "--json")

	require.NoError(t, r.err)
	assert.JSONEq(t, `{"constraint":"notes_text_must_be_encrypted","changed":false}`, r.out)
}

func TestCommands_CloseTheDatabase(t *testing.T) {
	backend := NewMockBackend(t)
	backend.EXPECT().UnlockPlaintext(mock.Anything, mock.Anything).Return(false, nil)
	backend.EXPECT().Close().Return(nil).Once()

	r := run(t, backend, "encryption", "unlock")

	require.NoError(t, r.err)
}

func TestMigrate_CountsNotesThatCouldNotBeConvertedAndFails(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionMigrationStarted)).Return(nil)
	backend.EXPECT().WriteAudit(mock.Anything, mock.MatchedBy(func(e auditlog.Entry) bool {
		d, ok := e.Details.(auditlog.EncryptionMigrationFinishedDetails)
		return ok && !d.Completed && d.StoppedBy == "" && d.Failed == 2 && d.DeletedBoards == 1 && d.Notes == 6
	})).Return(nil)
	board, first, second := uuid.New(), uuid.New(), uuid.New()
	backend.EXPECT().EncryptNotes(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ contentkeys.Config, o notes.ConversionOptions) (notes.ConversionResult, error) {
			o.Failure(notes.ConversionFailure{Board: board, Note: first, Err: errors.New("unable to encrypt the text of note " + first.String())})
			o.Failure(notes.ConversionFailure{Board: board, Note: second, Err: errors.New("broken")})
			return notes.ConversionResult{Boards: 3, DeletedBoards: 1, Notes: 6, Failed: 2, Remaining: 2}, nil
		})

	r := run(t, backend, args(k.flags(), "encryption", "migrate", "--json")...)

	require.Error(t, r.err, "failed notes make the exit code non-zero")
	assert.Contains(t, r.err.Error(), "2 notes")
	assert.Contains(t, r.errOut, first.String())
	assert.Contains(t, r.errOut, second.String())
	assert.JSONEq(t, `{"direction":"encrypt","dryRun":false,"completed":false,"boards":3,"lockedBoards":0,"deletedBoards":1,`+
		`"notes":6,"changed":0,"failed":2,"remaining":2,"boardKeysDeleted":0}`, r.out)
}

func TestMigrate_AnInterruptedRunIsRecordedAsInterrupted(t *testing.T) {
	k := newTestKey(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	backend := newBackendMock(t)
	backend.EXPECT().StoredMode(mock.Anything).Return(contentkeys.ModeOn, nil)
	backend.EXPECT().WriteAudit(mock.Anything, entryWith(auditlog.ActionEncryptionMigrationStarted)).Return(nil)
	backend.EXPECT().WriteAudit(
		mock.MatchedBy(func(ctx context.Context) bool { return ctx.Err() == nil }),
		mock.MatchedBy(func(e auditlog.Entry) bool {
			d, ok := e.Details.(auditlog.EncryptionMigrationFinishedDetails)
			return ok && !d.Completed && d.StoppedBy == auditlog.EncryptionStoppedByInterrupt && d.Notes == 3
		})).Return(nil)
	backend.EXPECT().EncryptNotes(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, _ contentkeys.Config, _ notes.ConversionOptions) (notes.ConversionResult, error) {
			cancel() // like SIGINT
			<-ctx.Done()
			return notes.ConversionResult{Boards: 1, Notes: 3}, ctx.Err()
		})

	r := runWithContext(t, ctx, backend, args(k.flags(), "encryption", "migrate")...)

	assert.ErrorIs(t, r.err, context.Canceled)
	assert.Contains(t, r.out, "stopped after 3 encrypted notes on 1 boards")
}

func TestRewrap_RecordsTheRunInTheAuditLog(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().Rewrap(mock.Anything, mock.Anything, mock.Anything).
		Return(contentkeys.RewrapResult{Rewrapped: 4, Skipped: 1, Remaining: 1, ByVersion: map[uint32]int{1: 4}}, nil)
	backend.EXPECT().WriteAudit(mock.Anything, auditlog.EncryptionRewrapped(auditlog.EncryptionRewrappedDetails{
		ActiveVersion: 1, Completed: true, Rewrapped: 4, Skipped: 1, Remaining: 1,
	})).Return(nil)

	r := run(t, backend, args(k.flags(), "encryption", "rewrap")...)

	require.NoError(t, r.err)
}

func TestRewrap_RecordsAStoppedRunThatChangedBoardKeys(t *testing.T) {
	k := newTestKey(t)
	backend := newBackendMock(t)
	backend.EXPECT().Rewrap(mock.Anything, mock.Anything, mock.Anything).
		Return(contentkeys.RewrapResult{Rewrapped: 2, ByVersion: map[uint32]int{1: 2}}, errors.New("connection reset"))
	backend.EXPECT().WriteAudit(mock.Anything, auditlog.EncryptionRewrapped(auditlog.EncryptionRewrappedDetails{
		ActiveVersion: 1, Completed: false, Rewrapped: 2,
	})).Return(nil)

	r := run(t, backend, args(k.flags(), "encryption", "rewrap")...)

	assert.Error(t, r.err)
}
