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

// newInstanceAdminService builds the instance admin service on a store mock. Any unexpected store call fails the test.
func newInstanceAdminService(t *testing.T) (InstanceAdminService, *MockUserDatabase) {
	t.Helper()
	db := NewMockUserDatabase(t)
	return NewInstanceAdminService(db), db
}

func TestGetUserPreview_ShowsUserWithBoardCount(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.GitHub, InstanceRole: InstanceRoleUser}, nil)
	db.EXPECT().CountBoardSessions(mock.Anything, id).Return(7, nil)

	preview, err := service.GetUserPreview(t.Context(), id)

	require.NoError(t, err)
	assert.Equal(t, &AdminUserPreview{ID: id, Name: "Ada", AccountType: common.GitHub, InstanceRole: InstanceRoleUser, BoardCount: 7}, preview)
}

func TestGetUserPreview_ShowsAdminRole(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, nil)
	db.EXPECT().CountBoardSessions(mock.Anything, id).Return(0, nil)

	preview, err := service.GetUserPreview(t.Context(), id)

	require.NoError(t, err)
	assert.Equal(t, InstanceRoleAdmin, preview.InstanceRole)
	assert.Equal(t, 0, preview.BoardCount)
}

func TestGetUserPreview_AnonymousUserIsNeverShownAsAdmin(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	// a stale admin role on an anonymous account does not count (single admin rule)
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Guest", AccountType: common.Anonymous, InstanceRole: InstanceRoleAdmin}, nil)
	db.EXPECT().CountBoardSessions(mock.Anything, id).Return(2, nil)

	preview, err := service.GetUserPreview(t.Context(), id)

	require.NoError(t, err)
	assert.Equal(t, common.Anonymous, preview.AccountType)
	assert.Equal(t, InstanceRoleUser, preview.InstanceRole)
}

func TestGetUserPreview_UnknownUserIsNotFound(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, sql.ErrNoRows)

	preview, err := service.GetUserPreview(t.Context(), id)

	assert.Nil(t, preview)
	requireUserErrorCategory(t, err, NotFound)
}

func TestGetUserPreview_StoreFailuresAreInternal(t *testing.T) {
	t.Run("user lookup", func(t *testing.T) {
		service, db := newInstanceAdminService(t)
		id := uuid.New()
		db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, errors.New("connection lost"))

		preview, err := service.GetUserPreview(t.Context(), id)

		assert.Nil(t, preview)
		requireUserErrorCategory(t, err, Internal)
	})
	t.Run("board count", func(t *testing.T) {
		service, db := newInstanceAdminService(t)
		id := uuid.New()
		db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.Google}, nil)
		db.EXPECT().CountBoardSessions(mock.Anything, id).Return(0, errors.New("connection lost"))

		preview, err := service.GetUserPreview(t.Context(), id)

		assert.Nil(t, preview)
		requireUserErrorCategory(t, err, Internal)
	})
}

func TestGrantInstanceAdmin_RegisteredUserBecomesAdmin(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleUser}, nil)
	db.EXPECT().SetInstanceRole(mock.Anything, id, InstanceRoleAdmin).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleAdmin}, nil)

	user, granted, err := service.GrantInstanceAdmin(t.Context(), id)

	require.NoError(t, err)
	assert.True(t, granted)
	require.NotNil(t, user)
	assert.Equal(t, id, user.ID)
	assert.Equal(t, InstanceRoleAdmin, user.InstanceRole)
}

func TestGrantInstanceAdmin_ExistingAdminIsKeptWithoutWrite(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, nil)
	// no SetInstanceRole expectation: granting twice changes nothing

	user, granted, err := service.GrantInstanceAdmin(t.Context(), id)

	require.NoError(t, err)
	assert.False(t, granted)
	require.NotNil(t, user)
	assert.Equal(t, id, user.ID)
	assert.Equal(t, InstanceRoleAdmin, user.InstanceRole)
}

func TestGrantInstanceAdmin_AnonymousUserIsRejected(t *testing.T) {
	for _, role := range []InstanceRole{InstanceRoleUser, InstanceRoleAdmin} {
		t.Run("stored role "+string(role), func(t *testing.T) {
			service, db := newInstanceAdminService(t)
			id := uuid.New()
			db.EXPECT().GetUser(mock.Anything, id).
				Return(DatabaseUser{ID: id, Name: "Guest", AccountType: common.Anonymous, InstanceRole: role}, nil)
			// no SetInstanceRole expectation: the role must never be written

			user, granted, err := service.GrantInstanceAdmin(t.Context(), id)

			assert.Nil(t, user)
			assert.False(t, granted)
			assert.ErrorIs(t, err, ErrAnonymousInstanceAdmin)
		})
	}
}

func TestGrantInstanceAdmin_UnknownUserIsNotFound(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, sql.ErrNoRows)

	user, granted, err := service.GrantInstanceAdmin(t.Context(), id)

	assert.Nil(t, user)
	assert.False(t, granted)
	requireUserErrorCategory(t, err, NotFound)
}

func TestGrantInstanceAdmin_UserVanishingBeforeWriteIsNotFound(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, AccountType: common.Google, InstanceRole: InstanceRoleUser}, nil)
	db.EXPECT().SetInstanceRole(mock.Anything, id, InstanceRoleAdmin).Return(DatabaseUser{}, sql.ErrNoRows)

	user, granted, err := service.GrantInstanceAdmin(t.Context(), id)

	assert.Nil(t, user)
	assert.False(t, granted)
	requireUserErrorCategory(t, err, NotFound)
}

func TestGrantInstanceAdmin_StoreFailuresAreInternal(t *testing.T) {
	t.Run("user lookup", func(t *testing.T) {
		service, db := newInstanceAdminService(t)
		id := uuid.New()
		db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, errors.New("connection lost"))

		user, granted, err := service.GrantInstanceAdmin(t.Context(), id)

		assert.Nil(t, user)
		assert.False(t, granted)
		requireUserErrorCategory(t, err, Internal)
	})
	t.Run("role write", func(t *testing.T) {
		service, db := newInstanceAdminService(t)
		id := uuid.New()
		db.EXPECT().GetUser(mock.Anything, id).
			Return(DatabaseUser{ID: id, AccountType: common.Google, InstanceRole: InstanceRoleUser}, nil)
		db.EXPECT().SetInstanceRole(mock.Anything, id, InstanceRoleAdmin).Return(DatabaseUser{}, errors.New("connection lost"))

		user, granted, err := service.GrantInstanceAdmin(t.Context(), id)

		assert.Nil(t, user)
		assert.False(t, granted)
		requireUserErrorCategory(t, err, Internal)
	})
}

func TestRevokeInstanceAdmin_AdminBecomesUser(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, nil)
	// the store removes the role only if another admin remains, in one atomic step
	db.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.Google, InstanceRole: InstanceRoleUser}, nil)

	user, err := service.RevokeInstanceAdmin(t.Context(), id)

	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, id, user.ID)
	assert.Equal(t, InstanceRoleUser, user.InstanceRole)
}

func TestRevokeInstanceAdmin_LastAdminIsKept(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, nil)
	db.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(DatabaseUser{}, ErrLastInstanceAdmin)

	user, err := service.RevokeInstanceAdmin(t.Context(), id)

	assert.Nil(t, user)
	assert.ErrorIs(t, err, ErrLastInstanceAdmin)
}

func TestRevokeInstanceAdmin_UserWithoutAdminRoleIsRejectedWithoutWrite(t *testing.T) {
	tests := []struct {
		name string
		user DatabaseUser
	}{
		{name: "registered user", user: DatabaseUser{Name: "Bob", AccountType: common.Google, InstanceRole: InstanceRoleUser}},
		// a stale admin role on an anonymous account does not make it an admin
		{name: "anonymous user with stored admin role", user: DatabaseUser{Name: "Guest", AccountType: common.Anonymous, InstanceRole: InstanceRoleAdmin}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service, db := newInstanceAdminService(t)
			id := uuid.New()
			tt.user.ID = id
			db.EXPECT().GetUser(mock.Anything, id).Return(tt.user, nil)
			// no RevokeInstanceAdmin expectation: nothing must be written

			user, err := service.RevokeInstanceAdmin(t.Context(), id)

			assert.Nil(t, user)
			assert.ErrorIs(t, err, ErrNotInstanceAdmin)
		})
	}
}

func TestRevokeInstanceAdmin_RoleRemovedConcurrentlyIsNotAnAdmin(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, nil)
	// the store finds no admin to update: another request removed the role in between
	db.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(DatabaseUser{}, sql.ErrNoRows)

	user, err := service.RevokeInstanceAdmin(t.Context(), id)

	assert.Nil(t, user)
	assert.ErrorIs(t, err, ErrNotInstanceAdmin)
}

func TestRevokeInstanceAdmin_UnknownUserIsNotFound(t *testing.T) {
	service, db := newInstanceAdminService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, sql.ErrNoRows)

	user, err := service.RevokeInstanceAdmin(t.Context(), id)

	assert.Nil(t, user)
	requireUserErrorCategory(t, err, NotFound)
}

func TestRevokeInstanceAdmin_StoreFailuresAreInternal(t *testing.T) {
	t.Run("user lookup", func(t *testing.T) {
		service, db := newInstanceAdminService(t)
		id := uuid.New()
		db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, errors.New("connection lost"))

		user, err := service.RevokeInstanceAdmin(t.Context(), id)

		assert.Nil(t, user)
		requireUserErrorCategory(t, err, Internal)
	})
	t.Run("role write", func(t *testing.T) {
		service, db := newInstanceAdminService(t)
		id := uuid.New()
		db.EXPECT().GetUser(mock.Anything, id).
			Return(DatabaseUser{ID: id, AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, nil)
		db.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(DatabaseUser{}, errors.New("connection lost"))

		user, err := service.RevokeInstanceAdmin(t.Context(), id)

		assert.Nil(t, user)
		requireUserErrorCategory(t, err, Internal)
		assert.NotErrorIs(t, err, ErrLastInstanceAdmin)
		assert.NotErrorIs(t, err, ErrNotInstanceAdmin)
	})
}
