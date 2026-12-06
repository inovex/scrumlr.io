package contentkeys

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/contentcrypto"
	"scrumlr.io/server/logger"
)

var metricReader = sdkmetric.NewManualReader()

func TestMain(m *testing.M) {
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(metricReader)))
	os.Exit(m.Run())
}

// counterValue returns the current sum of the counter with the given name (0 when it was never recorded).
func counterValue(t *testing.T, name string) int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	require.NoError(t, metricReader.Collect(context.Background(), &rm))
	var total int64
	for _, scope := range rm.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != name {
				continue
			}
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok {
				for _, dp := range sum.DataPoints {
					total += dp.Value
				}
			}
		}
	}
	return total
}

// testKeys is a generated keyring configuration.
type testKeys struct {
	list         string
	raw          map[uint32]string
	fingerprints map[uint32]string
}

func newTestKeys(t *testing.T, versions ...uint32) testKeys {
	t.Helper()
	k := testKeys{raw: map[uint32]string{}, fingerprints: map[uint32]string{}}
	var parts []string
	for _, v := range versions {
		key, fp, err := contentcrypto.GenerateKey()
		require.NoError(t, err)
		k.raw[v] = key
		k.fingerprints[v] = fp
		parts = append(parts, fmt.Sprintf("%d:%s", v, key))
	}
	k.list = strings.Join(parts, ",")
	return k
}

// secrets returns every substring of the raw keys with 12 characters, to detect partial leaks.
func (k testKeys) secrets() []string {
	var out []string
	for _, key := range k.raw {
		key = strings.TrimRight(key, "=")
		for i := 0; i+12 <= len(key); i++ {
			out = append(out, key[i:i+12])
		}
	}
	return out
}

func onConfig(k testKeys, active uint32) Config {
	return Config{
		Mode:            ModeOn,
		Keys:            k.list,
		ActiveVersion:   fmt.Sprint(active),
		EscrowConfirmed: k.fingerprints[active],
		InstanceID:      "test-instance",
		Release:         "test-release",
	}
}

func decryptConfig(k testKeys, active uint32) Config {
	return Config{
		Mode:          ModeDecrypt,
		Keys:          k.list,
		ActiveVersion: fmt.Sprint(active),
		InstanceID:    "test-instance",
		Release:       "test-release",
	}
}

// fakeStore is the state behind a MockDatabase. Reads and writes are answered from it, so tests assert on the
// resulting state instead of on call order. The hooks replace single answers.
type fakeStore struct {
	mu             sync.Mutex
	mode           Mode
	boardKeys      map[uuid.UUID]DatabaseBoardKey
	encryptedNotes bool
	// plaintextLocked is the state of the plaintext lock on notes.
	plaintextLocked bool
	// heartbeats are returned by GetReplicaHeartbeats.
	heartbeats   []DatabaseReplicaHeartbeat
	checks       map[uint32]string
	replicas     []DatabaseReplica
	setModeCalls int

	// modeLock is the row lock of the encryption_settings singleton.
	modeLock sync.Mutex
	// tx is the transaction passed to the function of WithModeLock.
	tx *bun.Tx

	getBoardKeyCalls    atomic.Int64
	insertBoardKeyCalls atomic.Int64
	upsertCalls         atomic.Int64

	// insertBoardKeyHook replaces the stored key returned by InsertBoardKey (e.g. a concurrent winner).
	insertBoardKeyHook func(key DatabaseBoardKey) (DatabaseBoardKey, error)
	// insertKeyCheckHook replaces the stored check value returned by InsertKeyCheckTx.
	insertKeyCheckHook func(check DatabaseKeyCheck) (DatabaseKeyCheck, error)
	// upsertErr is returned by UpsertReplica.
	upsertErr error
	// getBoardKeyDelay delays GetBoardKey so concurrent callers overlap.
	getBoardKeyDelay time.Duration
}

func newFakeDB(t *testing.T, stored Mode) (*MockDatabase, *fakeStore) {
	t.Helper()
	db := NewMockDatabase(t)
	s := &fakeStore{
		mode:      stored,
		boardKeys: map[uuid.UUID]DatabaseBoardKey{},
		checks:    map[uint32]string{},
		tx:        &bun.Tx{},
	}

	db.EXPECT().GetBoardKey(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, board uuid.UUID) (DatabaseBoardKey, error) {
			s.getBoardKeyCalls.Add(1)
			if s.getBoardKeyDelay > 0 {
				// like a database query, the wait ends when the context is cancelled
				select {
				case <-time.After(s.getBoardKeyDelay):
				case <-ctx.Done():
					return DatabaseBoardKey{}, ctx.Err()
				}
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			key, ok := s.boardKeys[board]
			if !ok {
				return DatabaseBoardKey{}, sql.ErrNoRows
			}
			return cloneKey(key), nil
		}).Maybe()
	db.EXPECT().InsertBoardKey(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, key DatabaseBoardKey) (DatabaseBoardKey, error) {
			s.insertBoardKeyCalls.Add(1)
			if s.insertBoardKeyHook != nil {
				return s.insertBoardKeyHook(key)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if existing, ok := s.boardKeys[key.Board]; ok {
				return cloneKey(existing), nil
			}
			s.boardKeys[key.Board] = cloneKey(key)
			return cloneKey(key), nil
		}).Maybe()
	db.EXPECT().KEKVersionsInUse(mock.Anything).RunAndReturn(
		func(context.Context) ([]uint32, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			var versions []uint32
			for _, k := range s.boardKeys {
				if !slices.Contains(versions, k.KEKVersion) {
					versions = append(versions, k.KEKVersion)
				}
			}
			slices.Sort(versions)
			return versions, nil
		}).Maybe()
	db.EXPECT().HasEncryptedNotes(mock.Anything).RunAndReturn(
		func(context.Context) (bool, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.encryptedNotes, nil
		}).Maybe()
	db.EXPECT().PlaintextLocked(mock.Anything).RunAndReturn(
		func(context.Context) (bool, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.plaintextLocked, nil
		}).Maybe()
	db.EXPECT().GetReplicaHeartbeats(mock.Anything).RunAndReturn(
		func(context.Context) ([]DatabaseReplicaHeartbeat, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			return slices.Clone(s.heartbeats), nil
		}).Maybe()
	db.EXPECT().GetKeyChecks(mock.Anything).RunAndReturn(
		func(context.Context) ([]DatabaseKeyCheck, error) {
			s.mu.Lock()
			defer s.mu.Unlock()
			var checks []DatabaseKeyCheck
			for v, c := range s.checks {
				checks = append(checks, DatabaseKeyCheck{KEKVersion: v, CheckValue: c})
			}
			return checks, nil
		}).Maybe()
	db.EXPECT().InsertKeyCheckTx(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, tx bun.IDB, check DatabaseKeyCheck) (DatabaseKeyCheck, error) {
			if tx != bun.IDB(s.tx) {
				t.Errorf("check values must be stored within the transaction of the mode lock, got %v", tx)
			}
			if s.insertKeyCheckHook != nil {
				return s.insertKeyCheckHook(check)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			if existing, ok := s.checks[check.KEKVersion]; ok {
				return DatabaseKeyCheck{KEKVersion: check.KEKVersion, CheckValue: existing}, nil
			}
			s.checks[check.KEKVersion] = check.CheckValue
			return check, nil
		}).Maybe()
	db.EXPECT().WithModeLock(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, fn func(context.Context, bun.IDB, Mode) error) error {
			s.modeLock.Lock()
			defer s.modeLock.Unlock()
			s.mu.Lock()
			before := s.mode
			calls := s.setModeCalls
			checks := maps.Clone(s.checks)
			s.mu.Unlock()
			if err := fn(ctx, s.tx, before); err != nil {
				// roll back
				s.mu.Lock()
				s.mode = before
				s.setModeCalls = calls
				s.checks = checks
				s.mu.Unlock()
				return err
			}
			return nil
		}).Maybe()
	db.EXPECT().SetModeTx(mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, tx bun.IDB, mode Mode) error {
			if tx != bun.IDB(s.tx) {
				t.Errorf("mode must be stored within the transaction of the mode lock, got %v", tx)
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.mode = mode
			s.setModeCalls++
			return nil
		}).Maybe()
	db.EXPECT().UpsertReplica(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, replica DatabaseReplica) error {
			s.upsertCalls.Add(1)
			s.mu.Lock()
			defer s.mu.Unlock()
			s.replicas = append(s.replicas, replica)
			return s.upsertErr
		}).Maybe()
	return db, s
}

func cloneKey(k DatabaseBoardKey) DatabaseBoardKey {
	k.WrappedKey = slices.Clone(k.WrappedKey)
	return k
}

func (s *fakeStore) storedMode() Mode {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mode
}

func (s *fakeStore) setModeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setModeCalls
}

func (s *fakeStore) storedChecks() map[uint32]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[uint32]string{}
	for k, v := range s.checks {
		out[k] = v
	}
	return out
}

func (s *fakeStore) boardKeyCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.boardKeys)
}

func (s *fakeStore) boardKey(board uuid.UUID) (DatabaseBoardKey, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.boardKeys[board]
	return cloneKey(k), ok
}

func (s *fakeStore) lastReplica() (DatabaseReplica, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.replicas) == 0 {
		return DatabaseReplica{}, false
	}
	return s.replicas[len(s.replicas)-1], true
}

// addForeignBoardKey stores a board key wrapped with the given version of the keys, as another replica would.
func (s *fakeStore) addForeignBoardKey(t *testing.T, keys testKeys, version uint32, board uuid.UUID) {
	t.Helper()
	ring, err := contentcrypto.ParseKeyring(fmt.Sprintf("%d:%s", version, keys.raw[version]), "")
	require.NoError(t, err)
	defer ring.Close()
	dek, err := contentcrypto.NewDataKey()
	require.NoError(t, err)
	defer contentcrypto.Zero(dek)
	wk, err := contentcrypto.NewLocalKeyWrapper(ring).Wrap(context.Background(), board, 1, dek)
	require.NoError(t, err)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.boardKeys[board] = DatabaseBoardKey{Board: board, KEKVersion: wk.KEKVersion, DEKVersion: wk.DEKVersion, WrappedKey: wk.Ciphertext}
}

// permissiveAudit accepts every audit entry; for tests that are not about the audit log.
func permissiveAudit(t *testing.T) *auditlog.MockWriter {
	t.Helper()
	audit := auditlog.NewMockWriter(t)
	audit.EXPECT().WriteTx(mock.Anything, mock.Anything, mock.Anything).Maybe().Return(uuid.New(), nil)
	return audit
}

// testClock is a manually advanced time source.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock {
	return &testClock{now: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// keySpy records the data key buffers handed to the service, which the service owns and must zero.
type keySpy struct {
	mu       sync.Mutex
	created  [][]byte
	unwraps  [][]byte
	keyrings []*contentcrypto.Keyring
}

type spyWrapper struct {
	contentcrypto.KeyWrapper
	spy *keySpy
}

func (w spyWrapper) Unwrap(ctx context.Context, boardID uuid.UUID, wk contentcrypto.WrappedKey) ([]byte, error) {
	dek, err := w.KeyWrapper.Unwrap(ctx, boardID, wk)
	if err == nil {
		w.spy.mu.Lock()
		w.spy.unwraps = append(w.spy.unwraps, dek)
		w.spy.mu.Unlock()
	}
	return dek, err
}

func (k *keySpy) options(clock *testClock) options {
	opts := options{
		newDataKey: func() ([]byte, error) {
			dek, err := contentcrypto.NewDataKey()
			if err == nil {
				k.mu.Lock()
				k.created = append(k.created, dek)
				k.mu.Unlock()
			}
			return dek, err
		},
		newWrapper: func(ring *contentcrypto.Keyring) contentcrypto.KeyWrapper {
			k.mu.Lock()
			k.keyrings = append(k.keyrings, ring)
			k.mu.Unlock()
			return spyWrapper{KeyWrapper: contentcrypto.NewLocalKeyWrapper(ring), spy: k}
		},
	}
	if clock != nil {
		opts.now = clock.Now
	}
	return opts
}

func (k *keySpy) unwrapCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return len(k.unwraps)
}

func (k *keySpy) unwrapped(i int) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.unwraps[i]
}

func (k *keySpy) createdKeys() [][]byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.created)
}

func (k *keySpy) allBuffers() [][]byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append(slices.Clone(k.created), k.unwraps...)
}

func isZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return len(b) > 0
}

// observedContext returns a context whose logger records every entry from debug level on.
func observedContext() (context.Context, *observer.ObservedLogs) {
	core, logs := observer.New(zapcore.DebugLevel)
	return logger.AddLoggerToContext(context.Background(), zap.New(core).Sugar()), logs
}

// logText returns all messages and fields of the recorded entries as one string.
func logText(logs *observer.ObservedLogs) string {
	var b strings.Builder
	for _, e := range logs.All() {
		b.WriteString(e.Message)
		for k, v := range e.ContextMap() {
			fmt.Fprintf(&b, " %s=%v", k, v)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func hasLevel(logs *observer.ObservedLogs, level zapcore.Level) bool {
	for _, e := range logs.All() {
		if e.Level == level {
			return true
		}
	}
	return false
}

// startService starts a service with the given options and closes it at the end of the test.
func startService(t *testing.T, ctx context.Context, cfg Config, db Database, audit auditlog.Writer, opts options) *Service {
	t.Helper()
	s, err := start(ctx, cfg, db, audit, opts)
	require.NoError(t, err)
	require.NotNil(t, s)
	t.Cleanup(s.Close)
	return s
}
