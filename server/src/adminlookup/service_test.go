package adminlookup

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
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/boards"
	"scrumlr.io/server/common"
	"scrumlr.io/server/role"
	"scrumlr.io/server/users"
)

var errDatabaseDown = errors.New("connection lost")

func newTestService(t *testing.T) (Service, *MockDatabase, *auditlog.MockWriter) {
	t.Helper()
	db := NewMockDatabase(t)
	writer := auditlog.NewMockWriter(t)
	return NewService(db, writer), db, writer
}

// recordSearches accepts every audit entry and collects them.
func recordSearches(writer *auditlog.MockWriter) *[]auditlog.Entry {
	entries := &[]auditlog.Entry{}
	writer.EXPECT().Write(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, entry auditlog.Entry) (uuid.UUID, error) {
		*entries = append(*entries, entry)
		return uuid.New(), nil
	}).Maybe()
	return entries
}

func ptr[T any](v T) *T { return &v }

func someUser(name string, accountType common.AccountType) DatabaseUser {
	return DatabaseUser{
		ID:           uuid.New(),
		Name:         name,
		AccountType:  accountType,
		CreatedAt:    time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC),
		InstanceRole: users.InstanceRoleUser,
		BoardCount:   3,
	}
}

func namesOf(hits []UserHit) []string {
	names := make([]string, 0, len(hits))
	for _, hit := range hits {
		names = append(names, hit.Name)
	}
	return names
}

// Search by id

func TestService_SearchByUserIDFindsTheUser(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	user := someUser("Ada", common.GitHub)
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, nil)
	db.EXPECT().GetBoard(mock.Anything, user.ID).Return(DatabaseBoard{}, sql.ErrNoRows).Maybe()

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByID, ID: user.ID})

	require.NoError(t, err)
	require.Len(t, result.Users, 1)
	hit := result.Users[0]
	assert.Equal(t, user.ID, hit.ID)
	assert.Equal(t, "Ada", hit.Name)
	assert.Equal(t, common.GitHub, hit.AccountType)
	assert.Equal(t, user.CreatedAt, hit.CreatedAt)
	assert.Equal(t, 3, hit.BoardCount)
	assert.Equal(t, users.InstanceRoleUser, hit.InstanceRole)
	assert.Equal(t, MatchedByID, hit.MatchedBy)
	assert.Nil(t, result.BoardMatch)
	assert.False(t, result.Truncated)
}

func TestService_SearchByBoardIDReturnsTheBoardInsteadOfUsers(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	boardID := uuid.New()
	db.EXPECT().GetUser(mock.Anything, boardID).Return(DatabaseUser{}, sql.ErrNoRows).Maybe()
	db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID, Name: ptr("Retro 42")}, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByID, ID: boardID})

	require.NoError(t, err)
	assert.NotNil(t, result.Users)
	assert.Empty(t, result.Users, "the participants of the board are not listed inline")
	require.NotNil(t, result.BoardMatch)
	assert.Equal(t, boardID, result.BoardMatch.ID)
	assert.Equal(t, ptr("Retro 42"), result.BoardMatch.Name)
}

func TestService_SearchByBoardLinkReturnsTheBoardWithoutLookingForUsers(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	boardID := uuid.New()
	// no GetUser expectation: a link always points to a board
	db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID}, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByBoardLink, ID: boardID})

	require.NoError(t, err)
	assert.Empty(t, result.Users)
	require.NotNil(t, result.BoardMatch)
	assert.Equal(t, boardID, result.BoardMatch.ID)
	assert.Nil(t, result.BoardMatch.Name, "a board without name has no name")
}

func TestService_SearchByUUIDThatIsNeitherUserNorBoardFindsNothing(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, sql.ErrNoRows)
	db.EXPECT().GetBoard(mock.Anything, id).Return(DatabaseBoard{}, sql.ErrNoRows)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByID, ID: id})

	require.NoError(t, err)
	assert.NotNil(t, result.Users, "an empty result is an empty list, not null")
	assert.Empty(t, result.Users)
	assert.Nil(t, result.BoardMatch)
	assert.False(t, result.Truncated)
}

func TestService_SearchByBoardLinkToUnknownBoardFindsNothing(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	id := uuid.New()
	db.EXPECT().GetBoard(mock.Anything, id).Return(DatabaseBoard{}, sql.ErrNoRows)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByBoardLink, ID: id})

	require.NoError(t, err)
	assert.NotNil(t, result.Users)
	assert.Empty(t, result.Users)
	assert.Nil(t, result.BoardMatch)
}

func TestService_SearchByIDIgnoresTheAccountTypeFilter(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	user := someUser("Ada", common.GitHub)
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, nil)
	db.EXPECT().GetBoard(mock.Anything, user.ID).Return(DatabaseBoard{}, sql.ErrNoRows).Maybe()

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByID, ID: user.ID, AccountType: ptr(common.Google)})

	require.NoError(t, err)
	require.Len(t, result.Users, 1, "an id always finds its user")
	assert.Equal(t, user.ID, result.Users[0].ID)
}

func TestService_SearchFailureOfTheDatabaseIsAnError(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, errDatabaseDown)
	db.EXPECT().GetBoard(mock.Anything, id).Return(DatabaseBoard{}, sql.ErrNoRows).Maybe()

	_, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByID, ID: id})

	assert.Error(t, err)
}

// Search by provider subject

func TestService_SearchBySubjectFindsUsersOfAllProviders(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	google := someUser("Ada", common.Google)
	oidc := someUser("Ada L.", common.TypeOIDC)
	oidc.OIDCProviderID = ptr(uuid.New())
	oidc.OIDCProviderSlug = ptr("company-sso")
	db.EXPECT().FindUsersBySubject(mock.Anything, "4711").Return([]DatabaseUser{google, oidc}, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryBySubject, Subject: "4711"})

	require.NoError(t, err)
	require.Len(t, result.Users, 2)
	for _, hit := range result.Users {
		assert.Equal(t, MatchedByProviderSubject, hit.MatchedBy)
	}
	assert.Equal(t, ptr("google"), result.Users[0].ProviderName)
	assert.Equal(t, ptr("company-sso"), result.Users[1].ProviderName)
}

func TestService_SearchBySubjectIgnoresTheAccountTypeFilter(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	google := someUser("Ada", common.Google)
	db.EXPECT().FindUsersBySubject(mock.Anything, "4711").Return([]DatabaseUser{google}, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryBySubject, Subject: "4711", AccountType: ptr(common.GitHub)})

	require.NoError(t, err)
	require.Len(t, result.Users, 1, "a subject always finds its user")
	assert.Equal(t, google.ID, result.Users[0].ID)
}

func TestService_SearchByBoardLinkIgnoresTheAccountTypeFilter(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	boardID := uuid.New()
	db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID}, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByBoardLink, ID: boardID, AccountType: ptr(common.GitHub)})

	require.NoError(t, err)
	require.NotNil(t, result.BoardMatch)
	assert.Equal(t, boardID, result.BoardMatch.ID)
}

// Search by name

func TestService_SearchByNameAsksForOneMoreThanTheMaximum(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Ada", (*common.AccountType)(nil), MaxSearchResults+1).
		Return([]DatabaseUser{someUser("Ada", common.Google), someUser("adalbert", common.GitHub)}, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByName, NamePrefix: "Ada"})

	require.NoError(t, err)
	assert.Equal(t, []string{"Ada", "adalbert"}, namesOf(result.Users), "the order of the database is kept")
	for _, hit := range result.Users {
		assert.Equal(t, MatchedByName, hit.MatchedBy)
	}
	assert.False(t, result.Truncated)
	assert.Nil(t, result.BoardMatch)
}

func TestService_SearchByNameReturnsAtMostTwentyUsersAndMarksTheResultTruncated(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	found := make([]DatabaseUser, MaxSearchResults+1)
	for i := range found {
		found[i] = someUser("Ada", common.Google)
	}
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Ada", (*common.AccountType)(nil), MaxSearchResults+1).Return(found, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByName, NamePrefix: "Ada"})

	require.NoError(t, err)
	assert.Len(t, result.Users, MaxSearchResults)
	assert.True(t, result.Truncated)
	assert.Equal(t, found[MaxSearchResults-1].ID, result.Users[MaxSearchResults-1].ID)
}

func TestService_SearchByNameWithExactlyTwentyUsersIsNotTruncated(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	found := make([]DatabaseUser, MaxSearchResults)
	for i := range found {
		found[i] = someUser("Ada", common.Google)
	}
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Ada", (*common.AccountType)(nil), MaxSearchResults+1).Return(found, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByName, NamePrefix: "Ada"})

	require.NoError(t, err)
	assert.Len(t, result.Users, MaxSearchResults)
	assert.False(t, result.Truncated)
}

func TestService_SearchByNamePassesTheAccountTypeFilter(t *testing.T) {
	service, db, writer := newTestService(t)
	recordSearches(writer)
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Ada", ptr(common.Anonymous), MaxSearchResults+1).Return([]DatabaseUser{}, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByName, NamePrefix: "Ada", AccountType: ptr(common.Anonymous)})

	require.NoError(t, err)
	assert.NotNil(t, result.Users)
	assert.Empty(t, result.Users)
}

// Provider name and instance role of hits

func TestService_SearchHitsNameTheirProvider(t *testing.T) {
	deploymentOIDC := someUser("Deployment OIDC", common.TypeOIDC)
	deploymentOIDC.OIDCProviderID = ptr(users.DeploymentOIDCProviderID)
	customOIDC := someUser("Custom OIDC", common.TypeOIDC)
	customOIDC.OIDCProviderID = ptr(uuid.New())
	customOIDC.OIDCProviderSlug = ptr("company-sso")
	deletedProvider := someUser("Deleted provider", common.TypeOIDC)
	deletedProvider.OIDCProviderID = ptr(uuid.New())

	tests := []struct {
		user     DatabaseUser
		expected *string
	}{
		{user: someUser("Anonymous", common.Anonymous), expected: nil},
		{user: someUser("Google", common.Google), expected: ptr("google")},
		{user: someUser("GitHub", common.GitHub), expected: ptr("github")},
		{user: someUser("Microsoft", common.Microsoft), expected: ptr("microsoft")},
		{user: someUser("Azure", common.AzureAd), expected: ptr("azure_ad")},
		{user: someUser("Apple", common.Apple), expected: ptr("apple")},
		{user: deploymentOIDC, expected: ptr("oidc")},
		{user: customOIDC, expected: ptr("company-sso")},
		{user: deletedProvider, expected: nil},
	}
	for _, tt := range tests {
		t.Run(tt.user.Name, func(t *testing.T) {
			service, db, writer := newTestService(t)
			recordSearches(writer)
			db.EXPECT().FindUsersByNamePrefix(mock.Anything, "abc", (*common.AccountType)(nil), MaxSearchResults+1).Return([]DatabaseUser{tt.user}, nil)

			result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByName, NamePrefix: "abc"})

			require.NoError(t, err)
			require.Len(t, result.Users, 1)
			assert.Equal(t, tt.expected, result.Users[0].ProviderName)
		})
	}
}

func TestService_SearchHitsShowTheEffectiveInstanceRole(t *testing.T) {
	admin := someUser("Admin", common.Google)
	admin.InstanceRole = users.InstanceRoleAdmin
	anonymousWithStoredAdminRole := someUser("Anonymous", common.Anonymous)
	anonymousWithStoredAdminRole.InstanceRole = users.InstanceRoleAdmin
	service, db, writer := newTestService(t)
	recordSearches(writer)
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "abc", (*common.AccountType)(nil), MaxSearchResults+1).
		Return([]DatabaseUser{admin, anonymousWithStoredAdminRole}, nil)

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByName, NamePrefix: "abc"})

	require.NoError(t, err)
	require.Len(t, result.Users, 2)
	assert.Equal(t, users.InstanceRoleAdmin, result.Users[0].InstanceRole)
	assert.Equal(t, users.InstanceRoleUser, result.Users[1].InstanceRole, "anonymous users are never admins")
}

// Audit of searches (fail closed)

func TestService_SearchIsAuditedWithMatchKindAndCountButWithoutTheTerm(t *testing.T) {
	service, db, writer := newTestService(t)
	entries := recordSearches(writer)
	actor := uuid.New()
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Secretname", (*common.AccountType)(nil), MaxSearchResults+1).
		Return([]DatabaseUser{someUser("Secretname One", common.Google), someUser("Secretname Two", common.GitHub)}, nil)

	_, err := service.SearchUsers(context.Background(), actor, SearchQuery{Kind: QueryByName, NamePrefix: "Secretname"})

	require.NoError(t, err)
	require.Len(t, *entries, 1, "every search writes exactly one entry")
	entry := (*entries)[0]
	require.NoError(t, entry.Validate())
	assert.Equal(t, auditlog.ActionUserSearched, entry.Action)
	assert.Equal(t, auditlog.ActorTypeAdmin, entry.Actor.Type)
	require.NotNil(t, entry.Actor.ID)
	assert.Equal(t, actor, *entry.Actor.ID)
	assert.Nil(t, entry.Target, "a search has no target")
	assert.Nil(t, entry.Actor.Label, "labels are only stored for deletions")
	assert.Nil(t, entry.ReasonCode, "reason codes are only stored for deletions")
	assert.Nil(t, entry.TicketRef)
	details, ok := entry.Details.(auditlog.UserSearchedDetails)
	require.True(t, ok, "details are %T", entry.Details)
	assert.Equal(t, []string{"name"}, details.MatchedBy)
	assert.Equal(t, 2, details.ResultCount)

	serialized, err := json.Marshal(entry)
	require.NoError(t, err)
	assert.NotContains(t, string(serialized), "Secretname", "neither the term nor found names are recorded")
}

func TestService_SearchAuditNeverContainsTheTerm(t *testing.T) {
	boardID := uuid.New()
	tests := []struct {
		name   string
		query  SearchQuery
		term   string
		expect func(db *MockDatabase)
	}{
		{name: "id", query: SearchQuery{Kind: QueryByID, ID: boardID}, term: boardID.String(), expect: func(db *MockDatabase) {
			db.EXPECT().GetUser(mock.Anything, boardID).Return(DatabaseUser{}, sql.ErrNoRows).Maybe()
			db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID, Name: ptr("Retro")}, nil)
		}},
		{name: "subject", query: SearchQuery{Kind: QueryBySubject, Subject: "subject-4711"}, term: "subject-4711", expect: func(db *MockDatabase) {
			db.EXPECT().FindUsersBySubject(mock.Anything, "subject-4711").Return([]DatabaseUser{someUser("Ada", common.Google)}, nil)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service, db, writer := newTestService(t)
			entries := recordSearches(writer)
			tt.expect(db)

			_, err := service.SearchUsers(context.Background(), uuid.New(), tt.query)

			require.NoError(t, err)
			require.Len(t, *entries, 1)
			serialized, err := json.Marshal((*entries)[0])
			require.NoError(t, err)
			assert.NotContains(t, string(serialized), tt.term)
		})
	}
}

func TestService_SearchAuditNamesHowUsersWereFound(t *testing.T) {
	userID := uuid.New()
	boardID := uuid.New()
	tests := []struct {
		name              string
		query             SearchQuery
		expect            func(db *MockDatabase)
		expectedMatchedBy []string
		expectedCount     int
	}{
		{name: "user id", query: SearchQuery{Kind: QueryByID, ID: userID}, expect: func(db *MockDatabase) {
			user := someUser("Ada", common.Google)
			user.ID = userID
			db.EXPECT().GetUser(mock.Anything, userID).Return(user, nil)
			db.EXPECT().GetBoard(mock.Anything, userID).Return(DatabaseBoard{}, sql.ErrNoRows).Maybe()
		}, expectedMatchedBy: []string{"id"}, expectedCount: 1},
		{name: "board id", query: SearchQuery{Kind: QueryByID, ID: boardID}, expect: func(db *MockDatabase) {
			db.EXPECT().GetUser(mock.Anything, boardID).Return(DatabaseUser{}, sql.ErrNoRows).Maybe()
			db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID}, nil)
		}, expectedMatchedBy: []string{"board"}, expectedCount: 0},
		{name: "subject", query: SearchQuery{Kind: QueryBySubject, Subject: "4711"}, expect: func(db *MockDatabase) {
			db.EXPECT().FindUsersBySubject(mock.Anything, "4711").Return([]DatabaseUser{someUser("Ada", common.Google)}, nil)
		}, expectedMatchedBy: []string{"providerSubject"}, expectedCount: 1},
		{name: "nothing found", query: SearchQuery{Kind: QueryByName, NamePrefix: "Zyx"}, expect: func(db *MockDatabase) {
			db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Zyx", (*common.AccountType)(nil), MaxSearchResults+1).Return([]DatabaseUser{}, nil)
		}, expectedMatchedBy: []string{}, expectedCount: 0},
		{name: "truncated name search counts the returned users", query: SearchQuery{Kind: QueryByName, NamePrefix: "Ada"}, expect: func(db *MockDatabase) {
			found := make([]DatabaseUser, MaxSearchResults+1)
			for i := range found {
				found[i] = someUser("Ada", common.Google)
			}
			db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Ada", (*common.AccountType)(nil), MaxSearchResults+1).Return(found, nil)
		}, expectedMatchedBy: []string{"name"}, expectedCount: MaxSearchResults},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service, db, writer := newTestService(t)
			entries := recordSearches(writer)
			tt.expect(db)

			_, err := service.SearchUsers(context.Background(), uuid.New(), tt.query)

			require.NoError(t, err)
			require.Len(t, *entries, 1)
			details, ok := (*entries)[0].Details.(auditlog.UserSearchedDetails)
			require.True(t, ok)
			assert.ElementsMatch(t, tt.expectedMatchedBy, details.MatchedBy)
			assert.Equal(t, tt.expectedCount, details.ResultCount)
		})
	}
}

func TestService_SearchWithoutAuditEntryReturnsNoUsers(t *testing.T) {
	service, db, writer := newTestService(t)
	db.EXPECT().FindUsersByNamePrefix(mock.Anything, "Ada", (*common.AccountType)(nil), MaxSearchResults+1).
		Return([]DatabaseUser{someUser("Ada", common.Google)}, nil).Maybe()
	writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.UUID{}, errors.New("audit log unavailable"))

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByName, NamePrefix: "Ada"})

	require.Error(t, err)
	assert.Empty(t, result.Users, "fail closed: without audit entry no user is revealed")
	assert.Nil(t, result.BoardMatch)
}

func TestService_SearchWithoutAuditEntryRevealsNoBoard(t *testing.T) {
	service, db, writer := newTestService(t)
	boardID := uuid.New()
	db.EXPECT().GetUser(mock.Anything, boardID).Return(DatabaseUser{}, sql.ErrNoRows).Maybe()
	db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID}, nil).Maybe()
	writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.UUID{}, errors.New("audit log unavailable"))

	result, err := service.SearchUsers(context.Background(), uuid.New(), SearchQuery{Kind: QueryByID, ID: boardID})

	require.Error(t, err)
	assert.Empty(t, result.Users)
	assert.Nil(t, result.BoardMatch)
}

// User detail

func TestService_GetUserKeepsThePreviewFieldsAndAddsTheDetail(t *testing.T) {
	service, db, _ := newTestService(t)
	user := someUser("Ada", common.TypeOIDC)
	user.BoardCount = 12
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, nil)
	db.EXPECT().GetIdentities(mock.Anything, user.ID).Return([]DatabaseIdentity{
		{ProviderType: common.TypeOIDC, OIDCProviderID: ptr(uuid.New()), OIDCProviderSlug: ptr("company-sso"), Subject: "248289761001a1f3"},
	}, nil)
	db.EXPECT().GetUserCounts(mock.Anything, user.ID).Return(UserCounts{Notes: 212, Votes: 340, Reactions: 57, Templates: 2, SoleOwnerBoards: 2}, nil)

	detail, err := service.GetUser(context.Background(), uuid.New(), user.ID)

	require.NoError(t, err)
	assert.Equal(t, user.ID, detail.ID)
	assert.Equal(t, "Ada", detail.Name)
	assert.Equal(t, common.TypeOIDC, detail.AccountType)
	assert.Equal(t, users.InstanceRoleUser, detail.InstanceRole)
	assert.Equal(t, 12, detail.BoardCount)
	assert.Equal(t, user.CreatedAt, detail.CreatedAt)
	assert.False(t, detail.Current)
	assert.Equal(t, []Identity{{ProviderType: common.TypeOIDC, ProviderName: ptr("company-sso"), SubjectHint: "…a1f3"}}, detail.Identities)
	assert.Equal(t, UserCounts{Notes: 212, Votes: 340, Reactions: 57, Templates: 2, SoleOwnerBoards: 2}, detail.Counts)
}

func TestService_GetUserMasksSubjectsToTheirLastFourCharacters(t *testing.T) {
	service, db, _ := newTestService(t)
	user := someUser("Ada", common.Google)
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, nil)
	db.EXPECT().GetIdentities(mock.Anything, user.ID).Return([]DatabaseIdentity{
		{ProviderType: common.Google, Subject: "108234567890123456789"},
		{ProviderType: common.TypeOIDC, OIDCProviderID: ptr(users.DeploymentOIDCProviderID), Subject: "müller-ßöäü"},
	}, nil)
	db.EXPECT().GetUserCounts(mock.Anything, user.ID).Return(UserCounts{}, nil)

	detail, err := service.GetUser(context.Background(), uuid.New(), user.ID)

	require.NoError(t, err)
	require.Len(t, detail.Identities, 2)
	assert.Equal(t, "…6789", detail.Identities[0].SubjectHint)
	assert.Equal(t, ptr("google"), detail.Identities[0].ProviderName)
	assert.Equal(t, "…ßöäü", detail.Identities[1].SubjectHint, "characters, not bytes")
	assert.Equal(t, ptr("oidc"), detail.Identities[1].ProviderName)
	serialized, err := json.Marshal(detail)
	require.NoError(t, err)
	assert.NotContains(t, string(serialized), "108234567890123456789")
	assert.NotContains(t, string(serialized), "müller")
}

func TestService_GetUserOfAnonymousUserHasNoIdentities(t *testing.T) {
	service, db, _ := newTestService(t)
	user := someUser("Anonymous Owl", common.Anonymous)
	user.BoardCount = 0
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, nil)
	db.EXPECT().GetIdentities(mock.Anything, user.ID).Return(nil, nil)
	db.EXPECT().GetUserCounts(mock.Anything, user.ID).Return(UserCounts{}, nil)

	detail, err := service.GetUser(context.Background(), uuid.New(), user.ID)

	require.NoError(t, err)
	assert.NotNil(t, detail.Identities, "no identities is an empty list, not null")
	assert.Empty(t, detail.Identities)
	assert.Equal(t, 0, detail.BoardCount)
}

func TestService_GetUserMarksTheRequestingAdminAsCurrent(t *testing.T) {
	service, db, _ := newTestService(t)
	user := someUser("Ada", common.Google)
	user.InstanceRole = users.InstanceRoleAdmin
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, nil)
	db.EXPECT().GetIdentities(mock.Anything, user.ID).Return([]DatabaseIdentity{}, nil)
	db.EXPECT().GetUserCounts(mock.Anything, user.ID).Return(UserCounts{}, nil)

	detail, err := service.GetUser(context.Background(), user.ID, user.ID)

	require.NoError(t, err)
	assert.True(t, detail.Current)
	assert.Equal(t, users.InstanceRoleAdmin, detail.InstanceRole)
}

func TestService_GetUserShowsAnonymousUsersWithStoredAdminRoleAsUsers(t *testing.T) {
	service, db, _ := newTestService(t)
	user := someUser("Anonymous", common.Anonymous)
	user.InstanceRole = users.InstanceRoleAdmin
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, nil)
	db.EXPECT().GetIdentities(mock.Anything, user.ID).Return([]DatabaseIdentity{}, nil)
	db.EXPECT().GetUserCounts(mock.Anything, user.ID).Return(UserCounts{}, nil)

	detail, err := service.GetUser(context.Background(), uuid.New(), user.ID)

	require.NoError(t, err)
	assert.Equal(t, users.InstanceRoleUser, detail.InstanceRole)
}

func TestService_GetUnknownUserIsNotFound(t *testing.T) {
	service, db, _ := newTestService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, sql.ErrNoRows)

	_, err := service.GetUser(context.Background(), uuid.New(), id)

	assert.ErrorIs(t, err, ErrUserNotFound)
}

func TestService_GetUserFailureOfTheDatabaseIsNoNotFound(t *testing.T) {
	service, db, _ := newTestService(t)
	user := someUser("Ada", common.Google)
	db.EXPECT().GetUser(mock.Anything, user.ID).Return(user, nil)
	db.EXPECT().GetIdentities(mock.Anything, user.ID).Return(nil, errDatabaseDown).Maybe()
	db.EXPECT().GetUserCounts(mock.Anything, user.ID).Return(UserCounts{}, errDatabaseDown).Maybe()

	_, err := service.GetUser(context.Background(), uuid.New(), user.ID)

	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrUserNotFound)
}

// Boards of a user

func userBoardRow(boardRole role.Role, ownerCount int, joinedAt time.Time) DatabaseUserBoard {
	return DatabaseUserBoard{ID: uuid.New(), Name: ptr("Retro"), Role: boardRole, JoinedAt: joinedAt, OwnerCount: ownerCount, ParticipantCount: 5}
}

func TestService_ListUserBoardsMarksBoardsTheUserOwnsAlone(t *testing.T) {
	service, db, _ := newTestService(t)
	userID := uuid.New()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []DatabaseUserBoard{
		userBoardRow(role.OwnerRole, 1, now),
		userBoardRow(role.OwnerRole, 2, now.Add(-time.Hour)),
		userBoardRow(role.ModeratorRole, 1, now.Add(-2*time.Hour)),
		userBoardRow(role.ParticipantRole, 0, now.Add(-3*time.Hour)),
	}
	db.EXPECT().GetUser(mock.Anything, userID).Return(DatabaseUser{ID: userID}, nil).Maybe()
	db.EXPECT().ListUserBoards(mock.Anything, userID, (*Keyset)(nil), DefaultUserBoardsLimit+1).Return(rows, nil)

	page, err := service.ListUserBoards(context.Background(), userID, PageRequest{Limit: DefaultUserBoardsLimit})

	require.NoError(t, err)
	require.Len(t, page.Boards, 4)
	assert.True(t, page.Boards[0].SoleOwner, "owner without other owner")
	assert.False(t, page.Boards[1].SoleOwner, "owner with another owner")
	assert.False(t, page.Boards[2].SoleOwner, "moderator")
	assert.False(t, page.Boards[3].SoleOwner, "participant")
	assert.Equal(t, rows[0].ID, page.Boards[0].ID)
	assert.Equal(t, rows[0].Name, page.Boards[0].Name)
	assert.Equal(t, role.OwnerRole, page.Boards[0].Role)
	assert.Equal(t, now, page.Boards[0].JoinedAt)
	assert.Equal(t, 5, page.Boards[0].ParticipantCount)
	assert.Nil(t, page.NextCursor, "last page")
}

func TestService_ListUserBoardsContinuesAfterTheLastBoardOfAFullPage(t *testing.T) {
	service, db, _ := newTestService(t)
	userID := uuid.New()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []DatabaseUserBoard{
		userBoardRow(role.OwnerRole, 1, now),
		userBoardRow(role.ParticipantRole, 1, now.Add(-time.Hour)),
		userBoardRow(role.ParticipantRole, 1, now.Add(-2*time.Hour)),
	}
	db.EXPECT().GetUser(mock.Anything, userID).Return(DatabaseUser{ID: userID}, nil).Maybe()
	db.EXPECT().ListUserBoards(mock.Anything, userID, (*Keyset)(nil), 3).Return(rows, nil)

	page, err := service.ListUserBoards(context.Background(), userID, PageRequest{Limit: 2})

	require.NoError(t, err)
	require.Len(t, page.Boards, 2)
	require.NotNil(t, page.NextCursor)
	position, err := DecodeCursor(*page.NextCursor)
	require.NoError(t, err)
	assert.Equal(t, rows[1].ID, position.ID)
	assert.True(t, rows[1].JoinedAt.Equal(position.At))
}

func TestService_ListUserBoardsPassesThePositionOfTheCursor(t *testing.T) {
	service, db, _ := newTestService(t)
	userID := uuid.New()
	after := &Keyset{At: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ID: uuid.New()}
	db.EXPECT().GetUser(mock.Anything, userID).Return(DatabaseUser{ID: userID}, nil).Maybe()
	db.EXPECT().ListUserBoards(mock.Anything, userID, after, 11).Return([]DatabaseUserBoard{}, nil)

	page, err := service.ListUserBoards(context.Background(), userID, PageRequest{After: after, Limit: 10})

	require.NoError(t, err)
	assert.Empty(t, page.Boards)
	assert.Nil(t, page.NextCursor)
}

func TestService_ListUserBoardsOfUserWithoutBoardsIsAnEmptyList(t *testing.T) {
	service, db, _ := newTestService(t)
	userID := uuid.New()
	db.EXPECT().GetUser(mock.Anything, userID).Return(DatabaseUser{ID: userID}, nil)
	db.EXPECT().ListUserBoards(mock.Anything, userID, (*Keyset)(nil), DefaultUserBoardsLimit+1).Return(nil, nil)

	page, err := service.ListUserBoards(context.Background(), userID, PageRequest{Limit: DefaultUserBoardsLimit})

	require.NoError(t, err)
	assert.NotNil(t, page.Boards, "no boards is an empty list, not null")
	assert.Empty(t, page.Boards)
	assert.Nil(t, page.NextCursor)
}

func TestService_ListUserBoardsOfUnknownUserIsNotFound(t *testing.T) {
	service, db, _ := newTestService(t)
	userID := uuid.New()
	db.EXPECT().GetUser(mock.Anything, userID).Return(DatabaseUser{}, sql.ErrNoRows)
	db.EXPECT().ListUserBoards(mock.Anything, userID, mock.Anything, mock.Anything).Return([]DatabaseUserBoard{}, nil).Maybe()

	_, err := service.ListUserBoards(context.Background(), userID, PageRequest{Limit: DefaultUserBoardsLimit})

	assert.ErrorIs(t, err, ErrUserNotFound)
}

// Boards

func boardRow(name *string, owner *DatabaseUser) DatabaseBoard {
	board := DatabaseBoard{
		ID:               uuid.New(),
		Name:             name,
		CreatedAt:        time.Date(2025, 5, 6, 7, 8, 9, 0, time.UTC),
		LastModifiedAt:   time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC),
		AccessPolicy:     boards.ByPassphrase,
		ParticipantCount: 7,
	}
	if owner != nil {
		board.OwnerID = &owner.ID
		board.OwnerName = &owner.Name
		board.OwnerAccountType = &owner.AccountType
	}
	return board
}

func TestService_FindBoardReturnsItsSummaryWithoutAudit(t *testing.T) {
	service, db, _ := newTestService(t) // the writer has no expectations: board lookups are not audited
	owner := someUser("Ada", common.GitHub)
	board := boardRow(ptr("Retro 42"), &owner)
	db.EXPECT().GetBoard(mock.Anything, board.ID).Return(board, nil)

	matches, err := service.FindBoard(context.Background(), board.ID)

	require.NoError(t, err)
	require.Len(t, matches.Boards, 1)
	assert.Equal(t, BoardSummary{
		ID:               board.ID,
		Name:             ptr("Retro 42"),
		CreatedAt:        board.CreatedAt,
		LastModifiedAt:   board.LastModifiedAt,
		AccessPolicy:     boards.ByPassphrase,
		ParticipantCount: 7,
		Owner:            &UserRef{ID: owner.ID, Name: "Ada", AccountType: common.GitHub},
	}, matches.Boards[0])
}

func TestService_FindUnknownBoardFindsNothing(t *testing.T) {
	service, db, _ := newTestService(t)
	id := uuid.New()
	db.EXPECT().GetBoard(mock.Anything, id).Return(DatabaseBoard{}, sql.ErrNoRows)

	matches, err := service.FindBoard(context.Background(), id)

	require.NoError(t, err)
	assert.NotNil(t, matches.Boards)
	assert.Empty(t, matches.Boards)
}

func TestService_FindBoardFailureOfTheDatabaseIsAnError(t *testing.T) {
	service, db, _ := newTestService(t)
	id := uuid.New()
	db.EXPECT().GetBoard(mock.Anything, id).Return(DatabaseBoard{}, errDatabaseDown)

	_, err := service.FindBoard(context.Background(), id)

	assert.Error(t, err)
}

func TestService_ListOrphanedBoardsHaveNoOwnerAndContinueAfterTheLastBoard(t *testing.T) {
	service, db, _ := newTestService(t)
	rows := []DatabaseBoard{boardRow(ptr("A"), nil), boardRow(nil, nil), boardRow(ptr("C"), nil)}
	rows[1].LastModifiedAt = rows[0].LastModifiedAt.Add(-time.Hour)
	db.EXPECT().ListOrphanedBoards(mock.Anything, (*Keyset)(nil), 3).Return(rows, nil)

	page, err := service.ListOrphanedBoards(context.Background(), PageRequest{Limit: 2})

	require.NoError(t, err)
	require.Len(t, page.Boards, 2)
	assert.Nil(t, page.Boards[0].Owner)
	assert.Nil(t, page.Boards[1].Name, "a board without name has no name")
	require.NotNil(t, page.NextCursor)
	position, err := DecodeCursor(*page.NextCursor)
	require.NoError(t, err)
	assert.Equal(t, rows[1].ID, position.ID)
	assert.True(t, rows[1].LastModifiedAt.Equal(position.At))
}

func TestService_ListOrphanedBoardsWithoutAnyIsAnEmptyLastPage(t *testing.T) {
	service, db, _ := newTestService(t)
	db.EXPECT().ListOrphanedBoards(mock.Anything, (*Keyset)(nil), DefaultOrphanedBoardsLimit+1).Return(nil, nil)

	page, err := service.ListOrphanedBoards(context.Background(), PageRequest{Limit: DefaultOrphanedBoardsLimit})

	require.NoError(t, err)
	assert.NotNil(t, page.Boards)
	assert.Empty(t, page.Boards)
	assert.Nil(t, page.NextCursor)
}

func TestService_GetBoardAddsTheCounts(t *testing.T) {
	service, db, _ := newTestService(t)
	board := boardRow(nil, nil)
	db.EXPECT().GetBoard(mock.Anything, board.ID).Return(board, nil)
	db.EXPECT().GetBoardCounts(mock.Anything, board.ID).Return(BoardCounts{Columns: 3, Notes: 41, Votings: 2}, nil)

	detail, err := service.GetBoard(context.Background(), board.ID)

	require.NoError(t, err)
	assert.Equal(t, board.ID, detail.ID)
	assert.Nil(t, detail.Name)
	assert.Nil(t, detail.Owner, "orphaned board")
	assert.Equal(t, boards.ByPassphrase, detail.AccessPolicy)
	assert.Equal(t, 7, detail.ParticipantCount)
	assert.Equal(t, BoardCounts{Columns: 3, Notes: 41, Votings: 2}, detail.Counts)
}

func TestService_GetUnknownBoardIsNotFound(t *testing.T) {
	service, db, _ := newTestService(t)
	id := uuid.New()
	db.EXPECT().GetBoard(mock.Anything, id).Return(DatabaseBoard{}, sql.ErrNoRows)

	_, err := service.GetBoard(context.Background(), id)

	assert.ErrorIs(t, err, ErrBoardNotFound)
}

// Participants

func TestService_ListParticipantsShowsBannedParticipantsAndContinuesAfterTheLastOne(t *testing.T) {
	service, db, _ := newTestService(t)
	boardID := uuid.New()
	joined := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	rows := []DatabaseParticipant{
		{UserID: uuid.New(), Name: "Owner", Role: role.OwnerRole, AccountType: common.Google, JoinedAt: joined},
		{UserID: uuid.New(), Name: "Banned", Role: role.ModeratorRole, AccountType: common.Anonymous, Banned: true, JoinedAt: joined.Add(time.Minute)},
		{UserID: uuid.New(), Name: "Later", Role: role.ParticipantRole, AccountType: common.GitHub, JoinedAt: joined},
	}
	db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID}, nil).Maybe()
	db.EXPECT().ListParticipants(mock.Anything, boardID, (*Keyset)(nil), 3).Return(rows, nil)

	page, err := service.ListParticipants(context.Background(), boardID, PageRequest{Limit: 2})

	require.NoError(t, err)
	assert.Equal(t, []Participant{
		{ID: rows[0].UserID, Name: "Owner", Role: role.OwnerRole, AccountType: common.Google, JoinedAt: joined},
		{ID: rows[1].UserID, Name: "Banned", Role: role.ModeratorRole, AccountType: common.Anonymous, Banned: true, JoinedAt: joined.Add(time.Minute)},
	}, page.Participants)
	require.NotNil(t, page.NextCursor)
	position, err := DecodeCursor(*page.NextCursor)
	require.NoError(t, err)
	assert.Equal(t, 1, position.Rank, "moderators come after owners")
	assert.True(t, rows[1].JoinedAt.Equal(position.At))
	assert.Equal(t, rows[1].UserID, position.ID)
}

func TestService_ListParticipantsRanksRolesForTheCursor(t *testing.T) {
	tests := map[role.Role]int{role.OwnerRole: 0, role.ModeratorRole: 1, role.ParticipantRole: 2}
	for participantRole, rank := range tests {
		t.Run(string(participantRole), func(t *testing.T) {
			service, db, _ := newTestService(t)
			boardID := uuid.New()
			rows := []DatabaseParticipant{
				{UserID: uuid.New(), Name: "A", Role: participantRole, AccountType: common.Google, JoinedAt: time.Now().UTC()},
				{UserID: uuid.New(), Name: "B", Role: role.ParticipantRole, AccountType: common.Google, JoinedAt: time.Now().UTC()},
			}
			db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID}, nil).Maybe()
			db.EXPECT().ListParticipants(mock.Anything, boardID, (*Keyset)(nil), 2).Return(rows, nil)

			page, err := service.ListParticipants(context.Background(), boardID, PageRequest{Limit: 1})

			require.NoError(t, err)
			require.NotNil(t, page.NextCursor)
			position, err := DecodeCursor(*page.NextCursor)
			require.NoError(t, err)
			assert.Equal(t, rank, position.Rank)
		})
	}
}

func TestService_ListParticipantsOfUnknownBoardIsNotFound(t *testing.T) {
	service, db, _ := newTestService(t)
	boardID := uuid.New()
	db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{}, sql.ErrNoRows)
	db.EXPECT().ListParticipants(mock.Anything, boardID, mock.Anything, mock.Anything).Return([]DatabaseParticipant{}, nil).Maybe()

	_, err := service.ListParticipants(context.Background(), boardID, PageRequest{Limit: DefaultParticipantsLimit})

	assert.ErrorIs(t, err, ErrBoardNotFound)
}

func TestService_ListParticipantsOfBoardWithoutParticipantsIsAnEmptyLastPage(t *testing.T) {
	service, db, _ := newTestService(t)
	boardID := uuid.New()
	db.EXPECT().GetBoard(mock.Anything, boardID).Return(DatabaseBoard{ID: boardID}, nil).Maybe()
	db.EXPECT().ListParticipants(mock.Anything, boardID, (*Keyset)(nil), DefaultParticipantsLimit+1).Return(nil, nil)

	page, err := service.ListParticipants(context.Background(), boardID, PageRequest{Limit: DefaultParticipantsLimit})

	require.NoError(t, err)
	assert.NotNil(t, page.Participants)
	assert.Empty(t, page.Participants)
	assert.Nil(t, page.NextCursor)
}
