package dataprotection

import (
	"context"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auditlog"
)

// The content key of a deleted board must not stay in the key cache: it is forgotten after the commit.

func TestDeleteBoard_ForgetsTheContentKeyOfTheBoardAfterTheCommit(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectBoardDeletion(s, false)
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.notifier.EXPECT().BoardDeleted(mock.Anything, s.board).Return(nil).Once()

	_, err := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonOther})

	require.NoError(t, err)
	f.assertOrder("DeleteBoard", "commit", "ForgetBoard:"+s.board.String())
}

func TestDeleteBoard_KeepsTheContentKeyWhenTheTransactionRollsBack(t *testing.T) {
	for name, failDelete := range map[string]bool{"delete fails": true, "audit fails": false} {
		t.Run(name, func(t *testing.T) {
			s := newBoardScenario()
			f := newFixture(t, nil)
			f.expectTx()
			f.expectBoardDeletion(s, failDelete)
			failAudit := auditlog.Action("")
			if !failDelete {
				failAudit = auditlog.ActionBoardDeleted
			}
			f.expectAudit(map[auditlog.Action]uuid.UUID{}, failAudit)

			_, err := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonOther})

			require.ErrorIs(t, err, errBroken)
			f.assertNotCalled("ForgetBoard:" + s.board.String())
		})
	}
}

func TestDeleteUser_ForgetsTheContentKeysOfTheDeletedBoardsOnlyAfterTheCommit(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)

	_, err := f.deleteDefault(s)

	require.NoError(t, err)
	f.assertOrder("DeleteBoard", "commit", "ForgetBoard:"+s.solo.String())
	f.assertNotCalled("ForgetBoard:" + s.team.String())
	f.assertNotCalled("ForgetBoard:" + s.shared.String())
}

func TestDeleteUser_KeepsTheContentKeysWhenTheTransactionRollsBack(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectPlanReads(s, true)
	f.expectDeletionSteps(s, "DeleteUser")
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	require.ErrorIs(t, err, errBroken)
	assert.False(t, f.committed)
	f.assertNotCalled("ForgetBoard:" + s.solo.String())
}
