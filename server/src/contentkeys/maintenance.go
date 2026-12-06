package contentkeys

import (
	"context"
	"fmt"
	"slices"

	"github.com/uptrace/bun"

	"scrumlr.io/server/logger"
)

// StoredMode returns the mode stored by the replica that started last; an empty stored mode is ModeOff.
// It reads the mode under the row lock of the stored mode, so it never sees a change that is not committed yet.
func StoredMode(ctx context.Context, db Database) (Mode, error) {
	var mode Mode
	err := db.WithModeLock(ctx, func(_ context.Context, _ bun.IDB, stored Mode) error {
		mode = stored
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("unable to read the content encryption mode: %w", err)
	}
	if mode == "" {
		mode = ModeOff
	}
	return mode, nil
}

// OpenForMaintenance returns a Service for the encryption command line, which seals or opens stored values next to
// the running servers. mode is ModeOn (seal and open) or ModeDecrypt (open only).
//
// Like a start it checks the keyring against the stored check values and the key versions of the board keys, but it
// stores nothing: no mode, no check value, no audit entry and no heartbeat. The escrow confirmation is not checked,
// the servers did that. In mode on the active version needs a stored check value, so new board keys are only
// wrapped with a key a server has confirmed; otherwise it fails with ErrActiveKeyNotConfirmed. In mode on every
// replica that is not stale must also run with the same active version and fingerprint as the command line, so no
// server meets a board key wrapped with a key it lacks; otherwise it fails with ErrRolloutIncomplete.
func OpenForMaintenance(ctx context.Context, cfg Config, db Database, mode Mode) (*Service, error) {
	if mode != ModeOn && mode != ModeDecrypt {
		return nil, fmt.Errorf("%w %q: maintenance needs mode on or decrypt", ErrInvalidMode, mode)
	}
	cfg.Mode = mode
	cfg, opts, err := withDefaults(cfg, options{hostname: func() (string, error) { return "command-line", nil }})
	if err != nil {
		return nil, err
	}

	ring, err := LoadKeyring(cfg)
	if err != nil {
		return nil, err
	}
	if ring == nil {
		return nil, fmt.Errorf("%w: mode %s needs the keys or the keys file", ErrKeyringRequired, mode)
	}

	// the escrow confirmation is checked by the servers only
	check := cfg
	check.Mode = ModeDecrypt
	missing, err := checkKeyring(ctx, check, db, ring)
	if err != nil {
		ring.Close()
		return nil, err
	}
	active := ring.ActiveVersion()
	if mode == ModeOn && slices.ContainsFunc(missing, func(c DatabaseKeyCheck) bool { return c.KEKVersion == active }) {
		ring.Close()
		return nil, fmt.Errorf("%w: no check value is stored for the active version %d; "+
			"start a server with this key first, so it is confirmed and recorded", ErrActiveKeyNotConfirmed, active)
	}
	if mode == ModeOn {
		if err := checkLiveReplicasUseActiveKey(ctx, db, ring, cfg.HeartbeatInterval, "maintenance"); err != nil {
			ring.Close()
			return nil, err
		}
	}

	s := &Service{
		mode:       mode,
		db:         db,
		ring:       ring,
		wrapper:    opts.newWrapper(ring),
		cache:      newKeyCache(cfg.CacheTTL, cfg.CacheSize, opts.now),
		log:        logger.FromContext(ctx),
		newDataKey: opts.newDataKey,
	}
	// no heartbeat: the command line is no replica
	s.stopHeartbeat = func() {}
	s.heartbeatDone = make(chan struct{})
	close(s.heartbeatDone)
	return s, nil
}
