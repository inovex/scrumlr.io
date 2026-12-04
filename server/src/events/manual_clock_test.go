package events

import (
	"sync"
	"testing"
	"time"

	"scrumlr.io/server/timeprovider"
)

// manualClock is a time provider whose time only moves when the test advances it.
type manualClock struct {
	*timeprovider.MockTimeProvider

	mux sync.Mutex
	now time.Time
}

func newManualClock(t *testing.T) *manualClock {
	clock := &manualClock{
		MockTimeProvider: timeprovider.NewMockTimeProvider(t),
		now:              time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC),
	}
	clock.EXPECT().Now().RunAndReturn(func() time.Time {
		clock.mux.Lock()
		defer clock.mux.Unlock()
		return clock.now
	}).Maybe()
	return clock
}

func (c *manualClock) advance(d time.Duration) {
	c.mux.Lock()
	defer c.mux.Unlock()
	c.now = c.now.Add(d)
}
