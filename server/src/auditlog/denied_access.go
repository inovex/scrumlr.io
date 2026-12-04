package auditlog

import (
	"context"
	"sync"
	"time"

	"uuid"

	"scrumlr.io/server/logger"
	"scrumlr.io/server/timeprovider"
)

const (
	// DeniedAccessWindow is the time within which the same denial (user, method, route) is recorded once.
	DeniedAccessWindow = time.Minute
	// MaxDeniedAccessEntriesPerMinute limits the access.denied entries of all users per minute, so that a client
	// trying many routes cannot flood the audit log.
	MaxDeniedAccessEntriesPerMinute = 100
)

type deniedAccessKey struct {
	user   uuid.UUID
	method string
	route  string
}

// DeniedAccessRecorder records access.denied at most once per DeniedAccessWindow and user, method and route, and
// at most MaxDeniedAccessEntriesPerMinute times per minute overall (best effort). It only remembers the denials
// of the current window, so its memory is bounded by the overall limit. Each replica counts on its own.
type DeniedAccessRecorder struct {
	writer Writer
	clock  timeprovider.TimeProvider

	mu sync.Mutex
	// recorded holds when a denial was last recorded
	recorded    map[deniedAccessKey]time.Time
	minuteStart time.Time
	minuteCount int
	limitLogged bool
}

// NewDeniedAccessRecorder returns a recorder writing with writer; a nil writer records nothing.
func NewDeniedAccessRecorder(writer Writer, clock timeprovider.TimeProvider) *DeniedAccessRecorder {
	return &DeniedAccessRecorder{writer: writer, clock: clock, recorded: map[deniedAccessKey]time.Time{}}
}

// Record writes access.denied unless the same denial was recorded within DeniedAccessWindow or the overall limit
// of the current minute is reached.
func (d *DeniedAccessRecorder) Record(ctx context.Context, userID uuid.UUID, method, route string) {
	if d == nil || d.writer == nil {
		return
	}
	if !d.admit(ctx, deniedAccessKey{user: userID, method: method, route: route}) {
		return
	}
	WriteBestEffort(ctx, d.writer, AccessDenied(userID, method, route))
}

// admit decides whether a denial is recorded and remembers it.
func (d *DeniedAccessRecorder) admit(ctx context.Context, key deniedAccessKey) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := d.clock.Now()

	if now.Sub(d.minuteStart) >= time.Minute {
		d.minuteStart = now
		d.minuteCount = 0
		d.limitLogged = false
		d.forgetExpired(now)
	}

	if last, ok := d.recorded[key]; ok && now.Sub(last) < DeniedAccessWindow {
		return false
	}
	if d.minuteCount >= MaxDeniedAccessEntriesPerMinute {
		if !d.limitLogged {
			d.limitLogged = true
			logger.FromContext(ctx).Warnw("too many denied requests to the admin area, further denials of this minute are not recorded in the audit log",
				"limit", MaxDeniedAccessEntriesPerMinute)
		}
		return false
	}

	d.minuteCount++
	d.recorded[key] = now
	return true
}

func (d *DeniedAccessRecorder) forgetExpired(now time.Time) {
	for key, last := range d.recorded {
		if now.Sub(last) >= DeniedAccessWindow {
			delete(d.recorded, key)
		}
	}
}

// tracked returns the number of remembered denials.
func (d *DeniedAccessRecorder) tracked() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.recorded)
}
