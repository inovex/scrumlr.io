package contentkeys

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"uuid"

	"scrumlr.io/server/contentcrypto"
)

var (
	// ErrActiveKeyNotConfirmed is returned by Rewrap when no check value is stored for the active key version.
	ErrActiveKeyNotConfirmed = errors.New("active content encryption key is not confirmed")
	// ErrRolloutIncomplete is returned by Rewrap while a live replica runs with another active key.
	ErrRolloutIncomplete = errors.New("content encryption key rollout is incomplete")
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
	// HeartbeatInterval is the heartbeat interval of the replicas; a replica whose last heartbeat is older than two
	// intervals is stale and not checked. Zero or less uses DefaultHeartbeatInterval.
	HeartbeatInterval time.Duration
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
// wrapper anew with the active version. The data key and its version stay, so no note is touched.
//
// Before anything is written, Rewrap fails with ErrKeyVersionMissing when board keys use a version the wrapper
// lacks. It reads the board keys in batches ordered by board and updates each one only while it is unchanged
// (same key versions and wrapped key); a board key changed or deleted in the meantime is skipped and counted.
// A board key that cannot be unwrapped stops the run with an error naming the board. Every update is complete on
// its own, so a run stopped by an error or by ctx leaves only valid board keys and can simply be repeated.
// Unwrapped data keys are overwritten with zeros after use. On an error the result counts the work done so far,
// Remaining is then not determined.
func Rewrap(ctx context.Context, db Database, keyring *contentcrypto.Keyring, opts RewrapOptions) (RewrapResult, error) {
	return rewrap(ctx, db, keyring, contentcrypto.NewLocalKeyWrapper(keyring), opts, pacer{now: time.Now, sleep: sleepContext})
}

// rewrap uses wrapper, which wraps with the keys of keyring.
func rewrap(ctx context.Context, db Database, keyring *contentcrypto.Keyring, wrapper contentcrypto.KeyWrapper, opts RewrapOptions, pace pacer) (RewrapResult, error) {
	result := RewrapResult{ByVersion: map[uint32]int{}}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = DefaultRewrapBatchSize
	}
	active := wrapper.ActiveVersion()

	inUse, err := db.KEKVersionsInUse(ctx)
	if err != nil {
		return result, fmt.Errorf("rewrap: read the key versions of the board keys: %w", err)
	}
	available := wrapper.Versions()
	for _, v := range inUse {
		if !slices.Contains(available, v) {
			return result, fmt.Errorf("rewrap: %w: board keys use version %d, which the keyring lacks", ErrKeyVersionMissing, v)
		}
	}

	started := pace.now()
	written := 0
	after := uuid.Nil()
	for {
		batch, err := db.ListBoardKeysToRewrap(ctx, active, after, batchSize)
		if err != nil {
			return result, fmt.Errorf("rewrap: read board keys: %w", err)
		}
		for _, key := range batch {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			if opts.MaxPerSecond > 0 && !opts.DryRun {
				// the n-th write starts no earlier than n/MaxPerSecond after the start
				due := started.Add(time.Duration(written) * time.Second / time.Duration(opts.MaxPerSecond))
				if wait := due.Sub(pace.now()); wait > 0 {
					if err := pace.sleep(ctx, wait); err != nil {
						return result, err
					}
				}
			}
			updated, err := rewrapOne(ctx, db, wrapper, key, opts.DryRun)
			if err != nil {
				return result, err
			}
			switch {
			case opts.DryRun:
				result.ByVersion[key.KEKVersion]++
			case updated:
				written++
				result.Rewrapped++
				result.ByVersion[key.KEKVersion]++
			default:
				written++
				result.Skipped++
			}
		}
		if len(batch) < batchSize {
			break
		}
		after = batch[len(batch)-1].Board
	}

	stats, err := db.BoardKeyStats(ctx)
	if err != nil {
		return result, fmt.Errorf("rewrap: count the remaining board keys: %w", err)
	}
	for _, s := range stats {
		if s.KEKVersion != active {
			result.Remaining += s.BoardKeys
		}
	}
	return result, nil
}

// rewrapOne unwraps the data key of the board key and, unless dryRun, wraps it with the active version and stores
// it while the row is unchanged. It reports whether the row was updated.
func rewrapOne(ctx context.Context, db Database, wrapper contentcrypto.KeyWrapper, key DatabaseBoardKey, dryRun bool) (bool, error) {
	dek, err := wrapper.Unwrap(ctx, key.Board, contentcrypto.WrappedKey{
		KEKVersion: key.KEKVersion,
		DEKVersion: key.DEKVersion,
		Ciphertext: key.WrappedKey,
	})
	if err != nil {
		return false, fmt.Errorf("rewrap: unwrap the key of board %s (key version %d): %w", key.Board, key.KEKVersion, err)
	}
	defer contentcrypto.Zero(dek)
	if dryRun {
		return false, nil
	}
	wk, err := wrapper.Wrap(ctx, key.Board, key.DEKVersion, dek)
	if err != nil {
		return false, fmt.Errorf("rewrap: wrap the key of board %s: %w", key.Board, err)
	}
	updated, err := db.UpdateBoardKeyWrap(ctx, key, wk.KEKVersion, wk.Ciphertext)
	if err != nil {
		return false, fmt.Errorf("rewrap: store the key of board %s: %w", key.Board, err)
	}
	return updated, nil
}

// sleepContext waits for d or until ctx is done.
func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
