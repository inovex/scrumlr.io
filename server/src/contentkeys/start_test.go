package contentkeys

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"go.uber.org/zap/zapcore"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
)

const actionModeChanged = auditlog.ActionEncryptionModeChanged

// startFails starts a service that must fail and returns the error.
func startFails(t *testing.T, ctx context.Context, cfg Config, db Database, audit auditlog.Writer) error {
	t.Helper()
	s, err := start(ctx, cfg, db, audit, options{})
	if s != nil {
		t.Cleanup(s.Close)
	}
	require.Error(t, err)
	assert.Nil(t, s, "a failed start returns no service")
	return err
}

func assertModeChangedEntry(t *testing.T, entry auditlog.Entry, from, to Mode, instance string) {
	t.Helper()
	assert.Equal(t, actionModeChanged, entry.Action)
	assert.Equal(t, auditlog.ActorTypeSystem, entry.Actor.Type, "the server itself changes the mode")
	assert.Nil(t, entry.Actor.ID)
	details, err := json.Marshal(entry.Details)
	require.NoError(t, err)
	assert.JSONEq(t, fmt.Sprintf(`{"from":%q,"to":%q,"instance":%q}`, from, to, instance), string(details),
		"the entry names the replica that changed the mode")
	assert.NoError(t, entry.Validate(), "the entry must be a valid audit log entry")
}

func TestStart_OffWithoutEncryptedDataStarts(t *testing.T) {
	db, store := newFakeDB(t, ModeOff)
	audit := auditlog.NewMockWriter(t) // no entry expected

	s := startService(t, context.Background(), Config{Mode: ModeOff}, db, audit, options{})

	assert.Equal(t, ModeOff, s.Mode())
	assert.Equal(t, ModeOff, store.storedMode())
	assert.Zero(t, store.setModeCount())
}

func TestStart_OffFailsWhenBoardKeysExist(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeDecrypt)
	store.addForeignBoardKey(t, keys, 1, uuid.New())

	err := startFails(t, context.Background(), Config{Mode: ModeOff}, db, auditlog.NewMockWriter(t))

	assert.ErrorIs(t, err, ErrEncryptedDataPresent)
	assert.Contains(t, err.Error(), "scrumlr encryption decrypt")
	assert.Contains(t, err.Error(), "mode decrypt")
	assert.Equal(t, ModeDecrypt, store.storedMode(), "a failed start does not store the mode")
}

func TestStart_OffFailsWhenEncryptedNotesExist(t *testing.T) {
	db, store := newFakeDB(t, ModeDecrypt)
	store.encryptedNotes = true

	err := startFails(t, context.Background(), Config{Mode: ModeOff}, db, auditlog.NewMockWriter(t))

	assert.ErrorIs(t, err, ErrEncryptedDataPresent)
	assert.Contains(t, err.Error(), "scrumlr encryption decrypt")
	assert.Equal(t, ModeDecrypt, store.storedMode())
}

func TestStart_OffWithConfiguredKeysOnlyWarns(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOff)
	ctx, logs := observedContext()

	s := startService(t, ctx, Config{Mode: ModeOff, Keys: keys.list}, db, auditlog.NewMockWriter(t), options{})

	assert.Equal(t, ModeOff, s.Mode())
	assert.True(t, hasLevel(logs, zapcore.WarnLevel), "configured keys in mode off are reported as a warning")
}

func TestStart_DecryptAndOnRequireAKeyring(t *testing.T) {
	for _, mode := range []Mode{ModeDecrypt, ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			db, store := newFakeDB(t, mode)

			err := startFails(t, context.Background(), Config{Mode: mode, EscrowConfirmed: "00"}, db, auditlog.NewMockWriter(t))

			assert.ErrorIs(t, err, ErrKeyringRequired)
			assert.Equal(t, mode, store.storedMode())
		})
	}
}

func TestStart_FailsForAnInvalidKeyring(t *testing.T) {
	db, _ := newFakeDB(t, ModeDecrypt)

	err := startFails(t, context.Background(), Config{Mode: ModeDecrypt, Keys: "1:not-a-key"}, db, auditlog.NewMockWriter(t))

	assert.Error(t, err)
	assert.NotErrorIs(t, err, ErrKeyringRequired)
}

func TestStart_FailsForConflictingKeySources(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeDecrypt)
	cfg := decryptConfig(keys, 1)
	cfg.KeysFile = writeKeysFile(t, keys.list)

	err := startFails(t, context.Background(), cfg, db, auditlog.NewMockWriter(t))

	assert.ErrorIs(t, err, ErrConflictingKeySources)
}

func TestStart_FailsWhenABoardKeyUsesAVersionMissingFromTheKeyring(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	retired := newTestKeys(t, 3)
	for _, mode := range []Mode{ModeDecrypt, ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			db, store := newFakeDB(t, mode)
			store.addForeignBoardKey(t, keys, 1, uuid.New())
			store.addForeignBoardKey(t, retired, 3, uuid.New())
			cfg := decryptConfig(keys, 2)
			if mode == ModeOn {
				cfg = onConfig(keys, 2)
			}

			err := startFails(t, context.Background(), cfg, db, auditlog.NewMockWriter(t))

			assert.ErrorIs(t, err, ErrKeyVersionMissing)
			assert.Contains(t, err.Error(), "3")
		})
	}
}

func TestStart_AcceptsBoardKeysOfEveryKeyringVersion(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	db, store := newFakeDB(t, ModeDecrypt)
	store.addForeignBoardKey(t, keys, 1, uuid.New())
	store.addForeignBoardKey(t, keys, 2, uuid.New())

	s := startService(t, context.Background(), decryptConfig(keys, 2), db, auditlog.NewMockWriter(t), options{})

	assert.Equal(t, ModeDecrypt, s.Mode())
}

func TestStart_FailsForAWrongKeyOfAVersionWithStoredCheckValue(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	other := newTestKeys(t, 1)
	for _, mode := range []Mode{ModeDecrypt, ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			db, store := newFakeDB(t, mode)
			store.checks[1] = other.fingerprints[1]
			store.checks[2] = keys.fingerprints[2]
			cfg := decryptConfig(keys, 2)
			if mode == ModeOn {
				cfg = onConfig(keys, 2)
			}

			err := startFails(t, context.Background(), cfg, db, auditlog.NewMockWriter(t))

			assert.ErrorIs(t, err, ErrWrongKey)
			assert.Contains(t, err.Error(), "wrong key for version 1")
			assert.Equal(t, other.fingerprints[1], store.storedChecks()[1], "a stored check value is never replaced")
		})
	}
}

func TestStart_StoresMissingCheckValuesAndKeepsExistingOnes(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	db, store := newFakeDB(t, ModeDecrypt)
	store.checks[1] = keys.fingerprints[1]
	store.checks[9] = "0123456789abcdef0123456789abcdef" // a retired version that is no longer in the keyring

	startService(t, context.Background(), decryptConfig(keys, 2), db, auditlog.NewMockWriter(t), options{})

	assert.Equal(t, map[uint32]string{
		1: keys.fingerprints[1],
		2: keys.fingerprints[2],
		9: "0123456789abcdef0123456789abcdef",
	}, store.storedChecks())
}

func TestStart_FailsWhenAConcurrentStartStoredAnotherCheckValue(t *testing.T) {
	keys := newTestKeys(t, 1)
	other := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeDecrypt)
	store.insertKeyCheckHook = func(check DatabaseKeyCheck) (DatabaseKeyCheck, error) {
		return DatabaseKeyCheck{KEKVersion: check.KEKVersion, CheckValue: other.fingerprints[1]}, nil
	}

	err := startFails(t, context.Background(), decryptConfig(keys, 1), db, auditlog.NewMockWriter(t))

	assert.ErrorIs(t, err, ErrWrongKey)
	assert.Contains(t, err.Error(), "wrong key for version 1")
}

func TestStart_OnRequiresTheEscrowConfirmationOfTheActiveKey(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	tests := []struct {
		name      string
		confirmed string
	}{
		{"missing", ""},
		{"fingerprint of an inactive version", keys.fingerprints[1]},
		{"unrelated value", "yes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, store := newFakeDB(t, ModeOn)
			cfg := onConfig(keys, 2)
			cfg.EscrowConfirmed = tt.confirmed

			err := startFails(t, context.Background(), cfg, db, auditlog.NewMockWriter(t))

			assert.ErrorIs(t, err, ErrEscrowNotConfirmed)
			assert.Contains(t, err.Error(), keys.fingerprints[2], "the message names the expected fingerprint")
			assert.Contains(t, err.Error(), "scrumlr encryption keygen")
			assert.Equal(t, ModeOn, store.storedMode())
		})
	}
}

func TestStart_FailedEscrowConfirmationStoresNoCheckValue(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	cfg := onConfig(keys, 1)
	cfg.EscrowConfirmed = ""

	err := startFails(t, context.Background(), cfg, db, auditlog.NewMockWriter(t))

	assert.ErrorIs(t, err, ErrEscrowNotConfirmed)
	assert.Empty(t, store.storedChecks(), "check values are only stored by a start that passes all checks")
}

func TestStart_OnStartsWithTheEscrowConfirmationOfTheActiveKey(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	db, _ := newFakeDB(t, ModeOn)

	s := startService(t, context.Background(), onConfig(keys, 2), db, auditlog.NewMockWriter(t), options{})

	assert.Equal(t, ModeOn, s.Mode())
}

func TestStart_DecryptDoesNotRequireAnEscrowConfirmation(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeDecrypt)

	s := startService(t, context.Background(), decryptConfig(keys, 1), db, auditlog.NewMockWriter(t), options{})

	assert.Equal(t, ModeDecrypt, s.Mode())
}

func configFor(keys testKeys, mode Mode) Config {
	switch mode {
	case ModeOn:
		return onConfig(keys, 1)
	case ModeDecrypt:
		return decryptConfig(keys, 1)
	default:
		return Config{Mode: ModeOff, InstanceID: "test-instance"}
	}
}

func TestStart_AllowedModeChangesAreStoredWithOneAuditEntryInTheSameTransaction(t *testing.T) {
	keys := newTestKeys(t, 1)
	tests := []struct{ from, to Mode }{
		{ModeOff, ModeDecrypt},
		{ModeDecrypt, ModeOn},
		{ModeOn, ModeDecrypt},
		{ModeDecrypt, ModeOff},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s to %s", tt.from, tt.to), func(t *testing.T) {
			db, store := newFakeDB(t, tt.from)
			audit := auditlog.NewMockWriter(t)
			var entry auditlog.Entry
			audit.EXPECT().WriteTx(mock.Anything, mock.Anything, mock.Anything).
				Run(func(_ context.Context, tx bun.IDB, e auditlog.Entry) {
					assert.Equal(t, bun.IDB(store.tx), tx, "the audit entry is written in the transaction of the mode change")
					entry = e
				}).
				Return(uuid.New(), nil).Once()

			s := startService(t, context.Background(), configFor(keys, tt.to), db, audit, options{})

			assert.Equal(t, tt.to, s.Mode())
			assert.Equal(t, tt.to, store.storedMode())
			assertModeChangedEntry(t, entry, tt.from, tt.to, "test-instance")
		})
	}
}

func TestStart_UnchangedModeWritesNoAuditEntry(t *testing.T) {
	keys := newTestKeys(t, 1)
	for _, mode := range []Mode{ModeOff, ModeDecrypt, ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			db, store := newFakeDB(t, mode)
			audit := auditlog.NewMockWriter(t) // any entry fails the test

			startService(t, context.Background(), configFor(keys, mode), db, audit, options{})
			// a second start of the same mode (e.g. a restart) writes nothing either
			startService(t, context.Background(), configFor(keys, mode), db, audit, options{})

			assert.Equal(t, mode, store.storedMode())
			assert.Zero(t, store.setModeCount())
		})
	}
}

func TestStart_ForbiddenModeChangesFailWithoutStoringTheMode(t *testing.T) {
	keys := newTestKeys(t, 1)
	tests := []struct {
		from, to Mode
		hint     string
	}{
		{ModeOff, ModeOn, "decrypt"},
		{ModeOn, ModeOff, "decrypt"},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("%s to %s", tt.from, tt.to), func(t *testing.T) {
			db, store := newFakeDB(t, tt.from)

			err := startFails(t, context.Background(), configFor(keys, tt.to), db, auditlog.NewMockWriter(t))

			assert.ErrorIs(t, err, ErrForbiddenModeChange)
			assert.Contains(t, err.Error(), tt.hint, "the message tells to roll out mode decrypt first")
			assert.Equal(t, tt.from, store.storedMode())
			assert.Zero(t, store.setModeCount())
		})
	}
}

func TestStart_ForbiddenModeChangeStoresNoCheckValue(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOff)

	err := startFails(t, context.Background(), onConfig(keys, 1), db, auditlog.NewMockWriter(t))

	assert.ErrorIs(t, err, ErrForbiddenModeChange)
	assert.Empty(t, store.storedChecks(), "a refused mode change stores no check value")
}

func TestStart_CheckValueIsRolledBackWhenTheAuditEntryCannotBeWritten(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOff)
	audit := auditlog.NewMockWriter(t)
	audit.EXPECT().WriteTx(mock.Anything, mock.Anything, mock.Anything).Return(uuid.UUID{}, errors.New("audit log unavailable")).Once()

	err := startFails(t, context.Background(), decryptConfig(keys, 1), db, audit)

	assert.Error(t, err)
	assert.Empty(t, store.storedChecks(), "check values commit together with the mode change")
}

func TestStart_FailedChecksDoNotChangeTheMode(t *testing.T) {
	keys := newTestKeys(t, 1)
	other := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOff)
	store.checks[1] = other.fingerprints[1]

	err := startFails(t, context.Background(), decryptConfig(keys, 1), db, auditlog.NewMockWriter(t))

	assert.ErrorIs(t, err, ErrWrongKey)
	assert.Equal(t, ModeOff, store.storedMode())
	assert.Zero(t, store.setModeCount())
}

func TestStart_FailsAndKeepsTheModeWhenTheAuditEntryCannotBeWritten(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOff)
	audit := auditlog.NewMockWriter(t)
	audit.EXPECT().WriteTx(mock.Anything, mock.Anything, mock.Anything).Return(uuid.UUID{}, errors.New("audit log unavailable")).Once()

	err := startFails(t, context.Background(), decryptConfig(keys, 1), db, audit)

	assert.Error(t, err)
	assert.Equal(t, ModeOff, store.storedMode(), "mode and audit entry commit together or not at all")
}

func TestStart_ConcurrentStartsOfTheSameChangeWriteOneAuditEntry(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOff)
	audit := auditlog.NewMockWriter(t)
	audit.EXPECT().WriteTx(mock.Anything, mock.Anything, mock.Anything).Return(uuid.New(), nil).Once()

	const replicas = 5
	services := make([]*Service, replicas)
	errs := make([]error, replicas)
	var wg sync.WaitGroup
	for i := range replicas {
		wg.Go(func() {
			cfg := decryptConfig(keys, 1)
			cfg.InstanceID = fmt.Sprintf("replica-%d", i)
			services[i], errs[i] = start(context.Background(), cfg, db, audit, options{})
		})
	}
	wg.Wait()

	for i := range replicas {
		if services[i] != nil {
			t.Cleanup(services[i].Close)
		}
		assert.NoError(t, errs[i])
	}
	assert.Equal(t, ModeDecrypt, store.storedMode())
	assert.Equal(t, 1, store.setModeCount())
}

func TestStart_DecryptWarnsAtEveryStart(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeDecrypt)
	ctx, logs := observedContext()

	startService(t, ctx, decryptConfig(keys, 1), db, auditlog.NewMockWriter(t), options{})

	assert.True(t, hasLevel(logs, zapcore.WarnLevel), "mode decrypt is logged as a warning even without a change")
}

func TestStart_OnDoesNotWarn(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOn)
	ctx, logs := observedContext()

	startService(t, ctx, onConfig(keys, 1), db, auditlog.NewMockWriter(t), options{})

	assert.False(t, hasLevel(logs, zapcore.WarnLevel))
}

func TestHeartbeat_ReportsInstanceReleaseModeAndActiveKeyPeriodically(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	db, store := newFakeDB(t, ModeOn)
	cfg := onConfig(keys, 2)
	cfg.InstanceID = "replica-a"
	cfg.Release = "1.2.3"
	cfg.HeartbeatInterval = 5 * time.Millisecond

	startService(t, context.Background(), cfg, db, auditlog.NewMockWriter(t), options{})

	require.Eventually(t, func() bool { return store.upsertCalls.Load() >= 3 }, 2*time.Second, time.Millisecond)
	last, _ := store.lastReplica()
	fp := keys.fingerprints[2]
	active := uint32(2)
	assert.Equal(t, DatabaseReplica{
		InstanceID:         "replica-a",
		Release:            "1.2.3",
		Mode:               ModeOn,
		KeyringFingerprint: &fp,
		ActiveKEKVersion:   &active,
	}, last)
}

func TestHeartbeat_InModeOffReportsNoKeyring(t *testing.T) {
	db, store := newFakeDB(t, ModeOff)
	cfg := Config{Mode: ModeOff, InstanceID: "replica-b", Release: "1.2.3", HeartbeatInterval: 5 * time.Millisecond}

	startService(t, context.Background(), cfg, db, auditlog.NewMockWriter(t), options{})

	require.Eventually(t, func() bool { return store.upsertCalls.Load() >= 1 }, 2*time.Second, time.Millisecond)
	last, _ := store.lastReplica()
	assert.Equal(t, DatabaseReplica{InstanceID: "replica-b", Release: "1.2.3", Mode: ModeOff}, last)
}

func TestHeartbeat_IsSentRightAfterTheStart(t *testing.T) {
	db, store := newFakeDB(t, ModeOff)
	cfg := Config{Mode: ModeOff, InstanceID: "replica-c", HeartbeatInterval: time.Hour}

	startService(t, context.Background(), cfg, db, auditlog.NewMockWriter(t), options{})

	require.Eventually(t, func() bool { return store.upsertCalls.Load() == 1 }, 2*time.Second, time.Millisecond,
		"the first heartbeat does not wait for the interval")
}

func TestHeartbeat_UsesTheHostnameWithoutConfiguredInstanceID(t *testing.T) {
	db, store := newFakeDB(t, ModeOff)
	cfg := Config{Mode: ModeOff, HeartbeatInterval: time.Hour}
	opts := options{hostname: func() (string, error) { return "scrumlr-backend-7d9f-x2k4", nil }}

	startService(t, context.Background(), cfg, db, auditlog.NewMockWriter(t), opts)

	require.Eventually(t, func() bool { return store.upsertCalls.Load() >= 1 }, 2*time.Second, time.Millisecond)
	last, _ := store.lastReplica()
	assert.Equal(t, "scrumlr-backend-7d9f-x2k4", last.InstanceID, "the pod or container name identifies the replica")
}

func TestHeartbeat_UsesARandomUUIDWithoutHostname(t *testing.T) {
	tests := map[string]func() (string, error){
		"hostname fails": func() (string, error) { return "", errors.New("no hostname") },
		"empty hostname": func() (string, error) { return "", nil },
	}
	for name, hostname := range tests {
		t.Run(name, func(t *testing.T) {
			db, store := newFakeDB(t, ModeOff)
			cfg := Config{Mode: ModeOff, HeartbeatInterval: time.Hour}

			startService(t, context.Background(), cfg, db, auditlog.NewMockWriter(t), options{hostname: hostname})

			require.Eventually(t, func() bool { return store.upsertCalls.Load() >= 1 }, 2*time.Second, time.Millisecond)
			last, _ := store.lastReplica()
			id, err := uuid.Parse(last.InstanceID)
			require.NoError(t, err, "the fallback instance id is a UUID")
			assert.NotEqual(t, uuid.Nil(), id)
		})
	}
}

func TestStart_AuditEntryNamesTheDefaultInstanceID(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOff)
	audit := auditlog.NewMockWriter(t)
	var entry auditlog.Entry
	audit.EXPECT().WriteTx(mock.Anything, mock.Anything, mock.Anything).
		Run(func(_ context.Context, _ bun.IDB, e auditlog.Entry) { entry = e }).
		Return(uuid.New(), nil).Once()
	cfg := decryptConfig(keys, 1)
	cfg.InstanceID = ""
	opts := options{hostname: func() (string, error) { return "scrumlr-backend-0", nil }}

	startService(t, context.Background(), cfg, db, audit, opts)

	assertModeChangedEntry(t, entry, ModeOff, ModeDecrypt, "scrumlr-backend-0")
}

func TestHeartbeat_FailuresAreOnlyLogged(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	store.upsertErr = errors.New("database unavailable")
	cfg := onConfig(keys, 1)
	cfg.HeartbeatInterval = 5 * time.Millisecond
	ctx, logs := observedContext()

	s := startService(t, ctx, cfg, db, auditlog.NewMockWriter(t), options{})

	require.Eventually(t, func() bool { return store.upsertCalls.Load() >= 2 }, 2*time.Second, time.Millisecond,
		"the heartbeat keeps running after a failure")
	require.Eventually(t, func() bool { return hasLevel(logs, zapcore.ErrorLevel) || hasLevel(logs, zapcore.WarnLevel) },
		2*time.Second, time.Millisecond)
	sealed, err := s.Seal(context.Background(), contentcrypto.FieldNoteText, uuid.New(), uuid.New(), "still works")
	assert.NoError(t, err)
	assert.NotEmpty(t, sealed)
}

func TestHeartbeat_StopsOnClose(t *testing.T) {
	db, store := newFakeDB(t, ModeOff)
	cfg := Config{Mode: ModeOff, HeartbeatInterval: 2 * time.Millisecond}
	s, err := start(context.Background(), cfg, db, auditlog.NewMockWriter(t), options{})
	require.NoError(t, err)
	require.Eventually(t, func() bool { return store.upsertCalls.Load() >= 1 }, 2*time.Second, time.Millisecond)

	s.Close()
	after := store.upsertCalls.Load()
	time.Sleep(30 * time.Millisecond)

	assert.Equal(t, after, store.upsertCalls.Load(), "no heartbeat after Close returned")
	assert.NotPanics(t, s.Close, "Close can be called twice")
}

func TestHeartbeat_NotRunningAfterAFailedStart(t *testing.T) {
	db, store := newFakeDB(t, ModeDecrypt)
	store.encryptedNotes = true

	err := startFails(t, context.Background(), Config{Mode: ModeOff, HeartbeatInterval: time.Millisecond}, db, auditlog.NewMockWriter(t))
	require.Error(t, err)
	time.Sleep(20 * time.Millisecond)

	assert.Zero(t, store.upsertCalls.Load())
}

func TestStart_RefusesModesThatWritePlaintextWhileThePlaintextLockIsSet(t *testing.T) {
	keys := newTestKeys(t, 1)
	tests := map[Mode]Config{
		ModeOff:     {Mode: ModeOff},
		ModeDecrypt: decryptConfig(keys, 1),
	}
	for mode, cfg := range tests {
		t.Run(string(mode), func(t *testing.T) {
			db, store := newFakeDB(t, ModeDecrypt)
			store.plaintextLocked = true

			err := startFails(t, context.Background(), cfg, db, auditlog.NewMockWriter(t))

			assert.ErrorIs(t, err, ErrPlaintextLocked)
			assert.Contains(t, err.Error(), "scrumlr encryption unlock", "the error names the way out")
			assert.Contains(t, err.Error(), PlaintextLockConstraint)
			assert.Equal(t, ModeDecrypt, store.storedMode(), "a refused start stores no mode")
		})
	}
}

func TestStart_OnStartsWhileThePlaintextLockIsSet(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	store.checks[1] = keys.fingerprints[1]
	store.plaintextLocked = true

	s := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})

	assert.Equal(t, ModeOn, s.Mode())
}
