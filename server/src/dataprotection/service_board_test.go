package dataprotection

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/adminlookup"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

type boardScenario struct {
	actor, board, owner, target uuid.UUID
}

func newBoardScenario() boardScenario {
	return boardScenario{actor: uuid.New(), board: uuid.New(), owner: uuid.New(), target: uuid.New()}
}

func (s boardScenario) admin() User {
	return User{ID: s.actor, Name: "Grace Admin", AccountType: common.Google, InstanceRole: users.InstanceRoleAdmin}
}

// Board deletion

func (f *fixture) expectBoardDeletion(s boardScenario, failDelete bool) {
	f.tx.EXPECT().LockBoard(mock.Anything, s.board).
		RunAndReturn(func(context.Context, uuid.UUID) (Board, error) {
			f.recordInTx("LockBoard")
			return Board{ID: s.board}, nil
		})
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	f.tx.EXPECT().CountBoardData(mock.Anything, s.board).Return(auditlog.BoardDeletionCounts{Notes: 7, Participants: 3}, nil)
	f.tx.EXPECT().DeleteBoard(mock.Anything, s.board).RunAndReturn(func(context.Context, uuid.UUID) error {
		f.recordInTx("DeleteBoard")
		if failDelete {
			return errBroken
		}
		return nil
	})
}

func TestDeleteBoard_DeletesTheBoardWithItsAuditEntryAndReturnsTheReceipt(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, ptr(30))
	auditID := uuid.New()
	f.expectTx()
	f.expectBoardDeletion(s, false)
	f.expectAudit(map[auditlog.Action]uuid.UUID{auditlog.ActionBoardDeleted: auditID}, "")
	f.notifier.EXPECT().BoardDeleted(mock.Anything, s.board).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("BoardDeleted"); return nil }).Once()

	receipt, err := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonAbandoned, TicketRef: ptr("OPS-7")})

	require.NoError(t, err)
	expected := auditlog.BoardDeletionReceipt{
		BoardID: s.board, DeletedAt: now, ActorLabel: "Grace Admin", ReasonCode: auditlog.ReasonAbandoned, TicketRef: ptr("OPS-7"),
		Counts:       auditlog.BoardDeletionCounts{Notes: 7, Participants: 3},
		BackupNotice: auditlog.BackupNotice{Key: BackupNoticeWithDays, Days: ptr(30)},
	}
	assert.Equal(t, BoardDeletionReceipt{AuditID: auditID, BoardDeletionReceipt: expected}, receipt)
	require.Len(t, f.entries, 1)
	assert.Equal(t, auditlog.BoardDeleted(s.actor, "Grace Admin", s.board, auditlog.ReasonAbandoned, ptr("OPS-7"), expected, nil), f.entries[0],
		"an admin deletion is caused by no user")
	f.assertOrder("LockBoard", "DeleteBoard", "commit", "BoardDeleted")
	f.assertOrder("audit:board.deleted", "commit")
}

func TestDeleteBoard_RollsBackWithoutEvent(t *testing.T) {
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
			// no notifier expectations: nothing may be sent

			_, err := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonOther})

			assert.ErrorIs(t, err, errBroken)
			assert.False(t, f.committed)
		})
	}
}

func TestDeleteBoard_FailingEventDoesNotFailTheDeletion(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectBoardDeletion(s, false)
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.notifier.EXPECT().BoardDeleted(mock.Anything, s.board).Return(errBroken).Once()

	_, err := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonOther})

	assert.NoError(t, err)
}

func TestDeleteBoard_OfUnknownBoardIsNotFound(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().LockBoard(mock.Anything, s.board).Return(Board{}, sql.ErrNoRows)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	f.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionBoardDeleted, s.board).Return(auditlog.DatabaseEntry{}, sql.ErrNoRows)

	_, err := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonOther})

	assert.ErrorIs(t, err, ErrBoardNotFound)
}

func TestDeleteBoard_SecondClickAnswersWithTheReceiptOfTheFirst(t *testing.T) {
	s := newBoardScenario()
	first := newFixture(t, nil)
	auditID := uuid.New()
	first.expectTx()
	first.expectBoardDeletion(s, false)
	first.expectAudit(map[auditlog.Action]uuid.UUID{auditlog.ActionBoardDeleted: auditID}, "")
	first.notifier.EXPECT().BoardDeleted(mock.Anything, s.board).Return(nil)
	receipt, err := first.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonAbuse})
	require.NoError(t, err)
	require.Len(t, first.entries, 1)

	second := newFixture(t, nil)
	second.expectTx()
	second.tx.EXPECT().LockBoard(mock.Anything, s.board).Return(Board{}, sql.ErrNoRows)
	second.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	second.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionBoardDeleted, s.board).Return(auditRow(t, auditID, first.entries[0]), nil)

	_, err = second.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonAbuse})

	var deleted *BoardAlreadyDeletedError
	require.ErrorAs(t, err, &deleted)
	assert.Equal(t, receipt, deleted.Receipt)
}

func TestDeleteBoard_OfBoardDeletedWithItsOwnerReturnsThatReceipt(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	auditID := uuid.New()
	deletedUser := uuid.New()
	stored := auditRow(t, auditID, auditlog.BoardDeleted(s.actor, "Grace Admin", s.board, auditlog.ReasonDataSubjectRequest, nil,
		auditlog.BoardDeletionReceipt{BoardID: s.board, DeletedAt: now, ActorLabel: "Grace Admin", ReasonCode: auditlog.ReasonDataSubjectRequest,
			Counts: auditlog.BoardDeletionCounts{Notes: 1}, BackupNotice: auditlog.BackupNotice{Key: BackupNoticeGeneral}}, &deletedUser))
	f.expectTx()
	f.tx.EXPECT().LockBoard(mock.Anything, s.board).Return(Board{}, sql.ErrNoRows)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	f.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionBoardDeleted, s.board).Return(stored, nil)

	_, err := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonOther})

	var deleted *BoardAlreadyDeletedError
	require.ErrorAs(t, err, &deleted)
	assert.Equal(t, auditID, deleted.Receipt.AuditID)
	assert.Equal(t, s.board, deleted.Receipt.BoardID)
	assert.Nil(t, deleted.Receipt.TicketRef)
	assert.Equal(t, 1, deleted.Receipt.Counts.Notes)
}

// Owner transfer

func (s boardScenario) summary() adminlookup.BoardSummary {
	return adminlookup.BoardSummary{ID: s.board, CreatedAt: now, LastModifiedAt: now, ParticipantCount: 4,
		Owner: &adminlookup.UserRef{ID: s.target, Name: "Target", AccountType: common.Google}}
}

func (f *fixture) expectTransferReads(s boardScenario, targetRole role.Role, owners []uuid.UUID) {
	f.tx.EXPECT().LockBoard(mock.Anything, s.board).Return(Board{ID: s.board}, nil)
	f.tx.EXPECT().GetParticipant(mock.Anything, s.board, s.target).
		Return(Participant{UserID: s.target, Name: "Target", Role: targetRole, AccountType: common.Google, JoinedAt: now}, nil)
	f.tx.EXPECT().BoardOwners(mock.Anything, s.board).Return(owners, nil)
	f.tx.EXPECT().GetBoardSummary(mock.Anything, s.board).Return(s.summary(), nil).Maybe()
}

func (f *fixture) expectParticipantsChanged(s boardScenario, err error) {
	f.notifier.EXPECT().ParticipantsChanged(mock.Anything, s.board).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("ParticipantsChanged"); return err }).Once()
}

func transferDetails(t *testing.T, f *fixture) auditlog.BoardOwnerTransferredDetails {
	t.Helper()
	entries := f.entriesOf(auditlog.ActionBoardOwnerTransferred)
	require.Len(t, entries, 1)
	details, ok := entries[0].Details.(auditlog.BoardOwnerTransferredDetails)
	require.True(t, ok)
	return details
}

func TestTransferOwnership_DemotesThePreviousOwnerToModerator(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectTransferReads(s, role.ParticipantRole, []uuid.UUID{s.owner})
	f.tx.EXPECT().SetRole(mock.Anything, s.board, s.target, role.OwnerRole).Run(func(context.Context, uuid.UUID, uuid.UUID, role.Role) { f.recordInTx("SetRole:target") }).Return(nil).Once()
	f.tx.EXPECT().SetRole(mock.Anything, s.board, s.owner, role.ModeratorRole).Run(func(context.Context, uuid.UUID, uuid.UUID, role.Role) { f.recordInTx("SetRole:owner") }).Return(nil).Once()
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.expectParticipantsChanged(s, nil)

	summary, err := f.service.TransferOwnership(context.Background(), s.actor, s.board,
		OwnerTransfer{UserID: s.target, PreviousOwner: ptr(auditlog.PreviousOwnerDemoteToModerator), TicketRef: ptr("REQ-3")})

	require.NoError(t, err)
	assert.Equal(t, s.summary(), summary)
	require.Len(t, f.entries, 1)
	assert.Equal(t, auditlog.BoardOwnerTransferred(s.actor, s.board, auditlog.BoardOwnerTransferredDetails{
		NewOwnerID: s.target, PreviousOwnerID: &s.owner, PreviousOwner: ptr(auditlog.PreviousOwnerDemoteToModerator),
	}, ptr("REQ-3")), f.entries[0])
	f.assertOrder("audit:board.owner_transferred", "commit", "ParticipantsChanged")
	f.assertOrder("SetRole:target", "commit")
	f.assertOrder("SetRole:owner", "commit")
}

func TestTransferOwnership_RemovesOnlyTheSessionOfThePreviousOwner(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectTransferReads(s, role.ModeratorRole, []uuid.UUID{s.owner})
	f.tx.EXPECT().SetRole(mock.Anything, s.board, s.target, role.OwnerRole).Return(nil).Once()
	f.tx.EXPECT().RemoveParticipant(mock.Anything, s.board, s.owner).Run(func(context.Context, uuid.UUID, uuid.UUID) { f.recordInTx("RemoveParticipant") }).Return(nil).Once()
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.expectParticipantsChanged(s, nil)

	_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board,
		OwnerTransfer{UserID: s.target, PreviousOwner: ptr(auditlog.PreviousOwnerRemove)})

	require.NoError(t, err)
	details := transferDetails(t, f)
	assert.Equal(t, auditlog.BoardOwnerTransferredDetails{NewOwnerID: s.target, PreviousOwnerID: &s.owner, PreviousOwner: ptr(auditlog.PreviousOwnerRemove)}, details)
	assert.Nil(t, f.entries[0].TicketRef)
}

func TestTransferOwnership_OfOrphanedBoardIgnoresThePreviousOwner(t *testing.T) {
	for name, previous := range map[string]*auditlog.PreviousOwnerAction{"none": nil, "given anyway": ptr(auditlog.PreviousOwnerRemove)} {
		t.Run(name, func(t *testing.T) {
			s := newBoardScenario()
			f := newFixture(t, nil)
			f.expectTx()
			f.expectTransferReads(s, role.ParticipantRole, []uuid.UUID{})
			f.tx.EXPECT().SetRole(mock.Anything, s.board, s.target, role.OwnerRole).Return(nil).Once()
			f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
			f.expectParticipantsChanged(s, nil)

			_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.target, PreviousOwner: previous})

			require.NoError(t, err)
			assert.Equal(t, auditlog.BoardOwnerTransferredDetails{NewOwnerID: s.target}, transferDetails(t, f))
		})
	}
}

func TestTransferOwnership_NeedsThePreviousOwnerHandlingWhenTheBoardHasAnOwner(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectTransferReads(s, role.ParticipantRole, []uuid.UUID{s.owner})
	// no expectations on changes, audit and notifier

	_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.target})

	assert.ErrorIs(t, err, ErrPreviousOwnerRequired)
	assert.Empty(t, f.entries)
}

func TestTransferOwnership_ToTheOwnerIsRejected(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().LockBoard(mock.Anything, s.board).Return(Board{ID: s.board}, nil)
	f.tx.EXPECT().GetParticipant(mock.Anything, s.board, s.owner).Return(Participant{UserID: s.owner, Role: role.OwnerRole}, nil)
	f.tx.EXPECT().BoardOwners(mock.Anything, s.board).Return([]uuid.UUID{s.owner}, nil).Maybe()

	_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board,
		OwnerTransfer{UserID: s.owner, PreviousOwner: ptr(auditlog.PreviousOwnerDemoteToModerator)})

	assert.ErrorIs(t, err, ErrAlreadyOwner)
}

func TestTransferOwnership_ToNonParticipantIsRejected(t *testing.T) {
	cases := map[string]func(s boardScenario) (Participant, error){
		"no session": func(boardScenario) (Participant, error) { return Participant{}, sql.ErrNoRows },
		"banned": func(s boardScenario) (Participant, error) {
			return Participant{UserID: s.target, Role: role.ParticipantRole, Banned: true}, nil
		},
	}
	for name, participant := range cases {
		t.Run(name, func(t *testing.T) {
			s := newBoardScenario()
			f := newFixture(t, nil)
			f.expectTx()
			f.tx.EXPECT().LockBoard(mock.Anything, s.board).Return(Board{ID: s.board}, nil)
			f.tx.EXPECT().GetParticipant(mock.Anything, s.board, s.target).Return(participant(s))
			f.tx.EXPECT().BoardOwners(mock.Anything, s.board).Return([]uuid.UUID{s.owner}, nil).Maybe()

			_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board,
				OwnerTransfer{UserID: s.target, PreviousOwner: ptr(auditlog.PreviousOwnerDemoteToModerator)})

			assert.ErrorIs(t, err, ErrNotAParticipant)
		})
	}
}

func TestTransferOwnership_OfUnknownBoardIsNotFound(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().LockBoard(mock.Anything, s.board).Return(Board{}, sql.ErrNoRows)
	f.db.EXPECT().FindAuditEntry(mock.Anything, mock.Anything, mock.Anything).Return(auditlog.DatabaseEntry{}, sql.ErrNoRows).Maybe()

	_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.target})

	assert.ErrorIs(t, err, ErrBoardNotFound)
}

func TestTransferOwnership_RollsBackWithoutEventWhenTheAuditEntryFails(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectTransferReads(s, role.ParticipantRole, []uuid.UUID{})
	f.tx.EXPECT().SetRole(mock.Anything, s.board, s.target, role.OwnerRole).Return(nil).Maybe()
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, auditlog.ActionBoardOwnerTransferred)

	_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.target})

	assert.ErrorIs(t, err, errBroken)
	assert.False(t, f.committed)
}

func TestTransferOwnership_FailingEventDoesNotFailTheTransfer(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectTransferReads(s, role.ParticipantRole, []uuid.UUID{})
	f.tx.EXPECT().SetRole(mock.Anything, s.board, s.target, role.OwnerRole).Return(nil).Once()
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.expectParticipantsChanged(s, errBroken)

	summary, err := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.target})

	require.NoError(t, err)
	assert.Equal(t, s.summary(), summary)
}

func TestDeleteBoard_CutsLongAdminNamesInsteadOfFailing(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(User{ID: s.actor, Name: strings.Repeat("x", 80), InstanceRole: users.InstanceRoleAdmin}, nil)
	f.expectBoardDeletion(s, false)
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.notifier.EXPECT().BoardDeleted(mock.Anything, s.board).Return(nil)

	receipt, err := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonOther})

	require.NoError(t, err)
	assert.Equal(t, strings.Repeat("x", 63)+"…", receipt.ActorLabel)
	require.Len(t, f.entries, 1)
	assert.NoError(t, f.entries[0].Validate())
}

func TestTransferOwnership_ToTheOwnerIsRejectedEvenWithoutPreviousOwnerHandling(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().LockBoard(mock.Anything, s.board).Return(Board{ID: s.board}, nil)
	f.tx.EXPECT().GetParticipant(mock.Anything, s.board, s.owner).Return(Participant{UserID: s.owner, Role: role.OwnerRole}, nil)
	f.tx.EXPECT().BoardOwners(mock.Anything, s.board).Return([]uuid.UUID{s.owner}, nil).Maybe()

	_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.owner})

	assert.ErrorIs(t, err, ErrAlreadyOwner, "the state is checked before the form of the request")
}

func TestTransferOwnership_LocksTheNewOwnerBeforeHandingTheBoardOver(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectTransferReads(s, role.ParticipantRole, []uuid.UUID{})
	f.tx.EXPECT().SetRole(mock.Anything, s.board, s.target, role.OwnerRole).
		Run(func(context.Context, uuid.UUID, uuid.UUID, role.Role) { f.recordInTx("SetRole") }).Return(nil).Once()
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.expectParticipantsChanged(s, nil)

	_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.target})

	require.NoError(t, err)
	f.assertOrder("LockUserKey", "SetRole")
}

func TestTransferOwnership_ToUserDeletedMeanwhileIsNoParticipant(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.deletedMeanwhile[s.target] = true
	f.expectTx()
	f.expectTransferReads(s, role.ParticipantRole, []uuid.UUID{})
	// no expectations on changes, audit and notifier

	_, err := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.target})

	assert.ErrorIs(t, err, ErrNotAParticipant)
	assert.False(t, f.committed)
}

func TestDeleteBoardAndTransfer_LockTimeoutIsUnavailable(t *testing.T) {
	s := newBoardScenario()
	f := newFixture(t, nil)
	f.expectTxAttempts(ErrLockTimeout, ErrLockTimeout)

	_, deleteErr := f.service.DeleteBoard(context.Background(), s.actor, s.board, BoardDeletion{ReasonCode: auditlog.ReasonOther})
	_, transferErr := f.service.TransferOwnership(context.Background(), s.actor, s.board, OwnerTransfer{UserID: s.target})

	assert.ErrorIs(t, deleteErr, ErrLockTimeout)
	assert.ErrorIs(t, transferErr, ErrLockTimeout)
}
