package events

import (
	"sync"

	"uuid"
)

type presenceKey struct {
	board uuid.UUID
	user  uuid.UUID
}

type presenceEntry struct {
	// mux serializes joins and leaves of one user on one board, including the
	// callbacks that persist the connection state, so that a stale "disconnected"
	// can never overwrite the "connected" of a newer connection.
	mux         sync.Mutex
	connections int
	// pending counts the goroutines that hold or wait for mux; the entry may only be
	// removed from the tracker when nobody references it anymore.
	pending int
}

// presenceTracker counts the open websocket connections per user and board on this
// server instance. A user is connected while at least one connection is open.
type presenceTracker struct {
	mux     sync.Mutex
	entries map[presenceKey]*presenceEntry
}

func newPresenceTracker() *presenceTracker {
	return &presenceTracker{entries: make(map[presenceKey]*presenceEntry)}
}

// Join records a new connection and calls connect while holding the user's lock.
func (tracker *presenceTracker) Join(boardId, userId uuid.UUID, connect func()) {
	tracker.withEntry(presenceKey{board: boardId, user: userId}, func(entry *presenceEntry) {
		entry.connections++
		connect()
	})
}

// Leave records a closed connection and calls disconnect, while holding the user's
// lock, only if it was the last open connection of the user on the board.
func (tracker *presenceTracker) Leave(boardId, userId uuid.UUID, disconnect func()) {
	tracker.withEntry(presenceKey{board: boardId, user: userId}, func(entry *presenceEntry) {
		if entry.connections == 0 {
			return
		}
		entry.connections--
		if entry.connections == 0 {
			disconnect()
		}
	})
}

func (tracker *presenceTracker) withEntry(key presenceKey, action func(entry *presenceEntry)) {
	tracker.mux.Lock()
	entry, exists := tracker.entries[key]
	if !exists {
		entry = &presenceEntry{}
		tracker.entries[key] = entry
	}
	entry.pending++
	tracker.mux.Unlock()

	// release in defers, so a panicking callback cannot leave the user's lock held
	defer tracker.release(key, entry)

	entry.mux.Lock()
	defer entry.mux.Unlock()
	action(entry)
}

func (tracker *presenceTracker) release(key presenceKey, entry *presenceEntry) {
	tracker.mux.Lock()
	defer tracker.mux.Unlock()

	entry.pending--
	// With pending == 0 nobody else can hold or acquire entry.mux (a new caller has to
	// take tracker.mux first), so reading connections here is race free.
	if entry.pending == 0 && entry.connections == 0 {
		delete(tracker.entries, key)
	}
}
