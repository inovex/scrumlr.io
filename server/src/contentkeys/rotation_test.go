package contentkeys

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentcrypto"
)

// rewrapStore is the board_keys table behind a MockDatabase for Rewrap. Reads and the optimistic update are
// answered from it, so tests assert on the resulting rows.
type rewrapStore struct {
	mu        sync.Mutex
	keys      map[uuid.UUID]DatabaseBoardKey
	rewrapped map[uuid.UUID]bool

	listLimits  []int
	updateCalls int

	// checks are the stored check values, heartbeats the replica heartbeats.
	checks     map[uint32]string
	heartbeats []DatabaseReplicaHeartbeat

	// beforeUpdate runs before the optimistic update of a row is applied, e.g. to change the row concurrently.
	beforeUpdate func(old DatabaseBoardKey)
}

func newRewrapDB(t *testing.T) (*MockDatabase, *rewrapStore) {
	t.Helper()
	db := NewMockDatabase(t)
	s := &rewrapStore{keys: map[uuid.UUID]DatabaseBoardKey{}, rewrapped: map[uuid.UUID]bool{}, checks: map[uint32]string{}}

	db.EXPECT().GetKeyChecks(mock.Anything).RunAndReturn(func(context.Context) ([]DatabaseKeyCheck, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		checks := []DatabaseKeyCheck{}
		for v, c := range s.checks {
			checks = append(checks, DatabaseKeyCheck{KEKVersion: v, CheckValue: c})
		}
		slices.SortFunc(checks, func(a, b DatabaseKeyCheck) int { return int(a.KEKVersion) - int(b.KEKVersion) })
		return checks, nil
	}).Maybe()
	db.EXPECT().GetReplicaHeartbeats(mock.Anything).RunAndReturn(func(context.Context) ([]DatabaseReplicaHeartbeat, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		return slices.Clone(s.heartbeats), nil
	}).Maybe()

	db.EXPECT().KEKVersionsInUse(mock.Anything).RunAndReturn(func(context.Context) ([]uint32, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		versions := []uint32{}
		for _, k := range s.keys {
			if !slices.Contains(versions, k.KEKVersion) {
				versions = append(versions, k.KEKVersion)
			}
		}
		slices.Sort(versions)
		return versions, nil
	}).Maybe()
	db.EXPECT().ListBoardKeysToRewrap(mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, active uint32, after uuid.UUID, limit int) ([]DatabaseBoardKey, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.listLimits = append(s.listLimits, limit)
			if len(s.listLimits) > 100 {
				t.Fatal("Rewrap keeps reading the same board keys")
			}
			var out []DatabaseBoardKey
			for _, k := range s.sortedLocked() {
				if k.KEKVersion != active && k.Board.Compare(after) > 0 {
					out = append(out, cloneKey(k))
				}
			}
			if len(out) > limit {
				out = out[:limit]
			}
			return out, nil
		}).Maybe()
	db.EXPECT().UpdateBoardKeyWrap(mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, old DatabaseBoardKey, kek uint32, wrapped []byte) (bool, error) {
			if s.beforeUpdate != nil {
				s.beforeUpdate(old)
			}
			// like a database query, a cancelled context fails the statement
			if err := ctx.Err(); err != nil {
				return false, err
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			s.updateCalls++
			current, ok := s.keys[old.Board]
			if !ok || current.KEKVersion != old.KEKVersion || current.DEKVersion != old.DEKVersion ||
				string(current.WrappedKey) != string(old.WrappedKey) {
				return false, nil
			}
			current.KEKVersion = kek
			current.WrappedKey = slices.Clone(wrapped)
			s.keys[old.Board] = current
			s.rewrapped[old.Board] = true
			return true, nil
		}).Maybe()
	db.EXPECT().BoardKeyStats(mock.Anything).RunAndReturn(func(ctx context.Context) ([]DatabaseKEKVersionStats, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		counts := map[uint32]int{}
		for _, k := range s.keys {
			counts[k.KEKVersion]++
		}
		var stats []DatabaseKEKVersionStats
		for v, n := range counts {
			stats = append(stats, DatabaseKEKVersionStats{KEKVersion: v, BoardKeys: n, OldestCreatedAt: time.Now()})
		}
		slices.SortFunc(stats, func(a, b DatabaseKEKVersionStats) int { return int(a.KEKVersion) - int(b.KEKVersion) })
		return stats, nil
	}).Maybe()
	return db, s
}

func (s *rewrapStore) sortedLocked() []DatabaseBoardKey {
	keys := make([]DatabaseBoardKey, 0, len(s.keys))
	for _, k := range s.keys {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b DatabaseBoardKey) int { return a.Board.Compare(b.Board) })
	return keys
}

// confirm stores the matching check values of the versions, as a server started with these keys does.
func (s *rewrapStore) confirm(keys testKeys, versions ...uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, v := range versions {
		s.checks[v] = keys.fingerprints[v]
	}
}

func (s *rewrapStore) put(k DatabaseBoardKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[k.Board] = cloneKey(k)
}

func (s *rewrapStore) get(board uuid.UUID) DatabaseBoardKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneKey(s.keys[board])
}

func (s *rewrapStore) snapshot() map[uuid.UUID]DatabaseBoardKey {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[uuid.UUID]DatabaseBoardKey{}
	for b, k := range s.keys {
		out[b] = cloneKey(k)
	}
	return out
}

func (s *rewrapStore) updates() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateCalls
}

func (s *rewrapStore) limits() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.listLimits)
}

// rotationFixture holds keys of several versions and boards whose data keys are known.
type rotationFixture struct {
	t    *testing.T
	keys testKeys
	deks map[uuid.UUID][]byte
}

func newRotationFixture(t *testing.T, versions ...uint32) *rotationFixture {
	t.Helper()
	return &rotationFixture{t: t, keys: newTestKeys(t, versions...), deks: map[uuid.UUID][]byte{}}
}

// ring returns a keyring with the given versions; the first one is active.
func (f *rotationFixture) ring(active uint32, versions ...uint32) *contentcrypto.Keyring {
	f.t.Helper()
	var parts []string
	for _, v := range versions {
		parts = append(parts, fmt.Sprintf("%d:%s", v, f.keys.raw[v]))
	}
	ring, err := contentcrypto.ParseKeyring(joinComma(parts), fmt.Sprint(active))
	require.NoError(f.t, err)
	f.t.Cleanup(ring.Close)
	return ring
}

func joinComma(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ","
		}
		out += p
	}
	return out
}

// boardKey creates a board with a new data key wrapped with the given version.
func (f *rotationFixture) boardKey(version uint32) DatabaseBoardKey {
	f.t.Helper()
	board := uuid.New()
	dek, err := contentcrypto.NewDataKey()
	require.NoError(f.t, err)
	f.deks[board] = slices.Clone(dek)
	wk, err := contentcrypto.NewLocalKeyWrapper(f.ring(version, version)).Wrap(context.Background(), board, 1, dek)
	require.NoError(f.t, err)
	contentcrypto.Zero(dek)
	return DatabaseBoardKey{Board: board, KEKVersion: wk.KEKVersion, DEKVersion: wk.DEKVersion, WrappedKey: wk.Ciphertext}
}

func (f *rotationFixture) unwrap(ring *contentcrypto.Keyring, k DatabaseBoardKey) ([]byte, error) {
	return contentcrypto.NewLocalKeyWrapper(ring).Unwrap(context.Background(), k.Board,
		contentcrypto.WrappedKey{KEKVersion: k.KEKVersion, DEKVersion: k.DEKVersion, Ciphertext: k.WrappedKey})
}

// run rewraps with the keyring after storing the check values a server started with it would have stored.
func (f *rotationFixture) run(ctx context.Context, db Database, store *rewrapStore, ring *contentcrypto.Keyring, opts RewrapOptions, pace pacer) (RewrapResult, error) {
	store.confirm(f.keys, ring.Versions()...)
	return rewrap(ctx, db, ring, contentcrypto.NewLocalKeyWrapper(ring), opts, pace)
}

// noPacing is a time source whose sleeps return at once.
func noPacing() pacer {
	return pacer{now: time.Now, sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() }}
}

func TestRewrapMovesOnlyOldBoardKeysToTheActiveVersion(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	var old, current []DatabaseBoardKey
	for range 3 {
		k := f.boardKey(1)
		store.put(k)
		old = append(old, k)
	}
	for range 2 {
		k := f.boardKey(2)
		store.put(k)
		current = append(current, k)
	}
	ring := f.ring(2, 1, 2)

	result, err := f.run(context.Background(), db, store, ring, RewrapOptions{}, noPacing())

	require.NoError(t, err)
	assert.Equal(t, 3, result.Rewrapped)
	assert.Equal(t, 0, result.Skipped)
	assert.Equal(t, 0, result.Remaining)
	assert.Equal(t, map[uint32]int{1: 3}, result.ByVersion)
	assert.Equal(t, 3, store.updates(), "board keys of the active version are never written")
	for _, k := range current {
		assert.Equal(t, k, store.get(k.Board), "a board key of the active version stays byte for byte")
	}
	onlyNew := f.ring(2, 2)
	onlyOld := f.ring(1, 1)
	for _, k := range old {
		stored := store.get(k.Board)
		assert.Equal(t, uint32(2), stored.KEKVersion)
		assert.Equal(t, k.DEKVersion, stored.DEKVersion, "the data key version stays")
		assert.NotEqual(t, k.WrappedKey, stored.WrappedKey)

		dek, err := f.unwrap(onlyNew, stored)
		require.NoError(t, err, "a rewrapped board key opens with the new key alone")
		assert.Equal(t, f.deks[k.Board], dek, "the data key itself is unchanged")
		_, err = f.unwrap(onlyOld, stored)
		assert.ErrorIs(t, err, contentcrypto.ErrUnknownKeyVersion, "the old key is no longer needed")
	}
}

func TestRewrapKeepsEncryptedContentReadable(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	k := f.boardKey(1)
	store.put(k)
	note := uuid.New()
	sealed, err := contentcrypto.Seal(f.deks[k.Board], k.DEKVersion, contentcrypto.FieldNoteText, k.Board, note, "keep me readable")
	require.NoError(t, err)

	_, err = f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{}, noPacing())
	require.NoError(t, err)

	dek, err := f.unwrap(f.ring(2, 2), store.get(k.Board))
	require.NoError(t, err)
	text, err := contentcrypto.Open(dek, contentcrypto.FieldNoteText, k.Board, note, sealed)
	require.NoError(t, err, "a note sealed before the rewrap opens with the rewrapped data key")
	assert.Equal(t, "keep me readable", text)
}

func TestRewrapCountsBoardKeysByTheirPreviousVersion(t *testing.T) {
	f := newRotationFixture(t, 1, 3, 4)
	db, store := newRewrapDB(t)
	store.put(f.boardKey(1))
	store.put(f.boardKey(1))
	store.put(f.boardKey(3))
	store.put(f.boardKey(4))

	result, err := f.run(context.Background(), db, store, f.ring(4, 1, 3, 4), RewrapOptions{}, noPacing())

	require.NoError(t, err)
	assert.Equal(t, 3, result.Rewrapped)
	assert.Equal(t, map[uint32]int{1: 2, 3: 1}, result.ByVersion)
	for _, k := range store.snapshot() {
		assert.Equal(t, uint32(4), k.KEKVersion)
	}
}

func TestRewrapWithNothingToDoWritesNothing(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	store.put(f.boardKey(2))

	result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{}, noPacing())

	require.NoError(t, err)
	assert.Equal(t, 0, result.Rewrapped)
	assert.Equal(t, 0, result.Remaining)
	assert.Empty(t, result.ByVersion)
	assert.Equal(t, 0, store.updates())
}

func TestRewrapDryRunCountsButChangesNothing(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	for range 5 {
		store.put(f.boardKey(1))
	}
	store.put(f.boardKey(2))
	before := store.snapshot()

	result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2),
		RewrapOptions{DryRun: true, BatchSize: 2}, noPacing())

	require.NoError(t, err)
	assert.Equal(t, 0, store.updates(), "a dry run never writes")
	assert.Equal(t, before, store.snapshot())
	assert.Equal(t, 0, result.Rewrapped)
	assert.Equal(t, 5, result.Remaining)
	assert.Equal(t, map[uint32]int{1: 5}, result.ByVersion, "a dry run counts what a run would rewrap, across batches")
}

func TestRewrapDryRunFailsForABoardKeyThatCannotBeUnwrapped(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	k := f.boardKey(1)
	k.WrappedKey[len(k.WrappedKey)-1] ^= 0xff
	store.put(k)

	_, err := f.run(context.Background(), db, store, f.ring(2, 1, 2),
		RewrapOptions{DryRun: true}, noPacing())

	assert.ErrorIs(t, err, contentcrypto.ErrDecrypt, "a dry run proves that every board key can be rewrapped")
	assert.Equal(t, 0, store.updates())
}

func TestRewrapReadsInBatches(t *testing.T) {
	tests := []struct {
		name      string
		batchSize int
		wantLimit int
	}{
		{name: "configured batch size", batchSize: 3, wantLimit: 3},
		{name: "default batch size", batchSize: 0, wantLimit: DefaultRewrapBatchSize},
		{name: "negative batch size uses the default", batchSize: -1, wantLimit: DefaultRewrapBatchSize},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRotationFixture(t, 1, 2)
			db, store := newRewrapDB(t)
			for range 7 {
				store.put(f.boardKey(1))
			}

			result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2),
				RewrapOptions{BatchSize: tt.batchSize}, noPacing())

			require.NoError(t, err)
			assert.Equal(t, 7, result.Rewrapped)
			limits := store.limits()
			require.NotEmpty(t, limits)
			for _, l := range limits {
				assert.Equal(t, tt.wantLimit, l)
			}
			assert.GreaterOrEqual(t, len(limits), (7+tt.wantLimit-1)/tt.wantLimit)
		})
	}
}

func TestRewrapSkipsBoardKeysChangedConcurrently(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	changed := f.boardKey(1)
	deleted := f.boardKey(1)
	untouched := f.boardKey(1)
	for _, k := range []DatabaseBoardKey{changed, deleted, untouched} {
		store.put(k)
	}
	concurrent := DatabaseBoardKey{Board: changed.Board, KEKVersion: 2, DEKVersion: 1, WrappedKey: []byte("written by another run")}
	store.beforeUpdate = func(old DatabaseBoardKey) {
		store.mu.Lock()
		defer store.mu.Unlock()
		switch old.Board {
		case changed.Board:
			store.keys[changed.Board] = cloneKey(concurrent)
		case deleted.Board:
			delete(store.keys, deleted.Board)
		}
	}

	result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{}, noPacing())

	require.NoError(t, err)
	assert.Equal(t, 1, result.Rewrapped)
	assert.Equal(t, 2, result.Skipped)
	assert.Equal(t, map[uint32]int{1: 1}, result.ByVersion, "skipped board keys are not counted as rewrapped")
	assert.Equal(t, concurrent, store.get(changed.Board), "a concurrently written board key is never overwritten")
	_, exists := store.snapshot()[deleted.Board]
	assert.False(t, exists, "a deleted board key is not written again")
	assert.Equal(t, uint32(2), store.get(untouched.Board).KEKVersion)
}

func TestRewrapStopsWhenTheContextIsCancelledAndKeepsRewrappedKeysValid(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	var all []DatabaseBoardKey
	for range 6 {
		k := f.boardKey(1)
		store.put(k)
		all = append(all, k)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	store.beforeUpdate = func(DatabaseBoardKey) {
		calls++
		if calls == 3 {
			cancel()
		}
	}

	result, err := f.run(ctx, db, store, f.ring(2, 1, 2), RewrapOptions{BatchSize: 2}, noPacing())

	require.ErrorIs(t, err, context.Canceled)
	assert.Equal(t, 2, result.Rewrapped, "board keys rewrapped before the cancellation are reported")
	rewrapped := 0
	both := f.ring(2, 1, 2)
	for _, k := range all {
		stored := store.get(k.Board)
		if stored.KEKVersion == 2 {
			rewrapped++
		}
		dek, err := f.unwrap(both, stored)
		require.NoError(t, err, "every board key stays valid after a cancelled run")
		assert.Equal(t, f.deks[k.Board], dek)
	}
	assert.Equal(t, 2, rewrapped)
}

func TestRewrapRefusesBoardKeysOfAVersionTheKeyringLacksBeforeChangingAnything(t *testing.T) {
	f := newRotationFixture(t, 1, 2, 3)
	db, store := newRewrapDB(t)
	store.put(f.boardKey(1))
	store.put(f.boardKey(3))
	before := store.snapshot()

	_, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{}, noPacing())

	require.ErrorIs(t, err, ErrKeyVersionMissing)
	assert.Contains(t, err.Error(), "3", "the message names the missing version")
	assert.Equal(t, 0, store.updates())
	assert.Equal(t, before, store.snapshot())
}

func TestRewrapStopsAtABoardKeyThatCannotBeUnwrapped(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	broken := f.boardKey(1)
	broken.WrappedKey[len(broken.WrappedKey)-1] ^= 0xff
	store.put(broken)
	for range 3 {
		store.put(f.boardKey(1))
	}

	_, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{}, noPacing())

	require.ErrorIs(t, err, contentcrypto.ErrDecrypt)
	assert.Contains(t, err.Error(), broken.Board.String(), "the message names the board")
	assert.Equal(t, broken, store.get(broken.Board), "the broken board key is left as it was")
	for b, k := range store.snapshot() {
		if k.KEKVersion == 2 {
			dek, err := f.unwrap(f.ring(2, 2), k)
			require.NoError(t, err, "board keys written before the failure are complete")
			assert.Equal(t, f.deks[b], dek)
		}
	}
}

func TestRewrapZeroesEveryUnwrappedDataKey(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	for range 3 {
		store.put(f.boardKey(1))
	}
	spy := &keySpy{}
	ring := f.ring(2, 1, 2)
	store.confirm(f.keys, 1, 2)
	wrapper := spyWrapper{KeyWrapper: contentcrypto.NewLocalKeyWrapper(ring), spy: spy}

	_, err := rewrap(context.Background(), db, ring, wrapper, RewrapOptions{}, noPacing())

	require.NoError(t, err)
	buffers := spy.allBuffers()
	require.Len(t, buffers, 3)
	for _, b := range buffers {
		assert.True(t, isZero(b), "an unwrapped data key is overwritten after use")
	}
}

func TestRewrapZeroesUnwrappedDataKeysInADryRun(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	store.put(f.boardKey(1))
	spy := &keySpy{}
	ring := f.ring(2, 1, 2)
	store.confirm(f.keys, 1, 2)
	wrapper := spyWrapper{KeyWrapper: contentcrypto.NewLocalKeyWrapper(ring), spy: spy}

	_, err := rewrap(context.Background(), db, ring, wrapper, RewrapOptions{DryRun: true}, noPacing())

	require.NoError(t, err)
	for _, b := range spy.allBuffers() {
		assert.True(t, isZero(b))
	}
}

// fakePace is a clock that only moves when Rewrap sleeps.
type fakePace struct {
	mu     sync.Mutex
	now    time.Time
	sleeps int
}

func (p *fakePace) pacer() pacer {
	return pacer{
		now: func() time.Time {
			p.mu.Lock()
			defer p.mu.Unlock()
			return p.now
		},
		sleep: func(ctx context.Context, d time.Duration) error {
			p.mu.Lock()
			defer p.mu.Unlock()
			p.sleeps++
			if d > 0 {
				p.now = p.now.Add(d)
			}
			return ctx.Err()
		},
	}
}

func TestRewrapLimitsTheRateOfRewrappedBoardKeys(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	for range 5 {
		store.put(f.boardKey(1))
	}
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	pace := &fakePace{now: start}

	result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2),
		RewrapOptions{MaxPerSecond: 2}, pace.pacer())

	require.NoError(t, err)
	assert.Equal(t, 5, result.Rewrapped)
	elapsed := pace.now.Sub(start)
	assert.GreaterOrEqual(t, elapsed, 2*time.Second, "5 board keys at 2 per second take at least 2 seconds")
	assert.Less(t, elapsed, 3*time.Second, "the run does not wait longer than the rate requires")
}

func TestRewrapWithoutRateLimitNeverWaits(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	for range 3 {
		store.put(f.boardKey(1))
	}
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	pace := &fakePace{now: start}

	_, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{}, pace.pacer())

	require.NoError(t, err)
	assert.Equal(t, start, pace.now)
}

func TestRewrapStopsWhileWaitingForTheRateLimitWhenTheContextIsCancelled(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	for range 3 {
		store.put(f.boardKey(1))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pace := pacer{now: time.Now, sleep: func(ctx context.Context, d time.Duration) error {
		cancel()
		return ctx.Err()
	}}

	result, err := f.run(ctx, db, store, f.ring(2, 1, 2), RewrapOptions{MaxPerSecond: 1}, pace)

	require.ErrorIs(t, err, context.Canceled)
	assert.Less(t, result.Rewrapped, 3)
}

func TestRewrapReportsDatabaseErrors(t *testing.T) {
	failure := errors.New("connection lost")
	tests := []struct {
		name   string
		failAt string
	}{
		{name: "reading the check values", failAt: "checks"},
		{name: "reading the replicas", failAt: "replicas"},
		{name: "reading the board keys", failAt: "list"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newRotationFixture(t, 1, 2)
			ring := f.ring(2, 1, 2)
			errAt := func(step string) error {
				if step == tt.failAt {
					return failure
				}
				return nil
			}
			db := NewMockDatabase(t)
			db.EXPECT().GetKeyChecks(mock.Anything).Return([]DatabaseKeyCheck{
				{KEKVersion: 1, CheckValue: f.keys.fingerprints[1]},
				{KEKVersion: 2, CheckValue: f.keys.fingerprints[2]},
			}, errAt("checks")).Maybe()
			db.EXPECT().GetReplicaHeartbeats(mock.Anything).Return(nil, errAt("replicas")).Maybe()
			db.EXPECT().KEKVersionsInUse(mock.Anything).Return([]uint32{1}, nil).Maybe()
			db.EXPECT().ListBoardKeysToRewrap(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, errAt("list")).Maybe()
			db.EXPECT().BoardKeyStats(mock.Anything).Return(nil, nil).Maybe()

			_, err := rewrap(context.Background(), db, ring, contentcrypto.NewLocalKeyWrapper(ring), RewrapOptions{}, noPacing())

			assert.ErrorIs(t, err, failure)
		})
	}
}

// liveReplica is a fresh heartbeat of a replica running with the given active version and fingerprint.
func liveReplica(id string, version uint32, fingerprint string) DatabaseReplicaHeartbeat {
	return DatabaseReplicaHeartbeat{InstanceID: id, Mode: ModeOn, KeyringFingerprint: &fingerprint, ActiveKEKVersion: &version, Age: time.Second}
}

func TestRewrapChecksTheKeyringBeforeWriting(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	other := newTestKeys(t, 1, 2)
	tests := []struct {
		name    string
		checks  map[uint32]string
		want    error
		message string
	}{
		{
			name:    "no check value for the active version",
			checks:  map[uint32]string{1: keys.fingerprints[1]},
			want:    ErrActiveKeyNotConfirmed,
			message: "start a server with this key first, so it is confirmed and recorded",
		},
		{
			name:    "another key under the active version",
			checks:  map[uint32]string{1: keys.fingerprints[1], 2: other.fingerprints[2]},
			want:    ErrWrongKey,
			message: "version 2",
		},
		{
			name:    "another key under an older version",
			checks:  map[uint32]string{1: other.fingerprints[1], 2: keys.fingerprints[2]},
			want:    ErrWrongKey,
			message: "version 1",
		},
	}
	for _, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, dry run %v", tt.name, dryRun), func(t *testing.T) {
				f := &rotationFixture{t: t, keys: keys, deks: map[uuid.UUID][]byte{}}
				db, store := newRewrapDB(t)
				store.put(f.boardKey(1))
				before := store.snapshot()
				for v, c := range tt.checks {
					store.checks[v] = c
				}
				ring := f.ring(2, 1, 2)
				spy := &keySpy{}

				_, err := rewrap(context.Background(), db, ring,
					spyWrapper{KeyWrapper: contentcrypto.NewLocalKeyWrapper(ring), spy: spy}, RewrapOptions{DryRun: dryRun}, noPacing())

				require.ErrorIs(t, err, tt.want)
				assert.Contains(t, err.Error(), tt.message)
				assert.Equal(t, 0, store.updates())
				assert.Equal(t, before, store.snapshot())
				assert.Equal(t, 0, spy.unwrapCount(), "no board key is opened before the keyring is confirmed")
			})
		}
	}
}

func TestRewrapIgnoresCheckValuesOfVersionsNotInTheKeyring(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	store.put(f.boardKey(1))
	store.checks[7] = "ffffffffffffffffffffffffffffffff"

	result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{}, noPacing())

	require.NoError(t, err)
	assert.Equal(t, 1, result.Rewrapped)
}

func TestRewrapWaitsForTheRolloutOfTheActiveKey(t *testing.T) {
	keys := newTestKeys(t, 1, 2)
	other := newTestKeys(t, 2)
	stale := liveReplica("gone", 1, keys.fingerprints[1])
	stale.Age = time.Hour
	withoutKeyring := DatabaseReplicaHeartbeat{InstanceID: "plain", Mode: ModeOff, Age: time.Second}
	tests := []struct {
		name     string
		replicas []DatabaseReplicaHeartbeat
		want     error
	}{
		{name: "all live replicas run the active key", replicas: []DatabaseReplicaHeartbeat{
			liveReplica("a", 2, keys.fingerprints[2]), liveReplica("b", 2, keys.fingerprints[2]),
		}},
		{name: "no replica reported", replicas: nil},
		{name: "only a stale replica runs another key", replicas: []DatabaseReplicaHeartbeat{
			liveReplica("a", 2, keys.fingerprints[2]), stale,
		}},
		{name: "a live replica still runs the old version", replicas: []DatabaseReplicaHeartbeat{
			liveReplica("a", 2, keys.fingerprints[2]), liveReplica("b", 1, keys.fingerprints[1]),
		}, want: ErrRolloutIncomplete},
		{name: "a live replica runs another key under the active version", replicas: []DatabaseReplicaHeartbeat{
			liveReplica("a", 2, keys.fingerprints[2]), liveReplica("b", 2, other.fingerprints[2]),
		}, want: ErrRolloutIncomplete},
		{name: "a live replica runs without keys", replicas: []DatabaseReplicaHeartbeat{
			liveReplica("a", 2, keys.fingerprints[2]), withoutKeyring,
		}, want: ErrRolloutIncomplete},
	}
	for _, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, dry run %v", tt.name, dryRun), func(t *testing.T) {
				f := &rotationFixture{t: t, keys: keys, deks: map[uuid.UUID][]byte{}}
				db, store := newRewrapDB(t)
				k := f.boardKey(1)
				store.put(k)
				store.heartbeats = tt.replicas

				result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{DryRun: dryRun}, noPacing())

				if tt.want == nil {
					require.NoError(t, err)
					assert.Equal(t, map[uint32]int{1: 1}, result.ByVersion)
					return
				}
				require.ErrorIs(t, err, tt.want)
				assert.Contains(t, err.Error(), "finish the rollout first")
				assert.Equal(t, k, store.get(k.Board))
				assert.Equal(t, 0, store.updates())
			})
		}
	}
}

func TestRewrapUsesTheHeartbeatIntervalToFindLiveReplicas(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	store.put(f.boardKey(1))
	old := liveReplica("b", 1, f.keys.fingerprints[1])
	old.Age = 3 * time.Minute
	store.heartbeats = []DatabaseReplicaHeartbeat{old}

	_, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{HeartbeatInterval: 2 * time.Minute}, noPacing())
	require.ErrorIs(t, err, ErrRolloutIncomplete, "within two intervals of two minutes the replica is live")

	result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{}, noPacing())
	require.NoError(t, err, "beyond two default intervals the replica is stale")
	assert.Equal(t, 1, result.Rewrapped)
}

func TestRewrapDoesNotCatchUpAfterAStall(t *testing.T) {
	f := newRotationFixture(t, 1, 2)
	db, store := newRewrapDB(t)
	for range 6 {
		store.put(f.boardKey(1))
	}
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	pace := &fakePace{now: start}
	updates := 0
	var stalledAt time.Time
	store.beforeUpdate = func(DatabaseBoardKey) {
		updates++
		if updates == 2 {
			// the database stalls for a minute while the second board key is written
			pace.mu.Lock()
			pace.now = pace.now.Add(time.Minute)
			stalledAt = pace.now
			pace.mu.Unlock()
		}
	}

	result, err := f.run(context.Background(), db, store, f.ring(2, 1, 2), RewrapOptions{MaxPerSecond: 2}, pace.pacer())

	require.NoError(t, err)
	assert.Equal(t, 6, result.Rewrapped)
	assert.GreaterOrEqual(t, pace.now.Sub(stalledAt), 1500*time.Millisecond,
		"after a stall the remaining 4 board keys still keep 2 per second instead of being written at once")
}
func TestSleepContextReturnsWhenTheContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()

	err := sleepContext(ctx, time.Hour)

	assert.ErrorIs(t, err, context.Canceled)
	assert.Less(t, time.Since(started), time.Second)
}

func TestSleepContextWaitsForTheDuration(t *testing.T) {
	started := time.Now()

	err := sleepContext(context.Background(), 20*time.Millisecond)

	require.NoError(t, err)
	assert.GreaterOrEqual(t, time.Since(started), 20*time.Millisecond)
}
