package contentkeys

import (
	"errors"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/auditlog"
)

func TestNoKeyMaterialInErrorsOrLogs(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	other := newTestKeys(t, 1, 3)
	ctx, logs := observedContext()
	var messages []string
	failStart := func(t *testing.T, cfg Config, prepare func(*fakeStore)) {
		t.Helper()
		db, store := newFakeDB(t, ModeDecrypt)
		if prepare != nil {
			prepare(store)
		}
		s, err := start(ctx, cfg, db, auditlog.NewMockWriter(t), options{})
		if s != nil {
			s.Close()
		}
		require.Error(t, err)
		messages = append(messages, err.Error())
	}

	t.Run("wrong key", func(t *testing.T) {
		failStart(t, decryptConfig(keys, 2), func(s *fakeStore) { s.checks[1] = other.fingerprints[1] })
	})
	t.Run("missing key version", func(t *testing.T) {
		failStart(t, decryptConfig(keys, 2), func(s *fakeStore) { s.addForeignBoardKey(t, other, 3, uuid.New()) })
	})
	t.Run("escrow not confirmed", func(t *testing.T) {
		cfg := onConfig(keys, 2)
		cfg.EscrowConfirmed = keys.raw[2]
		failStart(t, cfg, nil)
	})
	t.Run("no active version", func(t *testing.T) {
		cfg := decryptConfig(keys, 2)
		cfg.ActiveVersion = ""
		failStart(t, cfg, nil)
	})
	t.Run("unknown active version", func(t *testing.T) {
		cfg := decryptConfig(keys, 2)
		cfg.ActiveVersion = "7"
		failStart(t, cfg, nil)
	})
	t.Run("both key sources", func(t *testing.T) {
		cfg := decryptConfig(keys, 2)
		cfg.KeysFile = writeKeysFile(t, other.list)
		failStart(t, cfg, nil)
	})
	t.Run("encrypted data in mode off", func(t *testing.T) {
		failStart(t, Config{Mode: ModeOff, Keys: keys.list}, func(s *fakeStore) { s.encryptedNotes = true })
	})
	t.Run("warnings and heartbeat failures", func(t *testing.T) {
		db, store := newFakeDB(t, ModeDecrypt)
		store.upsertErr = errors.New("database unavailable")
		cfg := decryptConfig(keys, 2)
		cfg.HeartbeatInterval = time.Millisecond
		s := startService(t, ctx, cfg, db, auditlog.NewMockWriter(t), options{})
		require.Eventually(t, func() bool { return store.upsertCalls.Load() >= 2 }, 2*time.Second, time.Millisecond)
		_, err := s.Open(ctx, noteText, uuid.New(), uuid.New(), []byte("garbage"))
		require.Error(t, err)
		messages = append(messages, err.Error())

		offDB, _ := newFakeDB(t, ModeOff)
		startService(t, ctx, Config{Mode: ModeOff, Keys: other.list}, offDB, auditlog.NewMockWriter(t), options{})
	})

	text := logText(logs)
	require.NotEmpty(t, text, "the warnings must have been logged")
	for _, secret := range append(keys.secrets(), other.secrets()...) {
		assert.NotContains(t, text, secret, "logs must not contain key material")
		for _, m := range messages {
			assert.NotContains(t, m, secret, "errors must not contain key material")
		}
	}
}
