package contentkeys

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cacheFixture is a service in mode on whose boards already have keys created by another replica, so every
// load from the database shows up as an unwrap.
type cacheFixture struct {
	t      *testing.T
	keys   testKeys
	store  *fakeStore
	spy    *keySpy
	clock  *testClock
	svc    *Service
	sealed map[uuid.UUID][]byte
	notes  map[uuid.UUID]uuid.UUID
}

func newCacheFixture(t *testing.T, ttl time.Duration, size int, boards ...uuid.UUID) *cacheFixture {
	t.Helper()
	keys := newTestKeys(t, 1)
	db, store := newFakeDB(t, ModeOn)
	f := &cacheFixture{t: t, keys: keys, store: store, spy: &keySpy{}, clock: newTestClock(),
		sealed: map[uuid.UUID][]byte{}, notes: map[uuid.UUID]uuid.UUID{}}

	// seal one value per board in a writer replica
	writer := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	for _, b := range boards {
		note := uuid.New()
		sealed, err := writer.Seal(context.Background(), noteText, b, note, "cached "+b.String())
		require.NoError(t, err)
		f.sealed[b] = sealed
		f.notes[b] = note
	}

	cfg := onConfig(keys, 1)
	cfg.CacheTTL = ttl
	cfg.CacheSize = size
	f.svc = startService(t, context.Background(), cfg, db, permissiveAudit(t), f.spy.options(f.clock))
	return f
}

func (f *cacheFixture) open(board uuid.UUID) {
	f.t.Helper()
	opened, err := f.svc.Open(context.Background(), noteText, board, f.notes[board], f.sealed[board])
	require.NoError(f.t, err)
	require.Equal(f.t, "cached "+board.String(), opened)
}

func TestCache_SecondOpenOfABoardIsAHit(t *testing.T) {
	board := uuid.New()
	f := newCacheFixture(t, 0, 0, board)
	hits, misses := counterValue(t, metricCacheHits), counterValue(t, metricCacheMisses)
	loads := f.store.getBoardKeyCalls.Load()

	f.open(board)
	f.open(board)
	f.open(board)

	assert.Equal(t, 1, f.spy.unwrapCount())
	assert.Equal(t, loads+1, f.store.getBoardKeyCalls.Load(), "the key is loaded from the database once")
	assert.Equal(t, misses+1, counterValue(t, metricCacheMisses))
	assert.Equal(t, hits+2, counterValue(t, metricCacheHits))
}

func TestCache_KeysExpireAfterTheTTLAndAreOverwritten(t *testing.T) {
	board := uuid.New()
	f := newCacheFixture(t, time.Minute, 0, board)

	f.open(board)
	f.clock.Advance(59 * time.Second)
	f.open(board)
	require.Equal(t, 1, f.spy.unwrapCount(), "still cached before the TTL ends")

	f.clock.Advance(2 * time.Minute)
	f.open(board)

	assert.Equal(t, 2, f.spy.unwrapCount(), "loaded again after the TTL")
	assert.True(t, isZero(f.spy.unwrapped(0)), "the expired key is overwritten with zeros")
	assert.False(t, isZero(f.spy.unwrapped(1)), "the key in use is not overwritten")
}

func TestCache_DefaultTTLIsTenMinutes(t *testing.T) {
	board := uuid.New()
	f := newCacheFixture(t, 0, 0, board)

	f.open(board)
	f.clock.Advance(9 * time.Minute)
	f.open(board)
	require.Equal(t, 1, f.spy.unwrapCount())

	f.clock.Advance(2 * time.Minute)
	f.open(board)
	assert.Equal(t, 2, f.spy.unwrapCount())
}

func TestCache_EvictsTheOldestKeyWhenFullAndOverwritesIt(t *testing.T) {
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	f := newCacheFixture(t, 0, 2, a, b, c)

	f.open(a)
	f.clock.Advance(time.Second)
	f.open(b)
	f.clock.Advance(time.Second)
	f.open(c)

	require.Equal(t, 3, f.spy.unwrapCount())
	assert.True(t, isZero(f.spy.unwrapped(0)), "the oldest key is evicted and overwritten")
	assert.False(t, isZero(f.spy.unwrapped(1)))
	assert.False(t, isZero(f.spy.unwrapped(2)))

	f.open(b)
	assert.Equal(t, 3, f.spy.unwrapCount(), "the younger keys stay cached")
	f.open(a)
	assert.Equal(t, 4, f.spy.unwrapCount(), "the evicted key is loaded again")
}

func TestCache_ForgetBoardRemovesAndOverwritesTheKey(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	f := newCacheFixture(t, 0, 0, a, b)
	f.open(a)
	f.open(b)

	f.svc.ForgetBoard(a)

	assert.True(t, isZero(f.spy.unwrapped(0)), "the forgotten key is overwritten")
	assert.False(t, isZero(f.spy.unwrapped(1)), "other boards keep their keys")
	f.open(a)
	f.open(b)
	assert.Equal(t, 3, f.spy.unwrapCount(), "only the forgotten board is loaded again")
}

func TestCache_ForgetBoardOfAnUncachedBoardIsHarmless(t *testing.T) {
	board := uuid.New()
	f := newCacheFixture(t, 0, 0, board)

	assert.NotPanics(t, func() { f.svc.ForgetBoard(uuid.New()) })
	f.open(board)
}

func TestCache_ConcurrentSealOpenEvictionAndForgetStayConsistent(t *testing.T) {
	keys := newTestKeys(t, 1)
	db, _ := newFakeDB(t, ModeOn)
	clock := newTestClock()
	spy := &keySpy{}
	cfg := onConfig(keys, 1)
	cfg.CacheSize = 2
	cfg.CacheTTL = time.Second
	s := startService(t, context.Background(), cfg, db, permissiveAudit(t), spy.options(clock))
	boards := make([]uuid.UUID, 6)
	for i := range boards {
		boards[i] = uuid.New()
	}

	type written struct {
		board, note uuid.UUID
		text        string
		sealed      []byte
	}
	var mu sync.Mutex
	var values []written
	var stop atomic.Bool
	var failures atomic.Int64
	var wg sync.WaitGroup
	for w := range 12 {
		wg.Go(func() {
			for i := range 40 {
				board := boards[rand.IntN(len(boards))]
				note := uuid.New()
				text := fmt.Sprintf("worker %d note %d", w, i)
				sealed, err := s.Seal(context.Background(), noteText, board, note, text)
				if err != nil {
					failures.Add(1)
					continue
				}
				mu.Lock()
				values = append(values, written{board, note, text, sealed})
				mu.Unlock()
				opened, err := s.Open(context.Background(), noteText, board, note, sealed)
				if err != nil || opened != text {
					failures.Add(1)
				}
			}
		})
	}
	var helpers sync.WaitGroup
	helpers.Go(func() {
		for !stop.Load() {
			s.ForgetBoard(boards[rand.IntN(len(boards))])
		}
	})
	helpers.Go(func() {
		for !stop.Load() {
			clock.Advance(500 * time.Millisecond)
			time.Sleep(50 * time.Microsecond)
		}
	})
	wg.Wait()
	stop.Store(true)
	helpers.Wait()

	assert.Zero(t, failures.Load(), "no operation may use a key that is overwritten meanwhile")

	// every value opens in a fresh replica, so none was sealed with a key that was overwritten meanwhile
	reader := startService(t, context.Background(), onConfig(keys, 1), db, permissiveAudit(t), options{})
	for _, v := range values {
		opened, err := reader.Open(context.Background(), noteText, v.board, v.note, v.sealed)
		require.NoError(t, err)
		require.Equal(t, v.text, opened)
	}
}
