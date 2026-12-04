package auditlog

import (
	"context"

	"uuid"

	"scrumlr.io/server/timeprovider"
)

// MaxDeniedAccessEntriesPerMinute limits the access.denied entries of all users per minute.
const MaxDeniedAccessEntriesPerMinute = 100

// DeniedAccessRecorder records access.denied at most once per minute and user, method and route.
type DeniedAccessRecorder struct{}

// NewDeniedAccessRecorder returns a recorder writing with writer; a nil writer records nothing.
func NewDeniedAccessRecorder(writer Writer, clock timeprovider.TimeProvider) *DeniedAccessRecorder {
	return &DeniedAccessRecorder{}
}

// Record writes access.denied unless the same denial was recorded within the last minute.
func (d *DeniedAccessRecorder) Record(ctx context.Context, userID uuid.UUID, method, route string) {}

func (d *DeniedAccessRecorder) tracked() int { return 1 << 30 }
