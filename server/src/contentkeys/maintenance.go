package contentkeys

import (
	"context"
)

// StoredMode returns the mode stored by the replica that started last; an empty stored mode is ModeOff.
func StoredMode(ctx context.Context, db Database) (Mode, error) {
	panic("not implemented")
}

// OpenForMaintenance returns a Service for the encryption command line, which seals or opens stored values next to
// the running servers. mode is ModeOn (seal and open) or ModeDecrypt (open only).
//
// Like a start it checks the keyring against the stored check values and the key versions of the board keys, but it
// stores nothing: no mode, no check value, no audit entry and no heartbeat. The escrow confirmation is not checked,
// the servers did that. In mode on the active version needs a stored check value, so new board keys are only
// wrapped with a key a server has confirmed; otherwise it fails with ErrActiveKeyNotConfirmed.
func OpenForMaintenance(ctx context.Context, cfg Config, db Database, mode Mode) (*Service, error) {
	panic("not implemented")
}
