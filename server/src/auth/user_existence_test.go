package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/users"
)

var _ ExistingUserIDsLookup = users.UserService(nil)

func TestUserExistenceChecker_ExistingUser(t *testing.T) {
	userID := uuid.New()
	lookup := users.NewMockUserService(t)
	lookup.EXPECT().GetExistingUserIDs(mock.Anything, []uuid.UUID{userID}).Return([]uuid.UUID{userID}, nil)

	exists, err := NewUserExistenceChecker(lookup).UserExists(t.Context(), userID)

	require.NoError(t, err)
	assert.True(t, exists)
}

func TestUserExistenceChecker_DeletedUser(t *testing.T) {
	userID := uuid.New()
	lookup := users.NewMockUserService(t)
	lookup.EXPECT().GetExistingUserIDs(mock.Anything, []uuid.UUID{userID}).Return([]uuid.UUID{}, nil)

	exists, err := NewUserExistenceChecker(lookup).UserExists(t.Context(), userID)

	require.NoError(t, err)
	assert.False(t, exists)
}

func TestUserExistenceChecker_LookupErrorIsNoDeletedUser(t *testing.T) {
	userID := uuid.New()
	lookupErr := errors.New("database unavailable")
	lookup := users.NewMockUserService(t)
	lookup.EXPECT().GetExistingUserIDs(mock.Anything, []uuid.UUID{userID}).Return(nil, lookupErr)

	_, err := NewUserExistenceChecker(lookup).UserExists(t.Context(), userID)

	assert.ErrorIs(t, err, lookupErr)
}

// cacheFixture is a cache in front of a checker mock with a controllable clock.
type cacheFixture struct {
	next  *MockUserExistenceChecker
	cache *CachedUserExistenceChecker

	mux sync.Mutex
	now time.Time
}

func newCacheFixture(t *testing.T) *cacheFixture {
	f := &cacheFixture{
		next: NewMockUserExistenceChecker(t),
		now:  time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC),
	}
	clock := timeprovider.NewMockTimeProvider(t)
	clock.EXPECT().Now().RunAndReturn(func() time.Time {
		f.mux.Lock()
		defer f.mux.Unlock()
		return f.now
	}).Maybe()
	f.cache = NewCachedUserExistenceChecker(f.next, clock)
	return f
}

func (f *cacheFixture) advance(d time.Duration) {
	f.mux.Lock()
	defer f.mux.Unlock()
	f.now = f.now.Add(d)
}

func (f *cacheFixture) exists(t *testing.T, userID uuid.UUID) bool {
	t.Helper()
	exists, err := f.cache.UserExists(t.Context(), userID)
	require.NoError(t, err)
	return exists
}

func TestUserExistenceCacheTTLIsFiveSeconds(t *testing.T) {
	assert.Equal(t, 5*time.Second, UserExistenceCacheTTL)
}

func TestCachedUserExistenceChecker_RemembersExistingUsersWithinTheTTL(t *testing.T) {
	f := newCacheFixture(t)
	userID := uuid.New()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(true, nil).Once()

	assert.True(t, f.exists(t, userID))
	f.advance(4 * time.Second)
	assert.True(t, f.exists(t, userID), "the second check within 5 s must not ask the database again")
}

func TestCachedUserExistenceChecker_AsksAgainAfterTheTTL(t *testing.T) {
	f := newCacheFixture(t)
	userID := uuid.New()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(true, nil).Once()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(false, nil).Once()

	assert.True(t, f.exists(t, userID))
	f.advance(UserExistenceCacheTTL)
	assert.False(t, f.exists(t, userID), "an expired entry must be looked up again")
}

func TestCachedUserExistenceChecker_DoesNotCacheDeletedUsers(t *testing.T) {
	f := newCacheFixture(t)
	userID := uuid.New()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(false, nil).Once()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(true, nil).Once()

	assert.False(t, f.exists(t, userID))
	assert.True(t, f.exists(t, userID), "a negative result must not be cached")
}

func TestCachedUserExistenceChecker_DoesNotCacheLookupErrors(t *testing.T) {
	f := newCacheFixture(t)
	userID := uuid.New()
	lookupErr := errors.New("database unavailable")
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(false, lookupErr).Once()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(true, nil).Once()

	_, err := f.cache.UserExists(t.Context(), userID)
	assert.ErrorIs(t, err, lookupErr)
	assert.True(t, f.exists(t, userID))
}

func TestCachedUserExistenceChecker_CachesPerUser(t *testing.T) {
	f := newCacheFixture(t)
	existing := uuid.New()
	deleted := uuid.New()
	f.next.EXPECT().UserExists(mock.Anything, existing).Return(true, nil).Once()
	f.next.EXPECT().UserExists(mock.Anything, deleted).Return(false, nil).Once()

	assert.True(t, f.exists(t, existing))
	assert.False(t, f.exists(t, deleted), "a cached user must not make other users exist")
}

func TestCachedUserExistenceChecker_InvalidateForgetsTheUser(t *testing.T) {
	f := newCacheFixture(t)
	userID := uuid.New()
	otherUserID := uuid.New()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(true, nil).Once()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(false, nil).Once()
	f.next.EXPECT().UserExists(mock.Anything, otherUserID).Return(true, nil).Once()

	assert.True(t, f.exists(t, userID))
	assert.True(t, f.exists(t, otherUserID))

	f.cache.Invalidate(userID)

	assert.False(t, f.exists(t, userID), "the next check after a revocation must ask the database")
	assert.True(t, f.exists(t, otherUserID), "other users stay cached")
}

func TestCachedUserExistenceChecker_InvalidateUnknownUserIsNoOp(t *testing.T) {
	f := newCacheFixture(t)

	assert.NotPanics(t, func() {
		f.cache.Invalidate(uuid.New())
		f.cache.Invalidate(uuid.New())
	})
}

// Run with -race.
func TestCachedUserExistenceChecker_ConcurrentChecksAndInvalidations(t *testing.T) {
	f := newCacheFixture(t)
	userID := uuid.New()
	f.next.EXPECT().UserExists(mock.Anything, userID).Return(true, nil)

	ctx := context.Background()
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			exists, err := f.cache.UserExists(ctx, userID)
			assert.NoError(t, err)
			assert.True(t, exists)
		})
		wg.Go(func() {
			f.cache.Invalidate(userID)
		})
	}
	wg.Wait()
}
