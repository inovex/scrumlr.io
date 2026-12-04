package auth

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"uuid"

	"scrumlr.io/server/timeprovider"
)

// UserExistenceCacheTTL is how long a replica trusts that a user exists without asking the database again.
const UserExistenceCacheTTL = 5 * time.Second

// UserExistenceChecker tells whether a signed-in user still exists.
type UserExistenceChecker interface {
	// UserExists reports whether the user exists. A failed lookup returns an error, never "does not exist".
	UserExists(ctx context.Context, userID uuid.UUID) (bool, error)
}

// ExistingUserIDsLookup returns the ids of the given users that exist, e.g. users.UserService.
type ExistingUserIDsLookup interface {
	GetExistingUserIDs(ctx context.Context, userIDs []uuid.UUID) ([]uuid.UUID, error)
}

// NewUserExistenceChecker checks the existence of users with the given lookup.
func NewUserExistenceChecker(lookup ExistingUserIDsLookup) UserExistenceChecker {
	return &userExistenceLookup{lookup: lookup}
}

type userExistenceLookup struct {
	lookup ExistingUserIDsLookup
}

func (l *userExistenceLookup) UserExists(ctx context.Context, userID uuid.UUID) (bool, error) {
	existing, err := l.lookup.GetExistingUserIDs(ctx, []uuid.UUID{userID})
	if err != nil {
		return false, fmt.Errorf("unable to look up user %s: %w", userID, err)
	}
	return slices.Contains(existing, userID), nil
}

// minSweepSize is the number of cache entries from which expired entries are removed.
const minSweepSize = 1024

// CachedUserExistenceChecker remembers existing users for UserExistenceCacheTTL. Users that do not exist and failed
// lookups are not cached.
type CachedUserExistenceChecker struct {
	next  UserExistenceChecker
	clock timeprovider.TimeProvider

	mux sync.Mutex
	// checkedAt is the time each cached user was found to exist
	checkedAt map[uuid.UUID]time.Time
	// generation changes with every invalidation, so a lookup that raced with an invalidation is not cached
	generation uint64
	// sweepAt is the number of entries from which expired entries are removed
	sweepAt int
}

func NewCachedUserExistenceChecker(next UserExistenceChecker, clock timeprovider.TimeProvider) *CachedUserExistenceChecker {
	return &CachedUserExistenceChecker{
		next:      next,
		clock:     clock,
		checkedAt: make(map[uuid.UUID]time.Time),
		sweepAt:   minSweepSize,
	}
}

func (c *CachedUserExistenceChecker) UserExists(ctx context.Context, userID uuid.UUID) (bool, error) {
	c.mux.Lock()
	checkedAt, cached := c.checkedAt[userID]
	if cached && c.clock.Now().Sub(checkedAt) < UserExistenceCacheTTL {
		c.mux.Unlock()
		return true, nil
	}
	if cached {
		delete(c.checkedAt, userID)
	}
	generation := c.generation
	c.mux.Unlock()

	exists, err := c.next.UserExists(ctx, userID)
	if err != nil || !exists {
		return exists, err
	}

	c.mux.Lock()
	defer c.mux.Unlock()
	if c.generation == generation {
		c.checkedAt[userID] = c.clock.Now()
		c.sweepExpired()
	}
	return true, nil
}

// Invalidate forgets that the user exists, so the next check asks again.
func (c *CachedUserExistenceChecker) Invalidate(userID uuid.UUID) {
	c.mux.Lock()
	defer c.mux.Unlock()
	delete(c.checkedAt, userID)
	c.generation++
}

// sweepExpired removes expired entries once the cache grew, so users that stopped sending requests are not kept.
// The caller holds the lock.
func (c *CachedUserExistenceChecker) sweepExpired() {
	if len(c.checkedAt) < c.sweepAt {
		return
	}
	now := c.clock.Now()
	for userID, checkedAt := range c.checkedAt {
		if now.Sub(checkedAt) >= UserExistenceCacheTTL {
			delete(c.checkedAt, userID)
		}
	}
	c.sweepAt = max(minSweepSize, 2*len(c.checkedAt))
}
