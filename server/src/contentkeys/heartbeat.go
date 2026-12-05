package contentkeys

import (
	"context"
	"time"
)

// startHeartbeat reports the instance, its release, mode and active key right away and then every
// HeartbeatInterval until Close.
func (s *Service) startHeartbeat(ctx context.Context, cfg Config) {
	replica := DatabaseReplica{InstanceID: cfg.InstanceID, Release: cfg.Release, Mode: s.mode}
	if s.ring != nil {
		active := s.ring.ActiveVersion()
		if fp, err := s.ring.Fingerprint(active); err == nil {
			replica.KeyringFingerprint = &fp
			replica.ActiveKEKVersion = &active
		}
	}

	// keep the logger of ctx, but not its cancellation
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.stopHeartbeat = cancel
	s.heartbeatDone = make(chan struct{})
	go func() {
		defer close(s.heartbeatDone)
		beat := func() {
			if err := s.db.UpsertReplica(ctx, replica); err != nil && ctx.Err() == nil {
				s.log.Warnw("unable to report the content encryption heartbeat", "instance", replica.InstanceID, "error", err)
			}
		}
		beat()
		ticker := time.NewTicker(cfg.HeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				beat()
			}
		}
	}()
}
