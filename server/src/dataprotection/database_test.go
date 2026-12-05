package dataprotection

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/initialize/testDbTemplates"
	"scrumlr.io/server/role"
)

// DatabaseDataProtectionTestSuite runs against a migrated Postgres database (testcontainers).
//
// Ada is the user to delete. She owns "solo" alone, owns "team" alone (Bob moderator, Cara participant, Dan banned
// moderator) and participates in "shared", owned by Bob. On "shared" she has a stack with children of Bob and Cara,
// a note in a stack of Bob and a shared note; Bob voted on her stack, she voted on Bob's note.
type DatabaseDataProtectionTestSuite struct {
	suite.Suite
	db       *bun.DB
	database Database

	ada, bob, cara, dan                                 uuid.UUID
	solo, team, shared, foreign                         uuid.UUID
	sharedColumn, teamColumn, voting                    uuid.UUID
	adaParent, bobChild, caraChild, bobParent, adaChild uuid.UUID
	adaShared, adaTeamNote                              uuid.UUID
	base                                                time.Time
}

func TestDatabaseDataProtectionTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseDataProtectionTestSuite))
}

func (s *DatabaseDataProtectionTestSuite) SetupTest() {
	// fixed ids: the seeded template database is cached by the seed name
	id := func(n string) uuid.UUID { return uuid.MustParse("d0d1c000-0000-4000-8000-0000000000" + n) }
	s.ada, s.bob, s.cara, s.dan = id("01"), id("02"), id("03"), id("04")
	s.solo, s.team, s.shared, s.foreign = id("10"), id("11"), id("12"), id("13")
	s.sharedColumn, s.teamColumn, s.voting = id("20"), id("21"), id("22")
	s.adaParent, s.bobChild, s.caraChild, s.bobParent, s.adaChild = id("30"), id("31"), id("32"), id("33"), id("34")
	s.adaShared, s.adaTeamNote = id("35"), id("36")
	s.base = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s.db = testDbTemplates.NewBaseTestDB(s.T(), false, testDbTemplates.AdditionalSeed{
		Name: "data_protection_database_test_data",
		Func: s.seed,
	})
	s.database = NewDatabase(s.db)
}

func (s *DatabaseDataProtectionTestSuite) seed(db *bun.DB) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			panic(err)
		}
	}
	at := func(minutes int) time.Time { return s.base.Add(time.Duration(minutes) * time.Minute) }

	exec(`insert into users (id, name, account_type) values (?, 'Ada', 'GITHUB')`, s.ada)
	exec(`insert into users (id, name, account_type) values (?, 'Bob', 'GOOGLE')`, s.bob)
	exec(`insert into users (id, name, account_type) values (?, 'Cara', 'ANONYMOUS')`, s.cara)
	exec(`insert into users (id, name, account_type) values (?, 'Dan', 'MICROSOFT')`, s.dan)
	exec(`insert into github_users ("user", id, name) values (?, 'gh-1', 'Ada')`, s.ada)

	exec(`insert into boards (id, name, created_at, last_modified_at) values (?, 'Solo', ?, ?)`, s.solo, at(0), at(0))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'OWNER', ?)`, s.ada, s.solo, at(1))

	exec(`insert into boards (id, name, created_at, last_modified_at) values (?, 'Team', ?, ?)`, s.team, at(0), at(0))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'OWNER', ?)`, s.ada, s.team, at(1))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'MODERATOR', ?)`, s.bob, s.team, at(3))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'PARTICIPANT', ?)`, s.cara, s.team, at(2))
	exec(`insert into board_sessions ("user", board, role, created_at, banned) values (?, ?, 'MODERATOR', ?, true)`, s.dan, s.team, at(4))
	exec(`insert into columns (id, board, name) values (?, ?, 'Team column')`, s.teamColumn, s.team)
	exec(`insert into notes (id, author, board, "column", text, rank) values (?, ?, ?, ?, 'team note', 0)`, s.adaTeamNote, s.ada, s.team, s.teamColumn)

	exec(`insert into boards (id, name, created_at, last_modified_at) values (?, 'Shared', ?, ?)`, s.shared, at(0), at(0))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'OWNER', ?)`, s.bob, s.shared, at(1))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'PARTICIPANT', ?)`, s.ada, s.shared, at(2))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'PARTICIPANT', ?)`, s.cara, s.shared, at(3))
	exec(`insert into columns (id, board, name) values (?, ?, 'Shared column')`, s.sharedColumn, s.shared)
	exec(`insert into notes (id, author, board, "column", text, rank) values (?, ?, ?, ?, 'ada parent', 10)`, s.adaParent, s.ada, s.shared, s.sharedColumn)
	exec(`insert into notes (id, author, board, "column", text, rank, stack) values (?, ?, ?, ?, 'bob child', 1, ?)`, s.bobChild, s.bob, s.shared, s.sharedColumn, s.adaParent)
	exec(`insert into notes (id, author, board, "column", text, rank, stack) values (?, ?, ?, ?, 'cara child', 2, ?)`, s.caraChild, s.cara, s.shared, s.sharedColumn, s.adaParent)
	exec(`insert into notes (id, author, board, "column", text, rank) values (?, ?, ?, ?, 'bob parent', 11)`, s.bobParent, s.bob, s.shared, s.sharedColumn)
	exec(`insert into notes (id, author, board, "column", text, rank, stack) values (?, ?, ?, ?, 'ada child', 1, ?)`, s.adaChild, s.ada, s.shared, s.sharedColumn, s.bobParent)
	exec(`insert into notes (id, author, board, "column", text, rank) values (?, ?, ?, ?, 'ada shared', 12)`, s.adaShared, s.ada, s.shared, s.sharedColumn)
	exec(`update boards set shared_note = ? where id = ?`, s.adaShared, s.shared)
	exec(`insert into votings (id, board, vote_limit) values (?, ?, 5)`, s.voting, s.shared)
	exec(`insert into votes (board, voting, "user", note) values (?, ?, ?, ?)`, s.shared, s.voting, s.bob, s.adaParent)
	exec(`insert into votes (board, voting, "user", note) values (?, ?, ?, ?)`, s.shared, s.voting, s.ada, s.bobParent)
	exec(`insert into reactions (note, "user", reaction_type) values (?, ?, 'heart')`, s.adaShared, s.cara)
	exec(`insert into reactions (note, "user", reaction_type) values (?, ?, 'heart')`, s.bobParent, s.ada)
	exec(`insert into board_templates (name, creator) values ('Ada template', ?)`, s.ada)

	exec(`insert into boards (id, name, created_at, last_modified_at) values (?, 'Foreign', ?, ?)`, s.foreign, at(0), at(0))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'OWNER', ?)`, s.bob, s.foreign, at(1))
}

// inTx runs fn in a transaction and fails the test on errors.
func (s *DatabaseDataProtectionTestSuite) inTx(fn func(ctx context.Context, tx TxDatabase)) {
	err := s.database.RunInTx(context.Background(), func(ctx context.Context, tx TxDatabase) error {
		fn(ctx, tx)
		return nil
	})
	s.Require().NoError(err)
}

func (s *DatabaseDataProtectionTestSuite) count(query string, args ...any) int {
	var n int
	s.Require().NoError(s.db.NewRaw(query, args...).Scan(context.Background(), &n))
	return n
}

func (s *DatabaseDataProtectionTestSuite) stackOf(note uuid.UUID) *uuid.UUID {
	var stack *uuid.UUID
	s.Require().NoError(s.db.NewRaw(`select stack from notes where id = ?`, note).Scan(context.Background(), &stack))
	return stack
}

// Transaction

func (s *DatabaseDataProtectionTestSuite) Test_Database_TransactionHasTheStatementTimeout() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		var timeout string
		s.Require().NoError(tx.IDB().NewRaw(`show statement_timeout`).Scan(ctx, &timeout))
		s.Equal("30s", timeout)

		var lockTimeout string
		s.Require().NoError(tx.IDB().NewRaw(`show lock_timeout`).Scan(ctx, &lockTimeout))
		s.Equal("10s", lockTimeout)
	})
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_LocksOfAUserDeletion() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		s.Require().NoError(tx.LockDeletions(ctx))
		s.Require().NoError(tx.LockSoleOwnedBoards(ctx, s.ada))
		s.Require().NoError(tx.LockUserKey(ctx, s.bob))
		s.ErrorIs(tx.LockUserKey(ctx, uuid.New()), sql.ErrNoRows, "a deleted new owner")
	})
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_FailingTransactionChangesNothing() {
	err := s.database.RunInTx(context.Background(), func(ctx context.Context, tx TxDatabase) error {
		_, err := tx.ReleaseSharedNotes(ctx, s.ada)
		s.Require().NoError(err)
		s.Require().NoError(tx.ReparentForeignStackChildren(ctx, s.ada))
		s.Require().NoError(tx.DeleteNotes(ctx, s.ada))
		s.Require().NoError(tx.DeleteUser(ctx, s.ada))
		return errBroken
	})

	s.ErrorIs(err, errBroken)
	s.Equal(1, s.count(`select count(*) from users where id = ?`, s.ada))
	s.Equal(4, s.count(`select count(*) from notes where author = ?`, s.ada))
}

// Users

func (s *DatabaseDataProtectionTestSuite) Test_Database_LockUserReadsTheUser() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		user, err := tx.LockUser(ctx, s.ada)
		s.Require().NoError(err)
		s.Equal("Ada", user.Name)
		s.Equal("GITHUB", string(user.AccountType))
		s.Equal("USER", string(user.InstanceRole))

		_, err = tx.LockUser(ctx, uuid.New())
		s.ErrorIs(err, sql.ErrNoRows)
	})
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_SoleOwnedBoardsListOtherSessionsWithBannedFlag() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		boards, err := tx.SoleOwnedBoards(ctx, s.ada)
		s.Require().NoError(err)
		s.Require().Len(boards, 2, "the shared board has another owner")

		byID := map[uuid.UUID]OwnedBoard{}
		for _, board := range boards {
			byID[board.ID] = board
		}
		s.Empty(byID[s.solo].Participants)
		s.Equal(1, byID[s.solo].ParticipantCount)

		team := byID[s.team]
		s.Equal(4, team.ParticipantCount)
		s.Require().NotNil(team.Name)
		s.Equal("Team", *team.Name)
		participants := map[uuid.UUID]Participant{}
		for _, p := range team.Participants {
			participants[p.UserID] = p
		}
		s.Len(participants, 3, "without Ada herself")
		s.Equal(role.ModeratorRole, participants[s.bob].Role)
		s.Equal(role.ParticipantRole, participants[s.cara].Role)
		s.True(participants[s.dan].Banned)
		s.False(participants[s.bob].Banned)
		s.Equal("Bob", participants[s.bob].Name)
		s.True(s.base.Add(3 * time.Minute).Equal(participants[s.bob].JoinedAt))
	})
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_CountUserDataCountsOwnAndForeignObjects() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		counts, err := tx.CountUserData(ctx, s.ada)
		s.Require().NoError(err)
		s.Equal(PlanCounts{
			Notes: 4, Votes: 1, Reactions: 1, Templates: 1, Boards: 3,
			ForeignVotesOnNotes: 1, ForeignReactionsOnNotes: 1,
		}, counts)
	})
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_MemberBoardsAreTheBoardsWithASession() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		boards, err := tx.MemberBoards(ctx, s.ada)
		s.Require().NoError(err)
		s.ElementsMatch([]uuid.UUID{s.solo, s.team, s.shared}, boards)
	})
}

// Notes

func (s *DatabaseDataProtectionTestSuite) Test_Database_ReleaseSharedNotesUnsharesNotesOfTheUser() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		boards, err := tx.ReleaseSharedNotes(ctx, s.ada)
		s.Require().NoError(err)
		s.Equal([]uuid.UUID{s.shared}, boards, "the boards that showed a note of the user")
	})

	s.Equal(0, s.count(`select count(*) from boards where shared_note is not null`))
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_ReparentHandsTheStackToTheChildWithTheHighestRank() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		s.Require().NoError(tx.ReparentForeignStackChildren(ctx, s.ada))
	})

	s.Nil(s.stackOf(s.caraChild), "the child with the highest rank becomes the parent")
	s.Equal(10, s.count(`select rank from notes where id = ?`, s.caraChild), "the new parent takes over the rank of the old parent")
	s.Equal(&s.caraChild, s.stackOf(s.bobChild))
	s.Equal(&s.bobParent, s.stackOf(s.adaChild), "stacks of others are untouched")
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_DeletingAllStepsKeepsTheNotesOfOthers() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		_, err := tx.ReleaseSharedNotes(ctx, s.ada)
		s.Require().NoError(err)
		s.Require().NoError(tx.ReparentForeignStackChildren(ctx, s.ada))
		s.Require().NoError(tx.DeleteNotes(ctx, s.ada))
		s.Require().NoError(tx.DeleteUser(ctx, s.ada))
	})

	s.Equal(0, s.count(`select count(*) from users where id = ?`, s.ada))
	s.Equal(0, s.count(`select count(*) from notes where author = ?`, s.ada))
	s.Equal(3, s.count(`select count(*) from notes where id in (?, ?, ?)`, s.bobChild, s.caraChild, s.bobParent),
		"children of others in her stack and the parent of her child remain")
	s.Equal(0, s.count(`select count(*) from votes`), "her vote and the vote on her note are gone")
	s.Equal(0, s.count(`select count(*) from reactions`))
	s.Equal(0, s.count(`select count(*) from board_sessions where "user" = ?`, s.ada))
	s.Equal(0, s.count(`select count(*) from board_templates where creator = ?`, s.ada))
	s.Equal(0, s.count(`select count(*) from github_users where "user" = ?`, s.ada))
	s.Equal(4, s.count(`select count(*) from boards`), "boards are only deleted by decision")
}

// Boards

func (s *DatabaseDataProtectionTestSuite) Test_Database_CountAndDeleteBoard() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		board, err := tx.LockBoard(ctx, s.team)
		s.Require().NoError(err)
		s.Equal(s.team, board.ID)

		counts, err := tx.CountBoardData(ctx, s.team)
		s.Require().NoError(err)
		s.Equal(auditlog.BoardDeletionCounts{Notes: 1, Participants: 4}, counts)

		s.Require().NoError(tx.DeleteBoard(ctx, s.team))
		_, err = tx.LockBoard(ctx, s.team)
		s.ErrorIs(err, sql.ErrNoRows)
	})

	s.Equal(0, s.count(`select count(*) from notes where board = ?`, s.team))
	s.Equal(0, s.count(`select count(*) from board_sessions where board = ?`, s.team))
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_ParticipantsAndOwners() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		dan, err := tx.GetParticipant(ctx, s.team, s.dan)
		s.Require().NoError(err)
		s.True(dan.Banned)

		_, err = tx.GetParticipant(ctx, s.foreign, s.ada)
		s.ErrorIs(err, sql.ErrNoRows)

		owners, err := tx.BoardOwners(ctx, s.team)
		s.Require().NoError(err)
		s.Equal([]uuid.UUID{s.ada}, owners)
	})
}

func (s *DatabaseDataProtectionTestSuite) Test_Database_TransferChangesRolesAndRemovesOnlyTheSession() {
	s.inTx(func(ctx context.Context, tx TxDatabase) {
		s.Require().NoError(tx.SetRole(ctx, s.shared, s.cara, role.OwnerRole))
		s.Require().NoError(tx.RemoveParticipant(ctx, s.shared, s.bob))

		owners, err := tx.BoardOwners(ctx, s.shared)
		s.Require().NoError(err)
		s.Equal([]uuid.UUID{s.cara}, owners)

		summary, err := tx.GetBoardSummary(ctx, s.shared)
		s.Require().NoError(err)
		s.Require().NotNil(summary.Owner)
		s.Equal(s.cara, summary.Owner.ID)
		s.Equal(2, summary.ParticipantCount)
	})

	s.Equal(2, s.count(`select count(*) from notes where author = ?`, s.bob), "the notes of the removed owner stay")
}

// Audit log

func (s *DatabaseDataProtectionTestSuite) Test_Database_FindAuditEntryReturnsTheLatestEntryOfTheActionOnTheTarget() {
	ctx := context.Background()
	audit := auditlog.NewDatabase(s.db)
	target := s.ada.String()
	targetType := auditlog.TargetTypeUser
	insert := func(action auditlog.Action, at time.Time) uuid.UUID {
		details, _ := json.Marshal(map[string]any{})
		row, err := audit.Insert(ctx, auditlog.DatabaseEntry{
			OccurredAt: at, ActorType: auditlog.ActorTypeCLI, Action: action,
			TargetType: &targetType, TargetID: &target, Details: details,
		})
		s.Require().NoError(err)
		return row.ID
	}
	insert(auditlog.ActionUserDeleted, s.base)
	latest := insert(auditlog.ActionUserDeleted, s.base.Add(time.Hour))
	insert(auditlog.ActionAdminGranted, s.base.Add(2*time.Hour))

	entry, err := s.database.FindAuditEntry(ctx, auditlog.ActionUserDeleted, s.ada)
	s.Require().NoError(err)
	s.Equal(latest, entry.ID)

	_, err = s.database.FindAuditEntry(ctx, auditlog.ActionUserDeleted, s.bob)
	s.True(errors.Is(err, sql.ErrNoRows))
}
