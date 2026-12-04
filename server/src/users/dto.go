package users

import (
	"net/http"

	"uuid"

	"scrumlr.io/server/common"
)

// User is the response for all user requests.
type User struct {
	// The id of the user
	ID uuid.UUID `json:"id"`

	// The user's display name
	Name string `json:"name"`

	// The user's avatar configuration
	Avatar *common.Avatar `json:"avatar,omitempty"`

	// The user's account type configuration
	AccountType common.AccountType `json:"accountType"`

	// The user's instance role. Never serialized here, only the current user sees it (see CurrentUser).
	InstanceRole InstanceRole `json:"-"`
}

// CurrentUser is the response for the logged in user. Unlike User it includes the instance role,
// which nobody but the user themselves may see.
type CurrentUser struct {
	User
	InstanceRole InstanceRole `json:"instanceRole"`
}

// NewCurrentUser builds the response for the logged in user.
func NewCurrentUser(user *User) *CurrentUser {
	return &CurrentUser{User: *user, InstanceRole: user.InstanceRole}
}

func (*CurrentUser) Render(_ http.ResponseWriter, _ *http.Request) error {
	return nil
}

type UserUpdateRequest struct {
	ID     uuid.UUID      `json:"-"`
	Name   string         `json:"name"`
	Avatar *common.Avatar `json:"avatar,omitempty"`
}

func (u *User) From(user DatabaseUser) *User {
	u.ID = user.ID
	u.Name = user.Name
	u.Avatar = user.Avatar
	u.AccountType = user.AccountType
	u.InstanceRole = user.InstanceRole
	return u
}

func UserSlice(users []DatabaseUser) []*User {
	if users == nil {
		return nil
	}

	list := make([]*User, len(users))
	for index, user := range users {
		list[index] = new(User).From(user)
	}
	return list
}

func (*User) Render(_ http.ResponseWriter, _ *http.Request) error {
	return nil
}
