package notes

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scrumlr.io/server/contentkeys"
)

// pacerClock is a manual clock whose sleep advances the time.
type pacerClock struct {
	mu     sync.Mutex
	now    time.Time
	sleeps []time.Duration
}

func (c *pacerClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *pacerClock) Sleep(_ context.Context, d time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sleeps = append(c.sleeps, d)
	c.now = c.now.Add(d)
	return nil
}

func (c *pacerClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newPacer(perSecond int, clock *pacerClock) *rowPacer {
	return &rowPacer{perSecond: perSecond, now: clock.Now, sleep: clock.Sleep}
}

func TestRowPacer_SpreadsTheRowsOverTheRate(t *testing.T) {
	clock := &pacerClock{now: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	pacer := newPacer(100, clock)

	require.NoError(t, pacer.wait(context.Background(), 50))
	require.NoError(t, pacer.wait(context.Background(), 50))

	assert.Equal(t, []time.Duration{500 * time.Millisecond, 500 * time.Millisecond}, clock.sleeps,
		"100 rows at 100 rows per second take a second")
}

func TestRowPacer_CountsTheTimeTheWorkTookAlready(t *testing.T) {
	clock := &pacerClock{now: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	pacer := newPacer(100, clock)

	require.NoError(t, pacer.wait(context.Background(), 100))
	clock.Advance(400 * time.Millisecond) // the next batch took 400 ms
	require.NoError(t, pacer.wait(context.Background(), 100))

	assert.Equal(t, []time.Duration{time.Second, 600 * time.Millisecond}, clock.sleeps)
}

func TestRowPacer_DoesNotCatchUpAfterAStall(t *testing.T) {
	clock := &pacerClock{now: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}
	pacer := newPacer(10, clock)

	require.NoError(t, pacer.wait(context.Background(), 10))
	clock.Advance(time.Minute) // the next batch was slow, e.g. because of the database
	require.NoError(t, pacer.wait(context.Background(), 10))
	require.NoError(t, pacer.wait(context.Background(), 10)) // a fast batch right after the stall

	assert.Equal(t, []time.Duration{time.Second, time.Second}, clock.sleeps,
		"a slow batch needs no pause, but it is no credit for a burst afterwards")
}

func TestRowPacer_WithoutALimitNeverWaits(t *testing.T) {
	clock := &pacerClock{now: time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)}

	require.NoError(t, newPacer(0, clock).wait(context.Background(), 500))
	var none *rowPacer
	require.NoError(t, none.wait(context.Background(), 500))

	assert.Empty(t, clock.sleeps)
}

func TestRowPacer_StopsWaitingWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	pacer := &rowPacer{perSecond: 1, now: time.Now, sleep: func(ctx context.Context, _ time.Duration) error { return ctx.Err() }}

	assert.ErrorIs(t, pacer.wait(ctx, 10), context.Canceled)
}

func TestConversionOptions_DefaultsAndLimits(t *testing.T) {
	tests := []struct {
		name     string
		options  ConversionOptions
		expected ConversionOptions
		invalid  bool
	}{
		{name: "defaults", options: ConversionOptions{}, expected: ConversionOptions{BatchSize: MaxConversionBatchSize, Workers: 1}},
		{name: "explicit values", options: ConversionOptions{BatchSize: 50, Workers: 4, MaxRowsPerSecond: 1000},
			expected: ConversionOptions{BatchSize: 50, Workers: 4, MaxRowsPerSecond: 1000}},
		{name: "a rate below the batch size shrinks the batches, so a transaction stays short",
			options:  ConversionOptions{MaxRowsPerSecond: 20},
			expected: ConversionOptions{BatchSize: 20, Workers: 1, MaxRowsPerSecond: 20}},
		{name: "batches larger than the maximum", options: ConversionOptions{BatchSize: MaxConversionBatchSize + 1}, invalid: true},
		{name: "negative batch size", options: ConversionOptions{BatchSize: -1}, invalid: true},
		{name: "negative workers", options: ConversionOptions{Workers: -1}, invalid: true},
		{name: "the most workers", options: ConversionOptions{Workers: MaxConversionWorkers},
			expected: ConversionOptions{BatchSize: MaxConversionBatchSize, Workers: MaxConversionWorkers}},
		{name: "more workers than allowed", options: ConversionOptions{Workers: MaxConversionWorkers + 1}, invalid: true},
		{name: "negative rate", options: ConversionOptions{MaxRowsPerSecond: -1}, invalid: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := tt.options.normalized()
			if tt.invalid {
				assert.ErrorIs(t, err, ErrInvalidConversionOptions)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.expected, got)
		})
	}
}

func TestEncryptStoredNotes_NeedsACipherInModeOn(t *testing.T) {
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOff, contentkeys.ModeDecrypt} {
		t.Run(string(mode), func(t *testing.T) {
			cipher := NewMockNoteTextCipher(t)
			cipher.EXPECT().Mode().Return(mode)

			// no database: the mode is checked before anything is read
			_, err := EncryptStoredNotes(context.Background(), nil, cipher, ConversionOptions{})

			assert.ErrorIs(t, err, ErrConversionMode)
		})
	}
}

func TestDecryptStoredNotes_NeedsACipherInModeDecrypt(t *testing.T) {
	for _, mode := range []contentkeys.Mode{contentkeys.ModeOff, contentkeys.ModeOn} {
		t.Run(string(mode), func(t *testing.T) {
			cipher := NewMockNoteTextCipher(t)
			cipher.EXPECT().Mode().Return(mode)

			_, err := DecryptStoredNotes(context.Background(), nil, cipher, ConversionOptions{})

			assert.ErrorIs(t, err, ErrConversionMode)
		})
	}
}

func TestEncryptStoredNotes_RefusesInvalidOptionsBeforeReading(t *testing.T) {
	cipher := NewMockNoteTextCipher(t)
	cipher.EXPECT().Mode().Return(contentkeys.ModeOn).Maybe()

	_, err := EncryptStoredNotes(context.Background(), nil, cipher, ConversionOptions{Workers: -1})

	assert.ErrorIs(t, err, ErrInvalidConversionOptions)
}
