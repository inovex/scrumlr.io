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

// newInstanceRoleService builds a user service whose only collaborator is the store mock.
// Any unexpected store call fails the test.
func newInstanceRoleService(t *testing.T) (UserService, *MockUserDatabase) {
	t.Helper()
	db := NewMockUserDatabase(t)
	return NewUserService(db, nil, nil, nil), db
}

func requireUserErrorCategory(t *testing.T, err error, category UserErrorCategory) {
	t.Helper()
	require.Error(t, err)
	var userErr UserError
	require.ErrorAs(t, err, &userErr)
	assert.Equal(t, category, userErr.Category)
}

func TestGetUser_ExposesInstanceRoleFromStore(t *testing.T) {
	service, db := newInstanceRoleService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, AccountType: common.TypeOIDC, InstanceRole: InstanceRoleAdmin}, nil)

	user, err := service.Get(t.Context(), id)

	require.NoError(t, err)
	assert.Equal(t, InstanceRoleAdmin, user.InstanceRole)
}

func TestSetInstanceRole_GrantsAdminToRegisteredUser(t *testing.T) {
	service, db := newInstanceRoleService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleUser}, nil)
	db.EXPECT().SetInstanceRole(mock.Anything, id, InstanceRoleAdmin).
		Return(DatabaseUser{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleAdmin}, nil)

	user, err := service.SetInstanceRole(t.Context(), id, InstanceRoleAdmin)

	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, id, user.ID)
	assert.Equal(t, InstanceRoleAdmin, user.InstanceRole)
}

func TestSetInstanceRole_RevokesAdminToUser(t *testing.T) {
	service, db := newInstanceRoleService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, AccountType: common.Google, InstanceRole: InstanceRoleAdmin}, nil)
	db.EXPECT().SetInstanceRole(mock.Anything, id, InstanceRoleUser).
		Return(DatabaseUser{ID: id, AccountType: common.Google, InstanceRole: InstanceRoleUser}, nil)

	user, err := service.SetInstanceRole(t.Context(), id, InstanceRoleUser)

	require.NoError(t, err)
	assert.Equal(t, InstanceRoleUser, user.InstanceRole)
}

func TestSetInstanceRole_AnonymousUserCannotBecomeAdmin(t *testing.T) {
	service, db := newInstanceRoleService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, AccountType: common.Anonymous, InstanceRole: InstanceRoleUser}, nil)
	// no SetInstanceRole expectation: the role must never be written

	user, err := service.SetInstanceRole(t.Context(), id, InstanceRoleAdmin)

	assert.Nil(t, user)
	assert.ErrorIs(t, err, ErrAnonymousInstanceAdmin)
	requireUserErrorCategory(t, err, BadRequest)
}

func TestSetInstanceRole_AnonymousUserCanBeResetToUser(t *testing.T) {
	service, db := newInstanceRoleService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, AccountType: common.Anonymous, InstanceRole: InstanceRoleAdmin}, nil)
	db.EXPECT().SetInstanceRole(mock.Anything, id, InstanceRoleUser).
		Return(DatabaseUser{ID: id, AccountType: common.Anonymous, InstanceRole: InstanceRoleUser}, nil)

	user, err := service.SetInstanceRole(t.Context(), id, InstanceRoleUser)

	require.NoError(t, err)
	assert.Equal(t, InstanceRoleUser, user.InstanceRole)
}

func TestSetInstanceRole_UnknownUserIsNotFound(t *testing.T) {
	for _, role := range []InstanceRole{InstanceRoleAdmin, InstanceRoleUser} {
		t.Run(string(role), func(t *testing.T) {
			service, db := newInstanceRoleService(t)
			id := uuid.New()
			db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, sql.ErrNoRows)

			user, err := service.SetInstanceRole(t.Context(), id, role)

			assert.Nil(t, user)
			requireUserErrorCategory(t, err, NotFound)
		})
	}
}

func TestSetInstanceRole_UserVanishingBeforeWriteIsNotFound(t *testing.T) {
	service, db := newInstanceRoleService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).
		Return(DatabaseUser{ID: id, AccountType: common.GitHub, InstanceRole: InstanceRoleUser}, nil)
	db.EXPECT().SetInstanceRole(mock.Anything, id, InstanceRoleAdmin).Return(DatabaseUser{}, sql.ErrNoRows)

	user, err := service.SetInstanceRole(t.Context(), id, InstanceRoleAdmin)

	assert.Nil(t, user)
	requireUserErrorCategory(t, err, NotFound)
}

func TestSetInstanceRole_UnsupportedRoleIsRejectedWithoutStoreAccess(t *testing.T) {
	for _, role := range []InstanceRole{"", "SUPERUSER", "admin"} {
		t.Run(string(role), func(t *testing.T) {
			service, _ := newInstanceRoleService(t)

			user, err := service.SetInstanceRole(t.Context(), uuid.New(), role)

			assert.Nil(t, user)
			requireUserErrorCategory(t, err, BadRequest)
		})
	}
}

func TestSetInstanceRole_StoreFailuresAreInternal(t *testing.T) {
	storeErr := errors.New("connection reset")

	t.Run("lookup fails", func(t *testing.T) {
		service, db := newInstanceRoleService(t)
		id := uuid.New()
		db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, storeErr)

		user, err := service.SetInstanceRole(t.Context(), id, InstanceRoleAdmin)

		assert.Nil(t, user)
		requireUserErrorCategory(t, err, Internal)
	})

	t.Run("write fails", func(t *testing.T) {
		service, db := newInstanceRoleService(t)
		id := uuid.New()
		db.EXPECT().GetUser(mock.Anything, id).
			Return(DatabaseUser{ID: id, AccountType: common.TypeOIDC, InstanceRole: InstanceRoleUser}, nil)
		db.EXPECT().SetInstanceRole(mock.Anything, id, InstanceRoleAdmin).Return(DatabaseUser{}, storeErr)

		user, err := service.SetInstanceRole(t.Context(), id, InstanceRoleAdmin)

		assert.Nil(t, user)
		requireUserErrorCategory(t, err, Internal)
	})
}

func TestListAdmins_ReturnsAdminsOnly(t *testing.T) {
	service, db := newInstanceRoleService(t)
	ada := DatabaseUser{ID: uuid.New(), Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: InstanceRoleAdmin}
	grace := DatabaseUser{ID: uuid.New(), Name: "Grace", AccountType: common.Google, InstanceRole: InstanceRoleAdmin}
	db.EXPECT().GetUsersByInstanceRole(mock.Anything, InstanceRoleAdmin).Return([]DatabaseUser{ada, grace}, nil)

	admins, err := service.ListAdmins(t.Context())

	require.NoError(t, err)
	require.Len(t, admins, 2)
	assert.Equal(t, ada.ID, admins[0].ID)
	assert.Equal(t, grace.ID, admins[1].ID)
	for _, admin := range admins {
		assert.Equal(t, InstanceRoleAdmin, admin.InstanceRole)
	}
}

func TestListAdmins_NeverListsAnonymousUsers(t *testing.T) {
	service, db := newInstanceRoleService(t)
	registered := DatabaseUser{ID: uuid.New(), AccountType: common.TypeOIDC, InstanceRole: InstanceRoleAdmin}
	tampered := DatabaseUser{ID: uuid.New(), AccountType: common.Anonymous, InstanceRole: InstanceRoleAdmin}
	db.EXPECT().GetUsersByInstanceRole(mock.Anything, InstanceRoleAdmin).Return([]DatabaseUser{registered, tampered}, nil)

	admins, err := service.ListAdmins(t.Context())

	require.NoError(t, err)
	require.Len(t, admins, 1)
	assert.Equal(t, registered.ID, admins[0].ID)
}

func TestListAdmins_NoAdminsIsEmptyNotError(t *testing.T) {
	service, db := newInstanceRoleService(t)
	db.EXPECT().GetUsersByInstanceRole(mock.Anything, InstanceRoleAdmin).Return(nil, nil)

	admins, err := service.ListAdmins(t.Context())

	require.NoError(t, err)
	assert.Empty(t, admins)
}

func TestListAdmins_StoreFailureIsInternal(t *testing.T) {
	service, db := newInstanceRoleService(t)
	db.EXPECT().GetUsersByInstanceRole(mock.Anything, InstanceRoleAdmin).Return(nil, errors.New("timeout"))

	admins, err := service.ListAdmins(t.Context())

	assert.Nil(t, admins)
	requireUserErrorCategory(t, err, Internal)
}

func TestIsInstanceAdmin(t *testing.T) {
	tests := []struct {
		name        string
		accountType common.AccountType
		role        InstanceRole
		want        bool
	}{
		{"registered admin is admin", common.TypeOIDC, InstanceRoleAdmin, true},
		{"registered user is not admin", common.TypeOIDC, InstanceRoleUser, false},
		{"anonymous user with tampered admin role is not admin", common.Anonymous, InstanceRoleAdmin, false},
		{"anonymous user is not admin", common.Anonymous, InstanceRoleUser, false},
		{"unknown role value is not admin", common.Google, InstanceRole("ROOT"), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service, db := newInstanceRoleService(t)
			id := uuid.New()
			db.EXPECT().GetUser(mock.Anything, id).
				Return(DatabaseUser{ID: id, AccountType: tt.accountType, InstanceRole: tt.role}, nil)

			isAdmin, err := service.IsInstanceAdmin(t.Context(), id)

			require.NoError(t, err)
			assert.Equal(t, tt.want, isAdmin)
		})
	}
}

func TestIsInstanceAdmin_UnknownUserIsNotFoundAndNotAdmin(t *testing.T) {
	service, db := newInstanceRoleService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, sql.ErrNoRows)

	isAdmin, err := service.IsInstanceAdmin(t.Context(), id)

	assert.False(t, isAdmin)
	requireUserErrorCategory(t, err, NotFound)
}

func TestIsInstanceAdmin_StoreFailureIsInternalAndNotAdmin(t *testing.T) {
	service, db := newInstanceRoleService(t)
	id := uuid.New()
	db.EXPECT().GetUser(mock.Anything, id).Return(DatabaseUser{}, errors.New("timeout"))

	isAdmin, err := service.IsInstanceAdmin(t.Context(), id)

	assert.False(t, isAdmin)
	requireUserErrorCategory(t, err, Internal)
}
