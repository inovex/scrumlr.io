package users

import (
	"context"
	"errors"

	"uuid"

	"scrumlr.io/server/common"
)

var (
	// ErrSelfDemotion is returned when admins try to remove their own admin role.
	ErrSelfDemotion = errors.New("instance admins cannot remove their own admin role")
	// ErrLastInstanceAdmin is returned when removing the admin role would leave the instance without any admin.
	ErrLastInstanceAdmin = errors.New("the last instance admin cannot be removed")
	// ErrNotInstanceAdmin is returned when the admin role should be removed from a user who is no instance admin.
	ErrNotInstanceAdmin = errors.New("the user is not an instance admin")
)

// errNotImplemented marks behavior that is not implemented yet.
var errNotImplemented = errors.New("not implemented")

// InstanceAdminService manages the instance admins. It is used by the admin area and the admin command line.
type InstanceAdminService interface {
	// ListAdmins returns all non-anonymous users with the admin instance role.
	ListAdmins(ctx context.Context) ([]*User, error)
	// GetUserPreview returns what an admin needs to know about a user before granting the admin role.
	GetUserPreview(ctx context.Context, userID uuid.UUID) (*AdminUserPreview, error)
	// GrantInstanceAdmin makes an existing, non-anonymous user an instance admin. granted is false if the user
	// already was an admin; nothing is changed then.
	GrantInstanceAdmin(ctx context.Context, userID uuid.UUID) (user *User, granted bool, err error)
	// RevokeInstanceAdmin removes the admin role from an admin, but never from the last admin of the instance.
	RevokeInstanceAdmin(ctx context.Context, userID uuid.UUID) (*User, error)
}

// NewInstanceAdminService creates the service that manages the instance admins.
func NewInstanceAdminService(db UserDatabase) InstanceAdminService {
	service := new(Service)
	service.database = db
	return service
}

// InstanceAdmin is an entry of GET /admin/admins and the response of POST /admin/admins.
type InstanceAdmin struct {
	ID          uuid.UUID          `json:"id"`
	Name        string             `json:"name"`
	AccountType common.AccountType `json:"accountType"`
	Avatar      *common.Avatar     `json:"avatar,omitempty"`
	// Current marks the admin who sent the request.
	Current bool `json:"current"`
}

// InstanceAdminList is the response of GET /admin/admins.
type InstanceAdminList struct {
	Admins []InstanceAdmin `json:"admins"`
}

// AdminUserPreview is the response of GET /admin/users/{id}.
type AdminUserPreview struct {
	ID           uuid.UUID          `json:"id"`
	Name         string             `json:"name"`
	AccountType  common.AccountType `json:"accountType"`
	InstanceRole InstanceRole       `json:"instanceRole"`
	// BoardCount is the number of boards the user has a session on.
	BoardCount int `json:"boardCount"`
}

func (service *Service) GetUserPreview(_ context.Context, _ uuid.UUID) (*AdminUserPreview, error) {
	return nil, errNotImplemented
}

func (service *Service) GrantInstanceAdmin(_ context.Context, _ uuid.UUID) (*User, bool, error) {
	return nil, false, errNotImplemented
}

func (service *Service) RevokeInstanceAdmin(_ context.Context, _ uuid.UUID) (*User, error) {
	return nil, errNotImplemented
}
