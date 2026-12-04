package users

import (
	"database/sql"
	"errors"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"scrumlr.io/server/common"
)

func TestDeploymentOIDCProviderID_IsTheFixedMigrationValue(t *testing.T) {
	assert.Equal(t, "00000000-0000-0000-0000-00000000001d", DeploymentOIDCProviderID.String())
}

func TestCreate_DeploymentOIDCUserIsStoredWithTheFixedProviderID(t *testing.T) {
	service, db := newInstanceRoleService(t)
	userID := uuid.New()
	db.EXPECT().CreateOIDCUser(mock.Anything, DeploymentOIDCProviderID, "subject-1", "Stan", "").
		Return(DatabaseUser{ID: userID, Name: "Stan", AccountType: common.TypeOIDC}, nil)

	user, err := service.Create(t.Context(), "subject-1", "Stan", "", common.TypeOIDC)

	require.NoError(t, err)
	assert.Equal(t, userID, user.ID)
}

func TestCreateOIDCUser_SameSubjectAtTwoProvidersResultsInTwoUsers(t *testing.T) {
	service, db := newInstanceRoleService(t)
	providerA := uuid.New()
	providerB := uuid.New()
	userAtA := uuid.New()
	userAtB := uuid.New()
	db.EXPECT().CreateOIDCUser(mock.Anything, providerA, "same-subject", "Stan", "").
		Return(DatabaseUser{ID: userAtA, Name: "Stan", AccountType: common.TypeOIDC}, nil).Once()
	db.EXPECT().CreateOIDCUser(mock.Anything, providerB, "same-subject", "Stan", "").
		Return(DatabaseUser{ID: userAtB, Name: "Stan", AccountType: common.TypeOIDC}, nil).Once()

	first, err := service.CreateOIDCUser(t.Context(), providerA, "same-subject", "Stan", "")
	require.NoError(t, err)
	second, err := service.CreateOIDCUser(t.Context(), providerB, "same-subject", "Stan", "")
	require.NoError(t, err)

	assert.Equal(t, userAtA, first.ID)
	assert.Equal(t, userAtB, second.ID)
	assert.NotEqual(t, first.ID, second.ID, "a subject of another provider must never sign in as an existing user")
}

func TestCreateOIDCUser_PassesProviderAndUserData(t *testing.T) {
	service, db := newInstanceRoleService(t)
	providerID := uuid.New()
	userID := uuid.New()
	avatar := "https://sso.example.com/avatar.png"
	db.EXPECT().CreateOIDCUser(mock.Anything, providerID, "subject-1", "Stan", avatar).
		Return(DatabaseUser{ID: userID, Name: "Stan", AccountType: common.TypeOIDC}, nil)

	user, err := service.CreateOIDCUser(t.Context(), providerID, "subject-1", "Stan", avatar)

	require.NoError(t, err)
	assert.Equal(t, userID, user.ID)
	assert.Equal(t, "Stan", user.Name)
	assert.Equal(t, common.TypeOIDC, user.AccountType)
}

func TestCreateOIDCUser_WithoutProviderIDIsRejected(t *testing.T) {
	service, _ := newInstanceRoleService(t)

	// the store mock has no expectations: nothing may be stored without a provider
	user, err := service.CreateOIDCUser(t.Context(), uuid.Nil(), "subject-1", "Stan", "")

	assert.Nil(t, user)
	requireUserErrorCategory(t, err, BadRequest)
}

func TestCreateOIDCUser_InvalidNameIsRejectedBeforeStoring(t *testing.T) {
	service, _ := newInstanceRoleService(t)

	for _, name := range []string{"", "   ", "first\nsecond"} {
		user, err := service.CreateOIDCUser(t.Context(), uuid.New(), "subject-1", name, "")

		assert.Nil(t, user, "name %q", name)
		requireUserErrorCategory(t, err, BadRequest)
	}
}

func TestCreateOIDCUser_StoreErrorIsInternal(t *testing.T) {
	service, db := newInstanceRoleService(t)
	providerID := uuid.New()
	db.EXPECT().CreateOIDCUser(mock.Anything, providerID, "subject-1", "Stan", "").
		Return(DatabaseUser{}, errors.New("database error"))

	user, err := service.CreateOIDCUser(t.Context(), providerID, "subject-1", "Stan", "")

	assert.Nil(t, user)
	requireUserErrorCategory(t, err, Internal)
}

func TestGetOIDCProviderID_ReturnsStoredProvider(t *testing.T) {
	service, db := newInstanceRoleService(t)
	userID := uuid.New()
	providerID := uuid.New()
	db.EXPECT().GetOIDCProviderID(mock.Anything, userID).Return(providerID, nil)

	got, err := service.GetOIDCProviderID(t.Context(), userID)

	require.NoError(t, err)
	assert.Equal(t, providerID, got)
}

func TestGetOIDCProviderID_UserWithoutOIDCLoginIsNotFound(t *testing.T) {
	service, db := newInstanceRoleService(t)
	userID := uuid.New()
	db.EXPECT().GetOIDCProviderID(mock.Anything, userID).Return(uuid.Nil(), sql.ErrNoRows)

	_, err := service.GetOIDCProviderID(t.Context(), userID)

	requireUserErrorCategory(t, err, NotFound)
	assert.ErrorIs(t, err, sql.ErrNoRows, "callers must be able to tell a missing OIDC login from other errors")
}
