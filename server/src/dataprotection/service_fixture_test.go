package dataprotection

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/timeprovider"
)

var (
	now       = time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	errBroken = errors.New("broken")
)

// fixture wires the service to mocks. The transaction mock records whether a call happens within the transaction
// and whether the transaction committed, so tests can tell changes, audit entries and events apart in time.
type fixture struct {
	t        *testing.T
	db       *MockDatabase
	tx       *MockTxDatabase
	audit    *auditlog.MockWriter
	notifier *MockNotifier
	revoker  *MockRevoker
	clock    *timeprovider.MockTimeProvider
	keys     *MockBoardKeyForgetter
	idb      bun.IDB
	service  Service

	inTx      bool
	committed bool
	// calls is the order of the recorded calls, e.g. "DeleteUser" or "audit:user.deleted"
	calls   []string
	entries []auditlog.Entry
	// deletedMeanwhile are users whose row is gone when they are locked as new owner
	deletedMeanwhile map[uuid.UUID]bool
}

func newFixture(t *testing.T, backupDays *int) *fixture {
	t.Helper()
	f := &fixture{
		t:        t,
		db:       NewMockDatabase(t),
		tx:       NewMockTxDatabase(t),
		audit:    auditlog.NewMockWriter(t),
		notifier: NewMockNotifier(t),
		revoker:  NewMockRevoker(t),
		clock:    timeprovider.NewMockTimeProvider(t),
		keys:     NewMockBoardKeyForgetter(t),
		idb:      &bun.Tx{},

		deletedMeanwhile: map[uuid.UUID]bool{},
	}
	f.service = NewService(f.db, f.audit, f.notifier, f.revoker, f.clock, backupDays, f.keys)
	// forgetting a board key is recorded as "ForgetBoard:<board id>"; tests of it assert the calls and their order
	f.keys.EXPECT().ForgetBoard(mock.Anything).Run(func(board uuid.UUID) {
		f.calls = append(f.calls, "ForgetBoard:"+board.String())
	}).Maybe()
	f.clock.EXPECT().Now().Return(now).Maybe()
	f.tx.EXPECT().IDB().Return(f.idb).Maybe()
	f.tx.EXPECT().LockDeletions(mock.Anything).
		RunAndReturn(func(context.Context) error { f.recordInTx("LockDeletions"); return nil }).Maybe()
	f.tx.EXPECT().LockSoleOwnedBoards(mock.Anything, mock.Anything).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordInTx("LockSoleOwnedBoards"); return nil }).Maybe()
	f.tx.EXPECT().LockUserKey(mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, id uuid.UUID) error {
			f.recordInTx("LockUserKey")
			if f.deletedMeanwhile[id] {
				return sql.ErrNoRows
			}
			return nil
		}).Maybe()
	return f
}

// expectTx lets the service open transactions; a transaction commits when its function returns nil.
func (f *fixture) expectTx() {
	f.db.EXPECT().RunInTx(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, fn func(context.Context, TxDatabase) error) error {
			f.inTx = true
			err := fn(ctx, f.tx)
			f.inTx = false
			if err == nil {
				f.committed = true
				f.calls = append(f.calls, "commit")
			} else {
				f.calls = append(f.calls, "rollback")
			}
			return err
		})
}

// record notes a call and asserts that it happens within the transaction.
func (f *fixture) recordInTx(name string) {
	assert.True(f.t, f.inTx, "%s runs within the transaction", name)
	f.calls = append(f.calls, name)
}

// recordAfterCommit notes a call and asserts that it happens after the commit.
func (f *fixture) recordAfterCommit(name string) {
	assert.False(f.t, f.inTx, "%s runs outside the transaction", name)
	assert.True(f.t, f.committed, "%s runs after the commit", name)
	f.calls = append(f.calls, name)
}

// expectAudit accepts audit entries written within the transaction; user.deleted and board.deleted get the given
// ids, everything else a random one. errFor fails the entry of that action.
func (f *fixture) expectAudit(ids map[auditlog.Action]uuid.UUID, errFor auditlog.Action) {
	f.audit.EXPECT().WriteTx(mock.Anything, f.idb, mock.Anything).
		RunAndReturn(func(_ context.Context, tx bun.IDB, entry auditlog.Entry) (uuid.UUID, error) {
			f.recordInTx("audit:" + string(entry.Action))
			if entry.Action == errFor {
				return uuid.UUID{}, errBroken
			}
			f.entries = append(f.entries, entry)
			if id, ok := ids[entry.Action]; ok {
				return id, nil
			}
			return uuid.New(), nil
		}).Maybe()
}

func (f *fixture) entriesOf(action auditlog.Action) []auditlog.Entry {
	found := []auditlog.Entry{}
	for _, entry := range f.entries {
		if entry.Action == action {
			found = append(found, entry)
		}
	}
	return found
}

// assertOrder asserts that the names occur in the recorded calls in this order.
func (f *fixture) assertOrder(names ...string) {
	f.t.Helper()
	last := -1
	for _, name := range names {
		index := -1
		for i := last + 1; i < len(f.calls); i++ {
			if f.calls[i] == name {
				index = i
				break
			}
		}
		if !assert.NotEqual(f.t, -1, index, "%s is called after %v in %v", name, names, f.calls) {
			return
		}
		last = index
	}
}

func (f *fixture) assertNotCalled(name string) {
	f.t.Helper()
	assert.NotContains(f.t, f.calls, name)
}

// auditRow stores an entry like the audit log does, to answer a later lookup.
func auditRow(t *testing.T, id uuid.UUID, entry auditlog.Entry) auditlog.DatabaseEntry {
	t.Helper()
	details, err := json.Marshal(entry.Details)
	require.NoError(t, err)
	targetType := entry.Target.Type
	targetID := entry.Target.ID
	return auditlog.DatabaseEntry{
		ID: id, OccurredAt: now, ActorType: entry.Actor.Type, ActorID: entry.Actor.ID, ActorLabel: entry.Actor.Label,
		Action: entry.Action, TargetType: &targetType, TargetID: &targetID, Outcome: auditlog.OutcomeSuccess,
		ReasonCode: entry.ReasonCode, TicketRef: entry.TicketRef, Details: details,
	}
}

func ptr[T any](value T) *T {
	return &value
}
