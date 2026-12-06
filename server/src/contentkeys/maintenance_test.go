package contentkeys

import (
	"context"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

// openForMaintenance opens a maintenance service that must succeed and closes it at the end of the test.
func openForMaintenance(t *testing.T, cfg Config, db Database, mode Mode) *Service {
	t.Helper()
	s, err := OpenForMaintenance(context.Background(), cfg, db, mode)
	require.NoError(t, err)
	require.NotNil(t, s)
	t.Cleanup(s.Close)
	return s
}

func TestStoredMode_ReturnsTheModeOfTheLastStart(t *testing.T) {
	for _, mode := range []Mode{ModeOff, ModeDecrypt, ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			db, _ := newFakeDB(t, mode)

			stored, err := StoredMode(context.Background(), db)

			require.NoError(t, err)
			assert.Equal(t, mode, stored)
		})
	}
}

func TestStoredMode_AnEmptyStoredModeIsOff(t *testing.T) {
	db, _ := newFakeDB(t, "")

	stored, err := StoredMode(context.Background(), db)

	require.NoError(t, err)
	assert.Equal(t, ModeOff, stored)
}

func TestOpenForMaintenance_SealsInModeOnAndStoresNothing(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	store.checks[1] = keys.fingerprints[1]
	board, note := uuid.New(), uuid.New()

	s := openForMaintenance(t, Config{Keys: keys.list, ActiveVersion: "1"}, db, ModeOn)
	sealed, err := s.Seal(context.Background(), contentcrypto.FieldNoteText, board, note, "a secret retro note")
	require.NoError(t, err)
	opened, err := s.Open(context.Background(), contentcrypto.FieldNoteText, board, note, sealed)
	require.NoError(t, err)

	assert.Equal(t, ModeOn, s.Mode())
	assert.Equal(t, "a secret retro note", opened)
	assert.Equal(t, 1, store.boardKeyCount(), "the board key is created on first use like in the server")
	assert.Zero(t, store.setModeCount(), "the command line never stores a mode")
	assert.Zero(t, store.upsertCalls.Load(), "the command line is no replica and sends no heartbeat")
	assert.Equal(t, map[uint32]string{1: keys.fingerprints[1]}, store.storedChecks())
}

func TestOpenForMaintenance_OpensInModeDecryptButNeverSeals(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeDecrypt)
	store.checks[1] = keys.fingerprints[1]
	board, note := uuid.New(), uuid.New()
	on := openForMaintenance(t, Config{Keys: keys.list}, db, ModeOn)
	sealed, err := on.Seal(context.Background(), contentcrypto.FieldNoteText, board, note, "written while on")
	require.NoError(t, err)

	s := openForMaintenance(t, Config{Keys: keys.list}, db, ModeDecrypt)
	opened, err := s.Open(context.Background(), contentcrypto.FieldNoteText, board, note, sealed)
	require.NoError(t, err)
	_, sealErr := s.Seal(context.Background(), contentcrypto.FieldNoteText, board, note, "plaintext")

	assert.Equal(t, "written while on", opened)
	assert.ErrorIs(t, sealErr, ErrNotWriting)
}

func TestOpenForMaintenance_DoesNotNeedTheEscrowConfirmation(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	store.checks[1] = keys.fingerprints[1]

	s := openForMaintenance(t, Config{Keys: keys.list, EscrowConfirmed: ""}, db, ModeOn)

	assert.Equal(t, ModeOn, s.Mode())
}

func TestOpenForMaintenance_RefusesKeysTheServersWouldRefuse(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	other := newTestKeys(t, 1)

	tests := []struct {
		name     string
		cfg      Config
		mode     Mode
		prepare  func(t *testing.T, store *fakeStore)
		expected error
	}{
		{
			name:     "no keys configured",
			cfg:      Config{},
			mode:     ModeOn,
			expected: ErrKeyringRequired,
		},
		{
			name: "a key that does not match its stored check value",
			cfg:  Config{Keys: other.list},
			mode: ModeDecrypt,
			prepare: func(t *testing.T, store *fakeStore) {
				store.checks[1] = keys.fingerprints[1]
			},
			expected: ErrWrongKey,
		},
		{
			name: "board keys with a version the keyring lacks",
			cfg:  Config{Keys: other.list},
			mode: ModeDecrypt,
			prepare: func(t *testing.T, store *fakeStore) {
				store.checks[1] = other.fingerprints[1]
				store.addForeignBoardKey(t, keys, 2, uuid.New())
			},
			expected: ErrKeyVersionMissing,
		},
		{
			name: "an active key no server has confirmed",
			cfg:  Config{Keys: keys.list, ActiveVersion: "2"},
			mode: ModeOn,
			prepare: func(t *testing.T, store *fakeStore) {
				store.checks[1] = keys.fingerprints[1]
			},
			expected: ErrActiveKeyNotConfirmed,
		},
		{
			name:     "mode off",
			cfg:      Config{Keys: other.list},
			mode:     ModeOff,
			expected: ErrInvalidMode,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, store := newFakeDB(t, ModeOn)
			if tt.prepare != nil {
				tt.prepare(t, store)
			}
			checksBefore := store.storedChecks()

			s, err := OpenForMaintenance(context.Background(), tt.cfg, db, tt.mode)

			assert.Nil(t, s)
			assert.ErrorIs(t, err, tt.expected)
			assert.Equal(t, checksBefore, store.storedChecks(), "a refused key stores no check value")
			for _, secret := range append(keys.secrets(), other.secrets()...) {
				assert.NotContains(t, err.Error(), secret, "errors never contain key material")
			}
		})
	}
}

func TestOpenForMaintenance_ADecryptRunDoesNotNeedAConfirmedActiveKey(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	db, store := newFakeDB(t, ModeDecrypt)
	store.checks[1] = keys.fingerprints[1]

	s := openForMaintenance(t, Config{Keys: keys.list, ActiveVersion: "2"}, db, ModeDecrypt)

	assert.Equal(t, ModeDecrypt, s.Mode())
	assert.Equal(t, map[uint32]string{1: keys.fingerprints[1]}, store.storedChecks(), "nothing is stored")
}

func TestOpenForMaintenance_CloseIsSafeMoreThanOnce(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	store.checks[1] = keys.fingerprints[1]
	s, err := OpenForMaintenance(context.Background(), Config{Keys: keys.list}, db, ModeOn)
	require.NoError(t, err)

	s.Close()
	s.Close()
	_, sealErr := s.Seal(context.Background(), contentcrypto.FieldNoteText, uuid.New(), uuid.New(), "late")

	assert.ErrorIs(t, sealErr, ErrClosed)
}

func TestOpenForMaintenance_ModeOnNeedsAllLiveReplicasOnTheSameActiveKey(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	fp1, fp2 := keys.fingerprints[1], keys.fingerprints[2]
	v1, v2 := uint32(1), uint32(2)
	live, stale := time.Second, time.Hour

	tests := []struct {
		name       string
		heartbeats []DatabaseReplicaHeartbeat
		refused    bool
	}{
		{name: "all replicas on the active key", heartbeats: []DatabaseReplicaHeartbeat{
			{InstanceID: "a", Mode: ModeOn, ActiveKEKVersion: &v2, KeyringFingerprint: &fp2, Age: live},
		}},
		{name: "a replica with another active version", refused: true, heartbeats: []DatabaseReplicaHeartbeat{
			{InstanceID: "a", Mode: ModeOn, ActiveKEKVersion: &v2, KeyringFingerprint: &fp2, Age: live},
			{InstanceID: "b", Mode: ModeOn, ActiveKEKVersion: &v1, KeyringFingerprint: &fp1, Age: live},
		}},
		{name: "a replica without keys", refused: true, heartbeats: []DatabaseReplicaHeartbeat{
			{InstanceID: "b", Mode: ModeOff, Age: live},
		}},
		{name: "a stale replica with another key is ignored", heartbeats: []DatabaseReplicaHeartbeat{
			{InstanceID: "a", Mode: ModeOn, ActiveKEKVersion: &v2, KeyringFingerprint: &fp2, Age: live},
			{InstanceID: "old", Mode: ModeOn, ActiveKEKVersion: &v1, KeyringFingerprint: &fp1, Age: stale},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			db, store := newFakeDB(t, ModeOn)
			store.checks[1], store.checks[2] = fp1, fp2
			store.heartbeats = tt.heartbeats

			s, err := OpenForMaintenance(context.Background(), Config{Keys: keys.list, ActiveVersion: "2"}, db, ModeOn)

			if tt.refused {
				assert.ErrorIs(t, err, ErrRolloutIncomplete)
				assert.Nil(t, s)
				return
			}
			require.NoError(t, err)
			s.Close()
		})
	}
}

func TestOpenForMaintenance_ModeDecryptIgnoresTheKeysOfTheReplicas(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeDecrypt)
	store.checks[1] = keys.fingerprints[1]
	store.heartbeats = []DatabaseReplicaHeartbeat{{InstanceID: "a", Mode: ModeOff, Age: time.Second}}

	s := openForMaintenance(t, Config{Keys: keys.list}, db, ModeDecrypt)

	assert.Equal(t, ModeDecrypt, s.Mode())
}
