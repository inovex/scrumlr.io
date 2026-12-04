package auditlog

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// manualClock is a time provider whose time only moves when the test says so.
type manualClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) NewTimer(d time.Duration) *time.Timer { return time.NewTimer(d) }

func (c *manualClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// countDeniedWrites accepts every write and counts the entries per route.
func countDeniedWrites(writer *MockWriter) *[]Entry {
	var mu sync.Mutex
	var entries []Entry
	writer.EXPECT().Write(mock.Anything, mock.Anything).
		Run(func(_ context.Context, entry Entry) {
			mu.Lock()
			defer mu.Unlock()
			entries = append(entries, entry)
		}).
		Return(uuid.New(), nil).Maybe()
	return &entries
}

func TestDeniedAccessRecorder_RepeatedDenialsWithinAMinuteAreRecordedOnce(t *testing.T) {
	writer := NewMockWriter(t)
	entries := countDeniedWrites(writer)
	clock := &manualClock{now: baseTime}
	recorder := NewDeniedAccessRecorder(writer, clock)
	user := uuid.New()

	for i := 0; i < 100; i++ {
		recorder.Record(t.Context(), user, "GET", "/admin/settings")
		clock.advance(500 * time.Millisecond)
	}

	assert.Len(t, *entries, 1)
	assert.Equal(t, AccessDenied(user, "GET", "/admin/settings"), (*entries)[0])
}

func TestDeniedAccessRecorder_OtherRoutesMethodsAndUsersAreRecordedSeparately(t *testing.T) {
	writer := NewMockWriter(t)
	entries := countDeniedWrites(writer)
	recorder := NewDeniedAccessRecorder(writer, &manualClock{now: baseTime})
	user := uuid.New()

	recorder.Record(t.Context(), user, "GET", "/admin/settings")
	recorder.Record(t.Context(), user, "PUT", "/admin/settings")
	recorder.Record(t.Context(), user, "GET", "/admin/users/{id}")
	recorder.Record(t.Context(), uuid.New(), "GET", "/admin/settings")

	assert.Len(t, *entries, 4)
}

func TestDeniedAccessRecorder_RecordsAgainAfterTheWindow(t *testing.T) {
	writer := NewMockWriter(t)
	entries := countDeniedWrites(writer)
	clock := &manualClock{now: baseTime}
	recorder := NewDeniedAccessRecorder(writer, clock)
	user := uuid.New()

	recorder.Record(t.Context(), user, "GET", "/admin/settings")
	clock.advance(59 * time.Second)
	recorder.Record(t.Context(), user, "GET", "/admin/settings")
	clock.advance(time.Second)
	recorder.Record(t.Context(), user, "GET", "/admin/settings")

	assert.Len(t, *entries, 2)
}

func TestDeniedAccessRecorder_LimitsAllDenialsPerMinute(t *testing.T) {
	writer := NewMockWriter(t)
	entries := countDeniedWrites(writer)
	clock := &manualClock{now: baseTime}
	recorder := NewDeniedAccessRecorder(writer, clock)

	for i := 0; i < MaxDeniedAccessEntriesPerMinute+50; i++ {
		recorder.Record(t.Context(), uuid.New(), "GET", fmt.Sprintf("/admin/route-%d", i))
	}
	assert.Len(t, *entries, MaxDeniedAccessEntriesPerMinute, "denials beyond the limit are not recorded")

	clock.advance(time.Minute)
	recorder.Record(t.Context(), uuid.New(), "GET", "/admin/settings")
	assert.Len(t, *entries, MaxDeniedAccessEntriesPerMinute+1, "the limit applies per minute")
}

func TestDeniedAccessRecorder_ForgetsExpiredDenials(t *testing.T) {
	writer := NewMockWriter(t)
	countDeniedWrites(writer)
	clock := &manualClock{now: baseTime}
	recorder := NewDeniedAccessRecorder(writer, clock)

	for minute := 0; minute < 5; minute++ {
		for i := 0; i < MaxDeniedAccessEntriesPerMinute; i++ {
			recorder.Record(t.Context(), uuid.New(), "GET", "/admin/settings")
		}
		clock.advance(time.Minute)
	}

	assert.LessOrEqual(t, recorder.tracked(), 2*MaxDeniedAccessEntriesPerMinute, "the memory is bounded")
}

func TestDeniedAccessRecorder_WithoutWriterRecordsNothing(t *testing.T) {
	recorder := NewDeniedAccessRecorder(nil, &manualClock{now: baseTime})

	assert.NotPanics(t, func() { recorder.Record(t.Context(), uuid.New(), "GET", "/admin/settings") })
}
