package auth

import (
	"context"
	"errors"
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
	return false, errors.New("not implemented")
}

// CachedUserExistenceChecker remembers existing users for UserExistenceCacheTTL. Users that do not exist and failed
// lookups are not cached.
type CachedUserExistenceChecker struct {
	next  UserExistenceChecker
	clock timeprovider.TimeProvider
}

func NewCachedUserExistenceChecker(next UserExistenceChecker, clock timeprovider.TimeProvider) *CachedUserExistenceChecker {
	return &CachedUserExistenceChecker{next: next, clock: clock}
}

func (c *CachedUserExistenceChecker) UserExists(ctx context.Context, userID uuid.UUID) (bool, error) {
	return false, errors.New("not implemented")
}

// Invalidate forgets that the user exists, so the next check asks again.
func (c *CachedUserExistenceChecker) Invalidate(userID uuid.UUID) {
}
