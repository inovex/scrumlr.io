package events

import (
	"sync"

	"uuid"
)

type sessionLockKey struct {
	board uuid.UUID
	user  uuid.UUID
}

type sessionLock struct {
	mux sync.Mutex
	// refs counts the callers holding or waiting for mux; the lock is dropped from the
	// map once nobody references it anymore.
	refs int
}

// sessionLocks serializes the connection changes of one user on one board. Registering a
// connection and persisting "connected", or unregistering it and persisting "disconnected"
// only when it was the last one, must not interleave: otherwise a stale disconnect of a
// closing tab can overwrite the connect of a new tab, and the user is shown offline.
type sessionLocks struct {
	mux   sync.Mutex
	locks map[sessionLockKey]*sessionLock
}

func newSessionLocks() *sessionLocks {
	return &sessionLocks{locks: make(map[sessionLockKey]*sessionLock)}
}

// with runs action while holding the lock of the given board and user.
func (locks *sessionLocks) with(boardId, userId uuid.UUID, action func()) {
	key := sessionLockKey{board: boardId, user: userId}

	locks.mux.Lock()
	lock, exists := locks.locks[key]
	if !exists {
		lock = &sessionLock{}
		locks.locks[key] = lock
	}
	lock.refs++
	locks.mux.Unlock()

	// released in defers, so a panicking action cannot leave the user's lock held
	defer locks.release(key, lock)

	lock.mux.Lock()
	defer lock.mux.Unlock()
	action()
}

func (locks *sessionLocks) release(key sessionLockKey, lock *sessionLock) {
	locks.mux.Lock()
	defer locks.mux.Unlock()

	lock.refs--
	if lock.refs == 0 {
		delete(locks.locks, key)
	}
}

func (locks *sessionLocks) size() int {
	locks.mux.Lock()
	defer locks.mux.Unlock()
	return len(locks.locks)
}
