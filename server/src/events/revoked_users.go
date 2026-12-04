package events

import (
	"context"
	"sync"
	"time"

	"uuid"

	"scrumlr.io/server/logger"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/websocket"
)

// revokedCloseWait is how long CloseUser waits for the close handshakes before it returns and lets them finish in
// the background, so a client that does not answer cannot hold up further revocations.
const revokedCloseWait = time.Second

// revokedUsers remembers users whose connections were closed for RevokedUserTTL. It is guarded by the lock of the
// connection manager.
type revokedUsers struct {
	until map[uuid.UUID]time.Time
}

func newRevokedUsers() revokedUsers {
	return revokedUsers{until: make(map[uuid.UUID]time.Time)}
}

// revoke remembers the user and forgets expired users.
func (r *revokedUsers) revoke(clock timeprovider.TimeProvider, userId uuid.UUID) {
	now := clock.Now()
	for revokedId, until := range r.until {
		if !now.Before(until) {
			delete(r.until, revokedId)
		}
	}
	r.until[userId] = now.Add(RevokedUserTTL)
}

// contains reports whether the user was revoked within RevokedUserTTL.
func (r *revokedUsers) contains(clock timeprovider.TimeProvider, userId uuid.UUID) bool {
	until, exists := r.until[userId]
	if !exists {
		return false
	}
	if clock.Now().Before(until) {
		return true
	}
	delete(r.until, userId)
	return false
}

// closeRevokedConnections closes the connections in parallel with websocket.StatusAccountDeleted and waits at most
// revokedCloseWait for them.
func closeRevokedConnections(ctx context.Context, userId uuid.UUID, connections []websocket.Connection) {
	if len(connections) == 0 {
		return
	}
	log := logger.FromContext(ctx)

	var wg sync.WaitGroup
	for _, connection := range connections {
		wg.Go(func() {
			err := connection.CloseWithStatus(websocket.StatusAccountDeleted, AccountDeletedCloseReason)
			if err != nil {
				log.Debugw("unable to close connection of revoked user", "user", userId, "err", err)
			}
		})
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(revokedCloseWait):
		log.Warnw("connections of revoked user are still closing", "user", userId)
	}
}

// rejectRevokedConnection closes the connection of a revoked user that tried to register.
func rejectRevokedConnection(ctx context.Context, connection websocket.Connection, userId uuid.UUID) {
	logger.FromContext(ctx).Infow("rejected connection of revoked user", "user", userId)
	err := connection.CloseWithStatus(websocket.StatusAccountDeleted, AccountDeletedCloseReason)
	if err != nil {
		logger.FromContext(ctx).Debugw("unable to close connection of revoked user", "user", userId, "err", err)
	}
}
