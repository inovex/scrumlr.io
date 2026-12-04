package users

import "errors"

// InstanceRole is the instance-wide role of a user. It is independent of any board role.
type InstanceRole string

const (
	InstanceRoleUser  InstanceRole = "USER"
	InstanceRoleAdmin InstanceRole = "ADMIN"
)

// ErrAnonymousInstanceAdmin is returned when an anonymous user should become an instance admin.
var ErrAnonymousInstanceAdmin = errors.New("anonymous users cannot be instance admins")

// IsValid reports whether the role is one of the supported instance roles.
func (r InstanceRole) IsValid() bool {
	return r == InstanceRoleUser || r == InstanceRoleAdmin
}
