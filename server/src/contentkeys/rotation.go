package contentkeys

import (
	"context"
	"time"

	"scrumlr.io/server/contentcrypto"
)

// DefaultRewrapBatchSize is the number of board keys Rewrap reads per batch when RewrapOptions.BatchSize is zero.
const DefaultRewrapBatchSize = 500

// RewrapOptions configures Rewrap.
type RewrapOptions struct {
	// BatchSize is the number of board keys read per batch; zero or less uses DefaultRewrapBatchSize.
	BatchSize int
	// DryRun only counts the board keys that would be rewrapped and checks that they can be unwrapped.
	DryRun bool
	// MaxPerSecond limits the rewrapped board keys per second; zero or less means no limit.
	MaxPerSecond int
}

// RewrapResult reports a run of Rewrap.
type RewrapResult struct {
	// Rewrapped is the number of board keys wrapped anew with the active version.
	Rewrapped int
	// Skipped is the number of board keys that were changed or deleted while the run handled them.
	Skipped int
	// Remaining is the number of board keys not wrapped with the active version after the run.
	Remaining int
	// ByVersion counts the rewrapped board keys (in a dry run: the ones that would be rewrapped) by their previous
	// key encryption key version.
	ByVersion map[uint32]int
}

// pacer is the time source of Rewrap.
type pacer struct {
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// Rewrap wraps the data key of every board key whose key encryption key version is not the active version of
// wrapper anew with the active version.
func Rewrap(ctx context.Context, db Database, wrapper contentcrypto.KeyWrapper, opts RewrapOptions) (RewrapResult, error) {
	return rewrap(ctx, db, wrapper, opts, pacer{now: time.Now, sleep: sleepContext})
}

func rewrap(ctx context.Context, db Database, wrapper contentcrypto.KeyWrapper, opts RewrapOptions, pace pacer) (RewrapResult, error) {
	panic("not implemented")
}

func sleepContext(ctx context.Context, d time.Duration) error {
	panic("not implemented")
}
