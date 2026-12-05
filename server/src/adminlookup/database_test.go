package adminlookup

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"uuid"

	"github.com/stretchr/testify/suite"
	"github.com/uptrace/bun"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/initialize/testDbTemplates"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

// DatabaseAdminLookupTestSuite runs against a migrated Postgres database (testcontainers).
type DatabaseAdminLookupTestSuite struct {
	suite.Suite
	db       *bun.DB
	database Database

	ada, adalbert, aerger, percent, underscore, anonymous, oidcUser, deploymentOIDC uuid.UUID
	provider                                                                        uuid.UUID
	shared, solo, orphanedOld, orphanedNew, unnamed                                 uuid.UUID
	column, note, voting                                                            uuid.UUID
	base                                                                            time.Time
}

func TestDatabaseAdminLookupTestSuite(t *testing.T) {
	suite.Run(t, new(DatabaseAdminLookupTestSuite))
}

func (s *DatabaseAdminLookupTestSuite) SetupTest() {
	// fixed ids: the seeded template database is cached by the seed name
	id := func(n string) uuid.UUID { return uuid.MustParse("a0d1c000-0000-4000-8000-0000000000" + n) }
	s.ada, s.adalbert, s.aerger, s.percent = id("01"), id("02"), id("03"), id("04")
	s.underscore, s.anonymous, s.oidcUser, s.deploymentOIDC = id("05"), id("06"), id("07"), id("08")
	s.provider = id("10")
	s.shared, s.solo, s.orphanedOld, s.orphanedNew, s.unnamed = id("20"), id("21"), id("22"), id("23"), id("24")
	s.column, s.note, s.voting = id("30"), id("31"), id("32")
	s.base = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	s.db = testDbTemplates.NewBaseTestDB(s.T(), false, testDbTemplates.AdditionalSeed{
		Name: "admin_lookup_database_test_data",
		Func: s.seed,
	})
	s.database = NewDatabase(s.db)
}

func (s *DatabaseAdminLookupTestSuite) seed(db *bun.DB) {
	ctx := context.Background()
	exec := func(query string, args ...any) {
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			panic(err)
		}
	}
	at := func(minutes int) time.Time { return s.base.Add(time.Duration(minutes) * time.Minute) }

	exec(`insert into users (id, name, account_type, created_at, instance_role) values (?, 'Ada', 'GITHUB', ?, 'ADMIN')`, s.ada, at(0))
	exec(`insert into users (id, name, account_type, created_at) values (?, 'adalbert', 'GOOGLE', ?)`, s.adalbert, at(1))
	exec(`insert into users (id, name, account_type, created_at) values (?, 'Ärger Äbelmann', 'MICROSOFT', ?)`, s.aerger, at(2))
	exec(`insert into users (id, name, account_type, created_at) values (?, '50% off', 'APPLE', ?)`, s.percent, at(3))
	exec(`insert into users (id, name, account_type, created_at) values (?, '50x_off', 'AZURE_AD', ?)`, s.underscore, at(4))
	exec(`insert into users (id, name, account_type, created_at) values (?, 'Adaptive Owl', 'ANONYMOUS', ?)`, s.anonymous, at(5))
	exec(`insert into users (id, name, account_type, created_at) values (?, 'Oidc Person', 'OIDC', ?)`, s.oidcUser, at(6))
	exec(`insert into users (id, name, account_type, created_at) values (?, 'Deployment Person', 'OIDC', ?)`, s.deploymentOIDC, at(7))

	exec(`insert into github_users ("user", id, name, avatar_url) values (?, 'gh-4711', 'Ada GitHub', 'https://avatars.example/ada')`, s.ada)
	exec(`insert into google_users ("user", id, name) values (?, '108234567890123456789', 'Adalbert G.')`, s.adalbert)
	exec(`insert into microsoft_users ("user", id, name) values (?, 'shared-subject', 'Ärger MS')`, s.aerger)
	exec(`insert into apple_users ("user", id, name) values (?, 'apple-1', '50% off')`, s.percent)
	exec(`insert into azure_ad_users ("user", id, name) values (?, 'azure-1', '50x_off')`, s.underscore)
	exec(`insert into auth_providers (id, slug, display_name, discovery_url, client_id, client_secret_enc) values (?, 'company-sso', 'Company SSO', 'https://sso.example.com', 'scrumlr', '\x00')`, s.provider)
	exec(`insert into oidc_users ("user", id, name, provider_id) values (?, 'shared-subject', 'Oidc', ?)`, s.oidcUser, s.provider)
	exec(`insert into oidc_users ("user", id, name, provider_id) values (?, 'deployment-1', 'Deployment', ?)`, s.deploymentOIDC, users.DeploymentOIDCProviderID)

	// shared: two owners (Ada, adalbert), a banned moderator, an anonymous participant
	exec(`insert into boards (id, name, description, access_policy, created_at, last_modified_at) values (?, 'Shared retro', 'secret description', 'BY_INVITE', ?, ?)`, s.shared, at(0), at(100))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'OWNER', ?)`, s.ada, s.shared, at(10))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'OWNER', ?)`, s.adalbert, s.shared, at(11))
	exec(`insert into board_sessions ("user", board, role, created_at, banned) values (?, ?, 'MODERATOR', ?, true)`, s.aerger, s.shared, at(12))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'PARTICIPANT', ?)`, s.anonymous, s.shared, at(9))
	// solo: Ada is the only owner
	exec(`insert into boards (id, name, created_at, last_modified_at) values (?, 'Solo retro', ?, ?)`, s.solo, at(0), at(50))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'OWNER', ?)`, s.ada, s.solo, at(20))
	// orphaned boards: no OWNER session
	exec(`insert into boards (id, name, created_at, last_modified_at) values (?, 'Old orphan', ?, ?)`, s.orphanedOld, at(0), at(30))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'MODERATOR', ?)`, s.ada, s.orphanedOld, at(5))
	exec(`insert into boards (id, created_at, last_modified_at) values (?, ?, ?)`, s.orphanedNew, at(0), at(40))
	// unnamed board with an owner
	exec(`insert into boards (id, created_at, last_modified_at) values (?, ?, ?)`, s.unnamed, at(0), at(60))
	exec(`insert into board_sessions ("user", board, role, created_at) values (?, ?, 'OWNER', ?)`, s.percent, s.unnamed, at(1))

	// contents of Ada on the shared board
	exec(`insert into columns (id, board, name) values (?, ?, 'Went well')`, s.column, s.shared)
	exec(`insert into notes (id, author, board, "column", text) values (?, ?, ?, ?, 'secret note text')`, s.note, s.ada, s.shared, s.column)
	exec(`insert into notes (author, board, "column", text) values (?, ?, ?, 'another note')`, s.ada, s.shared, s.column)
	exec(`insert into votings (id, board, vote_limit) values (?, ?, 5)`, s.voting, s.shared)
	exec(`insert into votes (board, voting, "user", note) values (?, ?, ?, ?)`, s.shared, s.voting, s.ada, s.note)
	exec(`insert into reactions (note, "user", reaction_type) values (?, ?, 'heart')`, s.note, s.ada)
	exec(`insert into board_templates (name, creator) values ('Ada template', ?)`, s.ada)
}

func (s *DatabaseAdminLookupTestSuite) idsOf(found []DatabaseUser) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(found))
	for _, user := range found {
		ids = append(ids, user.ID)
	}
	return ids
}

// Name search

func (s *DatabaseAdminLookupTestSuite) Test_Database_NamePrefixIgnoresCaseAndIsSortedByName() {
	found, err := s.database.FindUsersByNamePrefix(context.Background(), "ADA", nil, 21)

	s.Require().NoError(err)
	s.Equal([]uuid.UUID{s.ada, s.adalbert, s.anonymous}, s.idsOf(found), "Ada, adalbert, Adaptive Owl")
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_NamePrefixIgnoresCaseOfUmlauts() {
	found, err := s.database.FindUsersByNamePrefix(context.Background(), "äRG", nil, 21)

	s.Require().NoError(err)
	s.Equal([]uuid.UUID{s.aerger}, s.idsOf(found))
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_NamePrefixIsNoContainsSearch() {
	found, err := s.database.FindUsersByNamePrefix(context.Background(), "belmann", nil, 21)

	s.Require().NoError(err)
	s.Empty(found)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_NamePrefixTreatsWildcardsLiterally() {
	percent, err := s.database.FindUsersByNamePrefix(context.Background(), "50%", nil, 21)
	s.Require().NoError(err)
	s.Equal([]uuid.UUID{s.percent}, s.idsOf(percent), "% does not match 50x_off")

	underscore, err := s.database.FindUsersByNamePrefix(context.Background(), "50x_", nil, 21)
	s.Require().NoError(err)
	s.Equal([]uuid.UUID{s.underscore}, s.idsOf(underscore))

	single, err := s.database.FindUsersByNamePrefix(context.Background(), "50_", nil, 21)
	s.Require().NoError(err)
	s.Empty(single, "_ does not match a single character")
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_NamePrefixRespectsLimitAndAccountType() {
	limited, err := s.database.FindUsersByNamePrefix(context.Background(), "ada", nil, 2)
	s.Require().NoError(err)
	s.Equal([]uuid.UUID{s.ada, s.adalbert}, s.idsOf(limited))

	anonymous := common.Anonymous
	filtered, err := s.database.FindUsersByNamePrefix(context.Background(), "ada", &anonymous, 21)
	s.Require().NoError(err)
	s.Equal([]uuid.UUID{s.anonymous}, s.idsOf(filtered))
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_FoundUsersCarryRoleBoardCountAndProvider() {
	found, err := s.database.FindUsersByNamePrefix(context.Background(), "Ada", nil, 21)

	s.Require().NoError(err)
	s.Require().Len(found, 3)
	s.Equal("Ada", found[0].Name)
	s.Equal(common.GitHub, found[0].AccountType)
	s.Equal(users.InstanceRoleAdmin, found[0].InstanceRole)
	s.Equal(3, found[0].BoardCount)
	s.True(s.base.Equal(found[0].CreatedAt))
	s.Equal(1, found[2].BoardCount, "the anonymous user has one board")
	s.Nil(found[0].OIDCProviderID, "a GitHub user has no OIDC provider")
	s.Nil(found[0].OIDCProviderSlug)

	oidc, err := s.database.FindUsersByNamePrefix(context.Background(), "Oidc", nil, 21)
	s.Require().NoError(err)
	s.Require().Len(oidc, 1)
	s.Require().NotNil(oidc[0].OIDCProviderID)
	s.Equal(s.provider, *oidc[0].OIDCProviderID)
	s.Require().NotNil(oidc[0].OIDCProviderSlug)
	s.Equal("company-sso", *oidc[0].OIDCProviderSlug)

	deployment, err := s.database.FindUsersByNamePrefix(context.Background(), "Deployment", nil, 21)
	s.Require().NoError(err)
	s.Require().Len(deployment, 1)
	s.Require().NotNil(deployment[0].OIDCProviderID)
	s.Equal(users.DeploymentOIDCProviderID, *deployment[0].OIDCProviderID)
	s.Nil(deployment[0].OIDCProviderSlug, "the provider of the deployment has no row in auth_providers")
}

// Subject search

func (s *DatabaseAdminLookupTestSuite) Test_Database_SubjectIsSearchedInAllProviderTables() {
	found, err := s.database.FindUsersBySubject(context.Background(), "shared-subject")

	s.Require().NoError(err)
	s.ElementsMatch([]uuid.UUID{s.aerger, s.oidcUser}, s.idsOf(found))
	for _, user := range found {
		if user.ID == s.oidcUser {
			s.Require().NotNil(user.OIDCProviderSlug)
			s.Equal("company-sso", *user.OIDCProviderSlug)
		}
	}
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_SubjectMatchesExactly() {
	for _, subject := range []string{"108234567890123456789", "gh-4711", "apple-1", "azure-1", "deployment-1"} {
		found, err := s.database.FindUsersBySubject(context.Background(), subject)
		s.Require().NoError(err)
		s.Len(found, 1, subject)
	}
	partial, err := s.database.FindUsersBySubject(context.Background(), "gh-")
	s.Require().NoError(err)
	s.Empty(partial)
}

// Single user

func (s *DatabaseAdminLookupTestSuite) Test_Database_GetUnknownUserIsNoRows() {
	_, err := s.database.GetUser(context.Background(), uuid.New())

	s.ErrorIs(err, sql.ErrNoRows)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_IdentitiesOfAUser() {
	oidc, err := s.database.GetIdentities(context.Background(), s.oidcUser)
	s.Require().NoError(err)
	s.Require().Len(oidc, 1)
	s.Equal(common.TypeOIDC, oidc[0].ProviderType)
	s.Equal("shared-subject", oidc[0].Subject)
	s.Require().NotNil(oidc[0].OIDCProviderSlug)
	s.Equal("company-sso", *oidc[0].OIDCProviderSlug)

	deployment, err := s.database.GetIdentities(context.Background(), s.deploymentOIDC)
	s.Require().NoError(err)
	s.Require().Len(deployment, 1)
	s.Require().NotNil(deployment[0].OIDCProviderID)
	s.Equal(users.DeploymentOIDCProviderID, *deployment[0].OIDCProviderID)

	anonymous, err := s.database.GetIdentities(context.Background(), s.anonymous)
	s.Require().NoError(err)
	s.Empty(anonymous)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_CountsOfAUser() {
	counts, err := s.database.GetUserCounts(context.Background(), s.ada)

	s.Require().NoError(err)
	s.Equal(UserCounts{Notes: 2, Votes: 1, Reactions: 1, Templates: 1, SoleOwnerBoards: 1}, counts, "only the solo board is owned alone")
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_CountsOfAUserWithoutContents() {
	counts, err := s.database.GetUserCounts(context.Background(), s.anonymous)

	s.Require().NoError(err)
	s.Equal(UserCounts{}, counts)
}

// Boards of a user

func (s *DatabaseAdminLookupTestSuite) Test_Database_BoardsOfAUserAreNewestFirstWithOwnerCount() {
	found, err := s.database.ListUserBoards(context.Background(), s.ada, nil, 10)

	s.Require().NoError(err)
	s.Require().Len(found, 3)
	s.Equal([]uuid.UUID{s.solo, s.shared, s.orphanedOld}, []uuid.UUID{found[0].ID, found[1].ID, found[2].ID})
	s.Equal(role.OwnerRole, found[0].Role)
	s.Equal(1, found[0].OwnerCount)
	s.Equal(2, found[1].OwnerCount)
	s.Equal(4, found[1].ParticipantCount)
	s.Equal(0, found[2].OwnerCount)
	s.True(s.base.Add(20 * time.Minute).Equal(found[0].JoinedAt))
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_BoardsOfAUserContinueAfterTheKeyset() {
	first, err := s.database.ListUserBoards(context.Background(), s.ada, nil, 1)
	s.Require().NoError(err)
	s.Require().Len(first, 1)

	rest, err := s.database.ListUserBoards(context.Background(), s.ada, &Keyset{At: first[0].JoinedAt, ID: first[0].ID}, 10)

	s.Require().NoError(err)
	s.Equal(2, len(rest))
	s.Equal(s.shared, rest[0].ID)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_BoardsOfAUserWithoutBoardsAreEmpty() {
	found, err := s.database.ListUserBoards(context.Background(), s.deploymentOIDC, nil, 10)

	s.Require().NoError(err)
	s.Empty(found)
}

// Boards

func (s *DatabaseAdminLookupTestSuite) Test_Database_BoardWithOwnerAndWithoutName() {
	board, err := s.database.GetBoard(context.Background(), s.unnamed)

	s.Require().NoError(err)
	s.Nil(board.Name)
	s.Equal(boards.Public, board.AccessPolicy)
	s.Equal(1, board.ParticipantCount)
	s.Require().NotNil(board.OwnerID)
	s.Equal(s.percent, *board.OwnerID)
	s.Require().NotNil(board.OwnerName)
	s.Equal("50% off", *board.OwnerName)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_BoardWithTwoOwnersNamesTheFirstOwner() {
	board, err := s.database.GetBoard(context.Background(), s.shared)

	s.Require().NoError(err)
	s.Require().NotNil(board.Name)
	s.Equal("Shared retro", *board.Name)
	s.Equal(boards.ByInvite, board.AccessPolicy)
	s.Equal(4, board.ParticipantCount)
	s.Require().NotNil(board.OwnerID)
	s.Equal(s.ada, *board.OwnerID)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_GetUnknownBoardIsNoRows() {
	_, err := s.database.GetBoard(context.Background(), uuid.New())

	s.ErrorIs(err, sql.ErrNoRows)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_OrphanedBoardsHaveNoOwnerSessionAndAreRecentlyModifiedFirst() {
	found, err := s.database.ListOrphanedBoards(context.Background(), nil, 10)

	s.Require().NoError(err)
	s.Require().Len(found, 2)
	s.Equal([]uuid.UUID{s.orphanedNew, s.orphanedOld}, []uuid.UUID{found[0].ID, found[1].ID})
	s.Nil(found[0].OwnerID)
	s.Equal(1, found[1].ParticipantCount, "the moderator is still a participant")

	rest, err := s.database.ListOrphanedBoards(context.Background(), &Keyset{At: found[0].LastModifiedAt, ID: found[0].ID}, 10)
	s.Require().NoError(err)
	s.Require().Len(rest, 1)
	s.Equal(s.orphanedOld, rest[0].ID)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_CountsOfABoard() {
	counts, err := s.database.GetBoardCounts(context.Background(), s.shared)

	s.Require().NoError(err)
	s.Equal(BoardCounts{Columns: 1, Notes: 2, Votings: 1}, counts)
}

// Participants

func (s *DatabaseAdminLookupTestSuite) Test_Database_ParticipantsAreSortedByRoleThenJoinedAt() {
	found, err := s.database.ListParticipants(context.Background(), s.shared, nil, 10)

	s.Require().NoError(err)
	s.Require().Len(found, 4)
	s.Equal([]uuid.UUID{s.ada, s.adalbert, s.aerger, s.anonymous},
		[]uuid.UUID{found[0].UserID, found[1].UserID, found[2].UserID, found[3].UserID},
		"owners, moderator, participant; the participant joined first but comes last")
	s.True(found[2].Banned, "banned participants are listed")
	s.Equal(role.ModeratorRole, found[2].Role)
	s.Equal(common.Anonymous, found[3].AccountType)
	s.Equal("Adaptive Owl", found[3].Name)
}

func (s *DatabaseAdminLookupTestSuite) Test_Database_ParticipantsContinueAfterTheKeyset() {
	first, err := s.database.ListParticipants(context.Background(), s.shared, nil, 2)
	s.Require().NoError(err)
	s.Require().Len(first, 2)

	rest, err := s.database.ListParticipants(context.Background(), s.shared, &Keyset{Rank: 0, At: first[1].JoinedAt, ID: first[1].UserID}, 10)

	s.Require().NoError(err)
	s.Require().Len(rest, 2)
	s.Equal(s.aerger, rest[0].UserID)
	s.Equal(s.anonymous, rest[1].UserID)
}
