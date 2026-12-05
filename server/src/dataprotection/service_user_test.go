package dataprotection

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// userScenario: Ada (a GitHub user) owns "solo" alone without anybody else, owns "team" alone with a banned
// moderator, a moderator and two participants, and is a participant of "shared", which has another owner.
type userScenario struct {
	actor, user                              uuid.UUID
	solo, team, shared                       uuid.UUID
	moderator, early, late, banned, stranger uuid.UUID
	counts                                   PlanCounts
}

func newUserScenario() userScenario {
	return userScenario{
		actor: uuid.New(), user: uuid.New(),
		solo: uuid.New(), team: uuid.New(), shared: uuid.New(),
		moderator: uuid.New(), early: uuid.New(), late: uuid.New(), banned: uuid.New(), stranger: uuid.New(),
		counts: PlanCounts{Notes: 4, Votes: 3, Reactions: 2, Templates: 1, Boards: 3, ForeignVotesOnNotes: 5, ForeignReactionsOnNotes: 6},
	}
}

func (s userScenario) target() User {
	return User{ID: s.user, Name: "Ada", AccountType: common.GitHub, InstanceRole: users.InstanceRoleUser}
}

func (s userScenario) admin() User {
	return User{ID: s.actor, Name: "Grace Admin", AccountType: common.Google, InstanceRole: users.InstanceRoleAdmin}
}

func (s userScenario) ownedBoards() []OwnedBoard {
	joined := func(minutes int) time.Time { return now.Add(-time.Duration(minutes) * time.Minute) }
	team := "Team retro"
	return []OwnedBoard{
		{ID: s.solo, ParticipantCount: 1, Participants: []Participant{}},
		{ID: s.team, Name: &team, ParticipantCount: 5, Participants: []Participant{
			{UserID: s.late, Name: "Late", Role: role.ParticipantRole, AccountType: common.Anonymous, JoinedAt: joined(10)},
			{UserID: s.banned, Name: "Banned", Role: role.ModeratorRole, AccountType: common.Google, Banned: true, JoinedAt: joined(50)},
			{UserID: s.moderator, Name: "Moderator", Role: role.ModeratorRole, AccountType: common.Microsoft, JoinedAt: joined(20)},
			{UserID: s.early, Name: "Early", Role: role.ParticipantRole, AccountType: common.Google, JoinedAt: joined(40)},
		}},
	}
}

// expectedBoards is the plan of ownedBoards: moderators first, then by joinedAt, without banned users.
func (s userScenario) expectedBoards() []SoleOwnerBoard {
	team := "Team retro"
	return []SoleOwnerBoard{
		{ID: s.solo, ParticipantCount: 1, Candidates: []Candidate{}},
		{ID: s.team, Name: &team, ParticipantCount: 5, Candidates: []Candidate{
			{ID: s.moderator, Name: "Moderator", Role: role.ModeratorRole, AccountType: common.Microsoft},
			{ID: s.early, Name: "Early", Role: role.ParticipantRole, AccountType: common.Google},
			{ID: s.late, Name: "Late", Role: role.ParticipantRole, AccountType: common.Anonymous},
		}},
	}
}

func (s userScenario) planVersion() string {
	return PlanVersion(s.user, s.expectedBoards())
}

func (s userScenario) request(decisions ...BoardDecision) UserDeletion {
	return UserDeletion{PlanVersion: s.planVersion(), Boards: decisions, ReasonCode: auditlog.ReasonDataSubjectRequest, TicketRef: ptr("DSR-118")}
}

func (s userScenario) defaultRequest() UserDeletion {
	return s.request(
		BoardDecision{ID: s.solo, Action: ActionDeleteBoard},
		BoardDecision{ID: s.team, Action: ActionTransfer, NewOwner: &s.late},
	)
}

func boardOf(t *testing.T, plan DeletionPlan, id uuid.UUID) SoleOwnerBoard {
	t.Helper()
	for _, board := range plan.SoleOwnerBoards {
		if board.ID == id {
			return board
		}
	}
	require.Failf(t, "board missing", "board %s is not in the plan", id)
	return SoleOwnerBoard{}
}

// expectPlanReads answers the reads of a deletion or preview within the transaction.
func (f *fixture) expectPlanReads(s userScenario, lock bool) {
	if lock {
		f.tx.EXPECT().LockUser(mock.Anything, s.user).Run(func(context.Context, uuid.UUID) { f.recordInTx("LockUser") }).Return(s.target(), nil).Maybe()
	} else {
		f.tx.EXPECT().GetUser(mock.Anything, s.user).Return(s.target(), nil).Maybe()
	}
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	f.tx.EXPECT().SoleOwnedBoards(mock.Anything, s.user).Return(s.ownedBoards(), nil).Maybe()
	f.tx.EXPECT().CountUserData(mock.Anything, s.user).Return(s.counts, nil).Maybe()
	f.tx.EXPECT().MemberBoards(mock.Anything, s.user).Return([]uuid.UUID{s.solo, s.team, s.shared}, nil).Maybe()
}

// expectDeletionSteps accepts the changes of the default request; failStep fails that step.
func (f *fixture) expectDeletionSteps(s userScenario, failStep string) {
	result := func(step string) error {
		if step == failStep {
			return errBroken
		}
		return nil
	}
	f.tx.EXPECT().CountBoardData(mock.Anything, s.solo).Return(auditlog.BoardDeletionCounts{Notes: 2, Participants: 1}, nil).Maybe()
	f.tx.EXPECT().DeleteBoard(mock.Anything, s.solo).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordInTx("DeleteBoard"); return result("DeleteBoard") }).Maybe()
	f.tx.EXPECT().SetRole(mock.Anything, s.team, s.late, role.OwnerRole).
		RunAndReturn(func(context.Context, uuid.UUID, uuid.UUID, role.Role) error {
			f.recordInTx("SetRole")
			return result("SetRole")
		}).Maybe()
	// the shared note of the user is shown on the shared board
	f.tx.EXPECT().ReleaseSharedNotes(mock.Anything, s.user).
		RunAndReturn(func(context.Context, uuid.UUID) ([]uuid.UUID, error) {
			f.recordInTx("ReleaseSharedNotes")
			if failStep == "ReleaseSharedNotes" {
				return nil, errBroken
			}
			return []uuid.UUID{s.shared}, nil
		}).Maybe()
	for _, step := range []struct {
		name string
		call func() *mock.Call
	}{
		{"ReparentForeignStackChildren", func() *mock.Call { return f.tx.EXPECT().ReparentForeignStackChildren(mock.Anything, s.user).Call }},
		{"DeleteNotes", func() *mock.Call { return f.tx.EXPECT().DeleteNotes(mock.Anything, s.user).Call }},
		{"DeleteUser", func() *mock.Call { return f.tx.EXPECT().DeleteUser(mock.Anything, s.user).Call }},
	} {
		name := step.name
		step.call().Run(func(mock.Arguments) { f.recordInTx(name) }).Return(result(name)).Maybe()
	}
}

// expectEventsAfterCommit accepts the events and the revocation of the default request.
func (f *fixture) expectEventsAfterCommit(s userScenario, eventErr, revokeErr error) {
	f.notifier.EXPECT().BoardDeleted(mock.Anything, s.solo).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("BoardDeleted:solo"); return eventErr }).Maybe()
	f.notifier.EXPECT().BoardContentsChanged(mock.Anything, s.team).
		RunAndReturn(func(context.Context, uuid.UUID) error {
			f.recordAfterCommit("BoardContentsChanged:team")
			return eventErr
		}).Maybe()
	f.notifier.EXPECT().BoardContentsChanged(mock.Anything, s.shared).
		RunAndReturn(func(context.Context, uuid.UUID) error {
			f.recordAfterCommit("BoardContentsChanged:shared")
			return eventErr
		}).Maybe()
	f.notifier.EXPECT().BoardUpdated(mock.Anything, s.shared).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("BoardUpdated:shared"); return eventErr }).Maybe()
	f.revoker.EXPECT().Revoke(mock.Anything, s.user).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("Revoke"); return revokeErr }).Maybe()
}

func (f *fixture) deleteDefault(s userScenario) (DeletionReceipt, error) {
	f.expectTx()
	f.expectPlanReads(s, true)
	f.expectDeletionSteps(s, "")
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.expectEventsAfterCommit(s, nil, nil)
	return f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())
}

// Preview

func TestPreviewUserDeletion_ListsSoleOwnerBoardsWithCandidatesAndCounts(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectPlanReads(s, false)

	plan, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	require.NoError(t, err)
	assert.Equal(t, s.counts, plan.Counts)
	require.Len(t, plan.SoleOwnerBoards, 2, "the shared board has another owner")
	assert.Equal(t, s.expectedBoards()[0], boardOf(t, plan, s.solo), "a board without other participants can only be deleted")
	assert.Equal(t, s.expectedBoards()[1], boardOf(t, plan, s.team), "moderators first, then by joinedAt, without banned users")
	assert.Equal(t, s.planVersion(), plan.PlanVersion)
	assert.Equal(t, auditlog.BackupNotice{Key: BackupNoticeGeneral}, plan.BackupNotice)
	assert.False(t, f.committed && len(f.entries) > 0, "a preview writes nothing to the audit log")
}

func TestPreviewUserDeletion_PlanVersionIgnoresCounts(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().CountUserData(mock.Anything, s.user).Return(PlanCounts{Notes: 999}, nil).Maybe()
	f.expectPlanReads(s, false)

	plan, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	require.NoError(t, err)
	assert.Equal(t, 999, plan.Counts.Notes)
	assert.Equal(t, s.planVersion(), plan.PlanVersion, "new notes do not outdate a plan")
}

func TestPreviewUserDeletion_ShowsTheConfiguredBackupRotation(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, ptr(14))
	f.expectTx()
	f.expectPlanReads(s, false)

	plan, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	require.NoError(t, err)
	assert.Equal(t, auditlog.BackupNotice{Key: BackupNoticeWithDays, Days: ptr(14)}, plan.BackupNotice)
}

func TestPreviewUserDeletion_OfUserWithoutBoardsHasNoSoleOwnerBoards(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().GetUser(mock.Anything, s.user).Return(s.target(), nil)
	f.tx.EXPECT().SoleOwnedBoards(mock.Anything, s.user).Return([]OwnedBoard{}, nil)
	f.tx.EXPECT().CountUserData(mock.Anything, s.user).Return(PlanCounts{}, nil)
	f.tx.EXPECT().MemberBoards(mock.Anything, s.user).Return([]uuid.UUID{}, nil).Maybe()

	plan, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	require.NoError(t, err)
	assert.NotNil(t, plan.SoleOwnerBoards)
	assert.Empty(t, plan.SoleOwnerBoards)
	assert.Equal(t, PlanVersion(s.user, nil), plan.PlanVersion)
}

func TestPreviewUserDeletion_OfOwnAccountIsRejectedWithoutReading(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil) // no database expectations

	_, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.actor)

	assert.ErrorIs(t, err, ErrSelfDeletion)
}

func TestPreviewUserDeletion_OfAdminIsRejected(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	admin := s.target()
	admin.InstanceRole = users.InstanceRoleAdmin
	f.tx.EXPECT().GetUser(mock.Anything, s.user).Return(admin, nil)
	f.tx.EXPECT().SoleOwnedBoards(mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	f.tx.EXPECT().CountUserData(mock.Anything, mock.Anything).Return(PlanCounts{}, nil).Maybe()
	f.tx.EXPECT().MemberBoards(mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	_, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	assert.ErrorIs(t, err, ErrUserIsAdmin)
}

func TestPreviewUserDeletion_OfAnonymousUserWithStoredAdminRoleIsAllowed(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	anonymous := s.target()
	anonymous.AccountType = common.Anonymous
	anonymous.InstanceRole = users.InstanceRoleAdmin
	f.tx.EXPECT().GetUser(mock.Anything, s.user).Return(anonymous, nil)
	f.expectPlanReads(s, false)

	_, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	assert.NoError(t, err, "anonymous users are never admins")
}

func TestPreviewUserDeletion_OfUnknownUserIsNotFound(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().GetUser(mock.Anything, s.user).Return(User{}, sql.ErrNoRows)
	f.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionUserDeleted, s.user).Return(auditlog.DatabaseEntry{}, sql.ErrNoRows)

	_, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	assert.ErrorIs(t, err, ErrUserNotFound)
}

func TestPreviewUserDeletion_OfDeletedUserReturnsTheReceipt(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	auditID := uuid.New()
	stored := storedUserDeletion(t, s, auditID)
	f.expectTx()
	f.tx.EXPECT().GetUser(mock.Anything, s.user).Return(User{}, sql.ErrNoRows)
	f.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionUserDeleted, s.user).Return(stored, nil)

	_, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	var deleted *UserAlreadyDeletedError
	require.ErrorAs(t, err, &deleted)
	assert.Equal(t, auditID, deleted.Receipt.AuditID)
	assert.Equal(t, s.user, deleted.Receipt.UserID)
}

// storedUserDeletion is the audit row of an earlier deletion of the scenario user.
func storedUserDeletion(t *testing.T, s userScenario, auditID uuid.UUID) auditlog.DatabaseEntry {
	t.Helper()
	receipt := auditlog.DeletionReceipt{
		UserID: s.user, AccountType: string(common.GitHub), ProviderName: ptr("github"), DeletedAt: now,
		ActorLabel: "Grace Admin", ReasonCode: auditlog.ReasonAbuse, TicketRef: ptr("T-1"),
		Counts:        auditlog.DeletionCounts{Notes: 4, Votes: 3},
		BoardsDeleted: []uuid.UUID{s.solo}, BoardsTransferred: []auditlog.BoardTransfer{{ID: s.team, NewOwner: s.late}},
		BoardsLeft: 2, BackupNotice: auditlog.BackupNotice{Key: BackupNoticeGeneral},
	}
	return auditRow(t, auditID, auditlog.UserDeleted(s.actor, "Grace Admin", s.user, auditlog.ReasonAbuse, ptr("T-1"), receipt))
}

// Deletion

func TestDeleteUser_ReturnsTheReceiptWithTheIdOfTheAuditEntry(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	auditID := uuid.New()
	f.expectTx()
	f.expectPlanReads(s, true)
	f.expectDeletionSteps(s, "")
	f.expectAudit(map[auditlog.Action]uuid.UUID{auditlog.ActionUserDeleted: auditID}, "")
	f.expectEventsAfterCommit(s, nil, nil)

	receipt, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	require.NoError(t, err)
	assert.Equal(t, DeletionReceipt{AuditID: auditID, DeletionReceipt: auditlog.DeletionReceipt{
		UserID: s.user, AccountType: "GITHUB", ProviderName: ptr("github"), DeletedAt: now,
		ActorLabel: "Grace Admin", ReasonCode: auditlog.ReasonDataSubjectRequest, TicketRef: ptr("DSR-118"),
		Counts:            auditlog.DeletionCounts{Notes: 4, Votes: 3, Reactions: 2, Templates: 1, ForeignVotesOnNotes: 5, ForeignReactionsOnNotes: 6},
		BoardsDeleted:     []uuid.UUID{s.solo},
		BoardsTransferred: []auditlog.BoardTransfer{{ID: s.team, NewOwner: s.late}},
		BoardsLeft:        2,
		BackupNotice:      auditlog.BackupNotice{Key: BackupNoticeGeneral},
	}}, receipt)
}

func TestDeleteUser_RunsAllChangesInOneTransactionInOrder(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)

	_, err := f.deleteDefault(s)

	require.NoError(t, err)
	f.assertOrder("LockUser", "DeleteBoard", "ReleaseSharedNotes", "ReparentForeignStackChildren", "DeleteNotes", "DeleteUser", "commit")
	f.assertOrder("LockUser", "SetRole", "ReleaseSharedNotes")
	f.assertOrder("audit:user.deleted", "commit")
	f.assertOrder("audit:board.deleted", "commit")
	f.assertOrder("audit:board.owner_transferred", "commit")
	assert.Equal(t, 1, countOf(f.calls, "commit"), "one transaction")
}

func TestDeleteUser_WritesTheAuditEntriesOfUserAndBoards(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)

	receipt, err := f.deleteDefault(s)

	require.NoError(t, err)
	userEntries := f.entriesOf(auditlog.ActionUserDeleted)
	require.Len(t, userEntries, 1)
	assert.Equal(t, auditlog.UserDeleted(s.actor, "Grace Admin", s.user, auditlog.ReasonDataSubjectRequest, ptr("DSR-118"), receipt.DeletionReceipt), userEntries[0],
		"the receipt is stored without auditId")

	boardEntries := f.entriesOf(auditlog.ActionBoardDeleted)
	require.Len(t, boardEntries, 1)
	assert.Equal(t, auditlog.BoardDeleted(s.actor, "Grace Admin", s.solo, auditlog.ReasonDataSubjectRequest, ptr("DSR-118"), auditlog.BoardDeletionReceipt{
		BoardID: s.solo, DeletedAt: now, ActorLabel: "Grace Admin", ReasonCode: auditlog.ReasonDataSubjectRequest, TicketRef: ptr("DSR-118"),
		Counts: auditlog.BoardDeletionCounts{Notes: 2, Participants: 1}, BackupNotice: auditlog.BackupNotice{Key: BackupNoticeGeneral},
	}, &s.user), boardEntries[0], "the board was deleted because of the user")

	transfers := f.entriesOf(auditlog.ActionBoardOwnerTransferred)
	require.Len(t, transfers, 1)
	assert.Equal(t, auditlog.TargetTypeBoard, transfers[0].Target.Type)
	assert.Equal(t, s.team.String(), transfers[0].Target.ID)
	details, ok := transfers[0].Details.(auditlog.BoardOwnerTransferredDetails)
	require.True(t, ok)
	assert.Equal(t, s.late, details.NewOwnerID)
	assert.Equal(t, &s.user, details.PreviousOwnerID)
	assert.Equal(t, &s.user, details.CausedByUser)
	for _, entry := range f.entries {
		assert.NoError(t, entry.Validate(), "%s is a valid audit entry", entry.Action)
	}
}

func TestDeleteUser_TransfersToModeratorsAndParticipantsAlike(t *testing.T) {
	s := newUserScenario()
	for name, newOwner := range map[string]uuid.UUID{"moderator": s.moderator, "participant": s.early} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.expectTx()
			f.expectPlanReads(s, true)
			f.expectDeletionSteps(s, "")
			f.tx.EXPECT().SetRole(mock.Anything, s.team, newOwner, role.OwnerRole).Return(nil).Once()
			f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
			f.expectEventsAfterCommit(s, nil, nil)

			receipt, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.request(
				BoardDecision{ID: s.solo, Action: ActionDeleteBoard},
				BoardDecision{ID: s.team, Action: ActionTransfer, NewOwner: &newOwner},
			))

			require.NoError(t, err)
			assert.Equal(t, []auditlog.BoardTransfer{{ID: s.team, NewOwner: newOwner}}, receipt.BoardsTransferred)
		})
	}
}

func TestDeleteUser_CanDeleteEveryBoard(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectPlanReads(s, true)
	f.expectDeletionSteps(s, "")
	f.tx.EXPECT().CountBoardData(mock.Anything, s.team).Return(auditlog.BoardDeletionCounts{Notes: 9, Participants: 5}, nil)
	f.tx.EXPECT().DeleteBoard(mock.Anything, s.team).Return(nil).Once()
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.notifier.EXPECT().BoardDeleted(mock.Anything, s.team).Return(nil).Once()
	f.expectEventsAfterCommit(s, nil, nil)

	receipt, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.request(
		BoardDecision{ID: s.solo, Action: ActionDeleteBoard},
		BoardDecision{ID: s.team, Action: ActionDeleteBoard},
	))

	require.NoError(t, err)
	assert.ElementsMatch(t, []uuid.UUID{s.solo, s.team}, receipt.BoardsDeleted)
	assert.Empty(t, receipt.BoardsTransferred)
	assert.Equal(t, 1, receipt.BoardsLeft, "only the shared board is left")
	assert.Len(t, f.entriesOf(auditlog.ActionBoardDeleted), 2)
	f.assertNotCalled("BoardContentsChanged:team")
}

func TestDeleteUser_OfUserWithoutBoardsOnlyRevokesTheSessions(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	auditID := uuid.New()
	f.expectTx()
	f.tx.EXPECT().LockUser(mock.Anything, s.user).Return(s.target(), nil)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	f.tx.EXPECT().SoleOwnedBoards(mock.Anything, s.user).Return([]OwnedBoard{}, nil)
	f.tx.EXPECT().CountUserData(mock.Anything, s.user).Return(PlanCounts{Notes: 1}, nil)
	f.tx.EXPECT().MemberBoards(mock.Anything, s.user).Return([]uuid.UUID{}, nil)
	f.tx.EXPECT().ReleaseSharedNotes(mock.Anything, s.user).Return([]uuid.UUID{}, nil)
	f.tx.EXPECT().ReparentForeignStackChildren(mock.Anything, s.user).Return(nil)
	f.tx.EXPECT().DeleteNotes(mock.Anything, s.user).Return(nil)
	f.tx.EXPECT().DeleteUser(mock.Anything, s.user).Return(nil)
	f.expectAudit(map[auditlog.Action]uuid.UUID{auditlog.ActionUserDeleted: auditID}, "")
	f.revoker.EXPECT().Revoke(mock.Anything, s.user).Return(nil).Once()

	receipt, err := f.service.DeleteUser(context.Background(), s.actor, s.user,
		UserDeletion{PlanVersion: PlanVersion(s.user, nil), Boards: []BoardDecision{}, ReasonCode: auditlog.ReasonOther})

	require.NoError(t, err)
	assert.Equal(t, auditID, receipt.AuditID)
	assert.NotNil(t, receipt.BoardsDeleted)
	assert.Empty(t, receipt.BoardsDeleted)
	assert.NotNil(t, receipt.BoardsTransferred)
	assert.Empty(t, receipt.BoardsTransferred)
	assert.Zero(t, receipt.BoardsLeft)
	assert.Nil(t, receipt.TicketRef)
	assert.Len(t, f.entries, 1, "only user.deleted")
}

func TestDeleteUser_ProviderNameFollowsTheAccountType(t *testing.T) {
	providerID := uuid.New()
	cases := map[string]struct {
		user     User
		expected *string
	}{
		"anonymous":            {user: User{AccountType: common.Anonymous}, expected: nil},
		"google":               {user: User{AccountType: common.Google}, expected: ptr("google")},
		"custom oidc provider": {user: User{AccountType: common.TypeOIDC, OIDCProviderID: &providerID, OIDCProviderSlug: ptr("company-sso")}, expected: ptr("company-sso")},
		"oidc of deployment":   {user: User{AccountType: common.TypeOIDC, OIDCProviderID: ptr(users.DeploymentOIDCProviderID)}, expected: ptr("oidc")},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			s := newUserScenario()
			f := newFixture(t, nil)
			user := c.user
			user.ID, user.Name, user.InstanceRole = s.user, "Ada", users.InstanceRoleUser
			f.expectTx()
			f.tx.EXPECT().LockUser(mock.Anything, s.user).Return(user, nil)
			f.expectPlanReads(s, true)
			f.expectDeletionSteps(s, "")
			f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
			f.expectEventsAfterCommit(s, nil, nil)

			receipt, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

			require.NoError(t, err)
			assert.Equal(t, c.expected, receipt.ProviderName)
			assert.Equal(t, string(user.AccountType), receipt.AccountType)
		})
	}
}

// After the commit

func TestDeleteUser_SendsEventsAndRevokesTheSessionsAfterTheCommit(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectPlanReads(s, true)
	f.expectDeletionSteps(s, "")
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.notifier.EXPECT().BoardDeleted(mock.Anything, s.solo).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("BoardDeleted:solo"); return nil }).Once()
	f.notifier.EXPECT().BoardContentsChanged(mock.Anything, s.team).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("BoardContentsChanged:team"); return nil }).Once()
	f.notifier.EXPECT().BoardContentsChanged(mock.Anything, s.shared).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("BoardContentsChanged:shared"); return nil }).Once()
	f.notifier.EXPECT().BoardUpdated(mock.Anything, s.shared).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("BoardUpdated:shared"); return nil }).Once()
	f.revoker.EXPECT().Revoke(mock.Anything, s.user).
		RunAndReturn(func(context.Context, uuid.UUID) error { f.recordAfterCommit("Revoke"); return nil }).Once()

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	require.NoError(t, err)
	f.assertOrder("commit", "BoardDeleted:solo", "Revoke")
	f.assertOrder("commit", "BoardContentsChanged:team", "Revoke")
	f.assertOrder("commit", "BoardContentsChanged:shared", "Revoke")
	f.assertOrder("commit", "BoardUpdated:shared", "BoardContentsChanged:shared")
}

func TestDeleteUser_FailingEventsAndRevocationDoNotFailTheDeletion(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	auditID := uuid.New()
	f.expectTx()
	f.expectPlanReads(s, true)
	f.expectDeletionSteps(s, "")
	f.expectAudit(map[auditlog.Action]uuid.UUID{auditlog.ActionUserDeleted: auditID}, "")
	f.expectEventsAfterCommit(s, errBroken, errBroken)

	receipt, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	require.NoError(t, err)
	assert.Equal(t, auditID, receipt.AuditID)
	assert.Contains(t, f.calls, "Revoke", "the sessions are revoked even if events fail")
	assert.Contains(t, f.calls, "BoardContentsChanged:shared", "a failing event does not stop the others")
}

func TestDeleteUser_RollsBackOnAnyFailureWithoutEvents(t *testing.T) {
	steps := []string{"DeleteBoard", "SetRole", "ReleaseSharedNotes", "ReparentForeignStackChildren", "DeleteNotes", "DeleteUser"}
	for _, step := range steps {
		t.Run(step, func(t *testing.T) {
			s := newUserScenario()
			f := newFixture(t, nil)
			f.expectTx()
			f.expectPlanReads(s, true)
			f.expectDeletionSteps(s, step)
			f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
			// no expectations on notifier and revoker: nothing may be sent

			_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

			assert.ErrorIs(t, err, errBroken)
			assert.False(t, f.committed)
		})
	}
	for _, action := range []auditlog.Action{auditlog.ActionUserDeleted, auditlog.ActionBoardDeleted, auditlog.ActionBoardOwnerTransferred} {
		t.Run("audit "+string(action), func(t *testing.T) {
			s := newUserScenario()
			f := newFixture(t, nil)
			f.expectTx()
			f.expectPlanReads(s, true)
			f.expectDeletionSteps(s, "")
			f.expectAudit(map[auditlog.Action]uuid.UUID{}, action)

			_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

			assert.ErrorIs(t, err, errBroken, "no deletion without its audit entry")
			assert.False(t, f.committed)
		})
	}
}

// Rejections

func TestDeleteUser_OfOwnAccountIsRejectedBeforeAnyChange(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil) // no database expectations

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.actor, s.defaultRequest())

	assert.ErrorIs(t, err, ErrSelfDeletion)
}

func TestDeleteUser_OfAdminIsRejectedBeforeAnyChange(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	admin := s.target()
	admin.InstanceRole = users.InstanceRoleAdmin
	f.tx.EXPECT().LockUser(mock.Anything, s.user).Return(admin, nil)
	f.expectPlanReads(s, true)

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	assert.ErrorIs(t, err, ErrUserIsAdmin)
	assert.False(t, f.committed && len(f.entries) > 0)
}

func TestDeleteUser_WithOutdatedPlanAnswersWithTheCurrentPlan(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectPlanReads(s, true)
	request := s.defaultRequest()
	request.PlanVersion = PlanVersion(s.user, []SoleOwnerBoard{{ID: s.solo, Candidates: []Candidate{}}})

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, request)

	var outdated *PlanOutdatedError
	require.ErrorAs(t, err, &outdated)
	assert.Equal(t, s.planVersion(), outdated.CurrentPlan.PlanVersion)
	assert.Equal(t, s.counts, outdated.CurrentPlan.Counts)
	assert.Equal(t, s.expectedBoards()[1], boardOf(t, outdated.CurrentPlan, s.team))
	assert.Equal(t, auditlog.BackupNotice{Key: BackupNoticeGeneral}, outdated.CurrentPlan.BackupNotice)
	assert.Empty(t, f.entries)
}

func TestDeleteUser_RejectsInvalidBoardDecisions(t *testing.T) {
	s := newUserScenario()
	deleteSolo := BoardDecision{ID: s.solo, Action: ActionDeleteBoard}
	cases := []struct {
		name      string
		decisions []BoardDecision
		expected  error
	}{
		{"decision missing", []BoardDecision{deleteSolo}, ErrBoardDecisionMissing},
		{"no decisions", []BoardDecision{}, ErrBoardDecisionMissing},
		{"two decisions for one board", []BoardDecision{deleteSolo, deleteSolo, {ID: s.team, Action: ActionDeleteBoard}}, ErrBoardDecisionMissing},
		{"board outside the plan", []BoardDecision{deleteSolo, {ID: s.team, Action: ActionDeleteBoard}, {ID: s.shared, Action: ActionDeleteBoard}}, ErrBoardDecisionMissing},
		{"transfer of a board without candidates", []BoardDecision{{ID: s.solo, Action: ActionTransfer, NewOwner: &s.late}, {ID: s.team, Action: ActionDeleteBoard}}, ErrInvalidNewOwner},
		{"transfer without new owner", []BoardDecision{deleteSolo, {ID: s.team, Action: ActionTransfer}}, ErrInvalidNewOwner},
		{"transfer to banned moderator", []BoardDecision{deleteSolo, {ID: s.team, Action: ActionTransfer, NewOwner: &s.banned}}, ErrInvalidNewOwner},
		{"transfer to stranger", []BoardDecision{deleteSolo, {ID: s.team, Action: ActionTransfer, NewOwner: &s.stranger}}, ErrInvalidNewOwner},
		{"transfer to the deleted user", []BoardDecision{deleteSolo, {ID: s.team, Action: ActionTransfer, NewOwner: &s.user}}, ErrInvalidNewOwner},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t, nil)
			f.expectTx()
			f.expectPlanReads(s, true)
			// no expectations on changes, audit, notifier and revoker

			_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.request(c.decisions...))

			assert.ErrorIs(t, err, c.expected)
			assert.Empty(t, f.entries)
		})
	}
}

// Deleted and unknown users

func TestDeleteUser_OfUnknownUserIsNotFound(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().LockUser(mock.Anything, s.user).Return(User{}, sql.ErrNoRows)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	f.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionUserDeleted, s.user).Return(auditlog.DatabaseEntry{}, sql.ErrNoRows)

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	assert.ErrorIs(t, err, ErrUserNotFound)
}

func TestDeleteUser_OfDeletedUserReturnsTheStoredReceipt(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	auditID := uuid.New()
	f.expectTx()
	f.tx.EXPECT().LockUser(mock.Anything, s.user).Return(User{}, sql.ErrNoRows)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	f.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionUserDeleted, s.user).Return(storedUserDeletion(t, s, auditID), nil)

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	var deleted *UserAlreadyDeletedError
	require.ErrorAs(t, err, &deleted)
	assert.Equal(t, DeletionReceipt{AuditID: auditID, DeletionReceipt: auditlog.DeletionReceipt{
		UserID: s.user, AccountType: "GITHUB", ProviderName: ptr("github"), DeletedAt: now,
		ActorLabel: "Grace Admin", ReasonCode: auditlog.ReasonAbuse, TicketRef: ptr("T-1"),
		Counts:        auditlog.DeletionCounts{Notes: 4, Votes: 3},
		BoardsDeleted: []uuid.UUID{s.solo}, BoardsTransferred: []auditlog.BoardTransfer{{ID: s.team, NewOwner: s.late}},
		BoardsLeft: 2, BackupNotice: auditlog.BackupNotice{Key: BackupNoticeGeneral},
	}}, deleted.Receipt)
}

func TestDeleteUser_SecondClickAnswersWithTheReceiptOfTheFirst(t *testing.T) {
	s := newUserScenario()
	first := newFixture(t, nil)
	auditID := uuid.New()
	first.expectTx()
	first.expectPlanReads(s, true)
	first.expectDeletionSteps(s, "")
	first.expectAudit(map[auditlog.Action]uuid.UUID{auditlog.ActionUserDeleted: auditID}, "")
	first.expectEventsAfterCommit(s, nil, nil)
	receipt, err := first.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())
	require.NoError(t, err)
	require.Len(t, first.entriesOf(auditlog.ActionUserDeleted), 1)
	stored := auditRow(t, auditID, first.entriesOf(auditlog.ActionUserDeleted)[0])

	second := newFixture(t, nil)
	second.expectTx()
	second.tx.EXPECT().LockUser(mock.Anything, s.user).Return(User{}, sql.ErrNoRows)
	second.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	second.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionUserDeleted, s.user).Return(stored, nil)

	_, err = second.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	var deleted *UserAlreadyDeletedError
	require.ErrorAs(t, err, &deleted)
	assert.Equal(t, receipt, deleted.Receipt)
}

func TestDeleteUser_ConcurrentDeletionThatWaitedForTheLockGetsTheReceiptOfTheOther(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	auditID := uuid.New()
	f.expectTx()
	// the row lock was released by the commit of the other admin: the user is gone, its audit entry is visible
	f.tx.EXPECT().LockUser(mock.Anything, s.user).Return(User{}, sql.ErrNoRows)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()
	f.db.EXPECT().FindAuditEntry(mock.Anything, auditlog.ActionUserDeleted, s.user).Return(storedUserDeletion(t, s, auditID), nil)

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	var deleted *UserAlreadyDeletedError
	require.ErrorAs(t, err, &deleted)
	assert.Equal(t, auditID, deleted.Receipt.AuditID)
	assert.False(t, errors.Is(err, ErrUserNotFound))
}

func TestDeleteUser_FailingLookupOfTheUserIsNoNotFound(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.tx.EXPECT().LockUser(mock.Anything, s.user).Return(User{}, errBroken)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(s.admin(), nil).Maybe()

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	assert.ErrorIs(t, err, errBroken)
	assert.NotErrorIs(t, err, ErrUserNotFound)
}

func countOf(values []string, value string) int {
	count := 0
	for _, v := range values {
		if v == value {
			count++
		}
	}
	return count
}

func TestDeleteUser_TransferDuringTheDeletionRemovesTheDeletedOwner(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)

	_, err := f.deleteDefault(s)

	require.NoError(t, err)
	transfers := f.entriesOf(auditlog.ActionBoardOwnerTransferred)
	require.Len(t, transfers, 1)
	assert.Equal(t, auditlog.BoardOwnerTransferredDetails{
		NewOwnerID:      s.late,
		PreviousOwnerID: &s.user,
		PreviousOwner:   ptr(auditlog.PreviousOwnerRemove),
		CausedByUser:    &s.user,
	}, transfers[0].Details, "the deleted user leaves the board completely")
}

func TestDeleteUser_CutsLongAdminNamesInsteadOfFailing(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	longName := strings.Repeat("ä", 70)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(User{ID: s.actor, Name: longName, AccountType: common.Google, InstanceRole: users.InstanceRoleAdmin}, nil)

	receipt, err := f.deleteDefault(s)

	require.NoError(t, err)
	expected := strings.Repeat("ä", 63) + "…"
	assert.Equal(t, expected, receipt.ActorLabel)
	require.NotEmpty(t, f.entries)
	for _, entry := range f.entries {
		if entry.Actor.Label != nil {
			assert.Equal(t, expected, *entry.Actor.Label, "%s stores the shortened name", entry.Action)
		}
		assert.NoError(t, entry.Validate(), "%s is a valid audit entry", entry.Action)
	}
}

func TestDeleteUser_KeepsAdminNamesOfSixtyFourCharacters(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	name := strings.Repeat("ä", 64)
	f.tx.EXPECT().GetUser(mock.Anything, s.actor).Return(User{ID: s.actor, Name: name, AccountType: common.Google, InstanceRole: users.InstanceRoleAdmin}, nil)

	receipt, err := f.deleteDefault(s)

	require.NoError(t, err)
	assert.Equal(t, name, receipt.ActorLabel)
}

// Locks, conflicts and timeouts

func TestDeleteUser_LocksDeletionsThenTheUserThenTheBoardsBeforeReadingThePlan(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.tx.EXPECT().SoleOwnedBoards(mock.Anything, s.user).
		RunAndReturn(func(context.Context, uuid.UUID) ([]OwnedBoard, error) {
			f.recordInTx("SoleOwnedBoards")
			return s.ownedBoards(), nil
		})

	_, err := f.deleteDefault(s)

	require.NoError(t, err)
	f.assertOrder("LockDeletions", "LockUser", "LockSoleOwnedBoards", "SoleOwnedBoards", "commit")
}

func TestPreviewUserDeletion_LocksNothing(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.expectTx()
	f.expectPlanReads(s, false)

	_, err := f.service.PreviewUserDeletion(context.Background(), s.actor, s.user)

	require.NoError(t, err)
	f.assertNotCalled("LockDeletions")
	f.assertNotCalled("LockSoleOwnedBoards")
}

func TestDeleteUser_LocksTheNewOwnerBeforeHandingTheBoardOver(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)

	_, err := f.deleteDefault(s)

	require.NoError(t, err)
	f.assertOrder("LockUserKey", "SetRole")
}

func TestDeleteUser_NewOwnerDeletedMeanwhileAnswersWithTheCurrentPlan(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	f.deletedMeanwhile[s.late] = true
	f.expectTx()
	f.expectPlanReads(s, true)
	f.expectDeletionSteps(s, "")
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	// no expectations on notifier and revoker

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	var outdated *PlanOutdatedError
	require.ErrorAs(t, err, &outdated)
	assert.Equal(t, s.planVersion(), outdated.CurrentPlan.PlanVersion)
	assert.False(t, f.committed)
	f.assertNotCalled("SetRole")
}

// expectTxAttempts lets the service open transactions; the n-th attempt fails with failures[n] before running,
// later attempts run like expectTx.
func (f *fixture) expectTxAttempts(failures ...error) *int {
	attempts := 0
	f.db.EXPECT().RunInTx(mock.Anything, mock.Anything).
		RunAndReturn(func(ctx context.Context, fn func(context.Context, TxDatabase) error) error {
			attempt := attempts
			attempts++
			if attempt < len(failures) && failures[attempt] != nil {
				f.calls = append(f.calls, "rollback")
				return failures[attempt]
			}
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
	return &attempts
}

func TestDeleteUser_RetriesOnceAfterADeadlockOrSerializationFailure(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	attempts := f.expectTxAttempts(fmt.Errorf("deadlock: %w", ErrTxConflict))
	f.expectPlanReads(s, true)
	f.expectDeletionSteps(s, "")
	f.expectAudit(map[auditlog.Action]uuid.UUID{}, "")
	f.expectEventsAfterCommit(s, nil, nil)

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	require.NoError(t, err)
	assert.Equal(t, 2, *attempts)
}

func TestDeleteUser_GivesUpAfterTheSecondConflict(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	attempts := f.expectTxAttempts(ErrTxConflict, ErrTxConflict, ErrTxConflict)

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	assert.ErrorIs(t, err, ErrTxConflict)
	assert.Equal(t, 2, *attempts, "one retry only")
}

func TestDeleteUser_LockTimeoutAnswersWithTheCurrentPlan(t *testing.T) {
	s := newUserScenario()
	f := newFixture(t, nil)
	attempts := f.expectTxAttempts(fmt.Errorf("waited too long: %w", ErrLockTimeout))
	f.expectPlanReads(s, false)
	// no expectations on changes, audit, notifier and revoker

	_, err := f.service.DeleteUser(context.Background(), s.actor, s.user, s.defaultRequest())

	var outdated *PlanOutdatedError
	require.ErrorAs(t, err, &outdated, "the admin looks at the plan again instead of getting an error")
	assert.Equal(t, s.planVersion(), outdated.CurrentPlan.PlanVersion)
	assert.Equal(t, 2, *attempts, "the plan is read in a new transaction")
	assert.Empty(t, f.entries)
}
