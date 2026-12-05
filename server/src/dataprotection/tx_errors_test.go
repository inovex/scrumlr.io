package dataprotection

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

// sqlStateError is a driver error with a SQLSTATE, like the errors of the Postgres driver.
type sqlStateError struct{ code string }

func (e *sqlStateError) Error() string    { return "pq: " + e.code }
func (e *sqlStateError) SQLState() string { return e.code }

func TestClassifyTxError_MarksDeadlocksAndSerializationFailuresForARetry(t *testing.T) {
	for _, code := range []string{"40P01", "40001"} {
		t.Run(code, func(t *testing.T) {
			err := classifyTxError(fmt.Errorf("statement failed: %w", &sqlStateError{code: code}))

			assert.ErrorIs(t, err, ErrTxConflict)
			assert.NotErrorIs(t, err, ErrLockTimeout)
			var driver *sqlStateError
			assert.True(t, errors.As(err, &driver), "the driver error stays available")
		})
	}
}

func TestClassifyTxError_MarksLockTimeouts(t *testing.T) {
	err := classifyTxError(&sqlStateError{code: "55P03"})

	assert.ErrorIs(t, err, ErrLockTimeout)
	assert.NotErrorIs(t, err, ErrTxConflict)
}

func TestClassifyTxError_KeepsOtherErrors(t *testing.T) {
	for name, err := range map[string]error{
		"unique violation": &sqlStateError{code: "23505"},
		"plain error":      errBroken,
		"own error":        ErrUserIsAdmin,
	} {
		t.Run(name, func(t *testing.T) {
			assert.Same(t, err, classifyTxError(err))
		})
	}
	assert.NoError(t, classifyTxError(nil))
}
