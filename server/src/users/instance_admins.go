package users

import (
	"context"
	"database/sql"
	"errors"

	"uuid"

	"go.opentelemetry.io/otel/attribute"
	"scrumlr.io/server/common"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
)

var (
	// ErrSelfDemotion is returned when admins try to remove their own admin role.
	ErrSelfDemotion = errors.New("instance admins cannot remove their own admin role")
	// ErrLastInstanceAdmin is returned when removing the admin role would leave the instance without any admin.
	ErrLastInstanceAdmin = errors.New("the last instance admin cannot be removed")
	// ErrNotInstanceAdmin is returned when the admin role should be removed from a user who is no instance admin.
	ErrNotInstanceAdmin = errors.New("the user is not an instance admin")
)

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

// GetUserPreview returns name, account type, effective instance role and the number of boards of a user.
func (service *Service) GetUserPreview(ctx context.Context, userID uuid.UUID) (*AdminUserPreview, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.get_user_preview")
	defer span.End()

	span.SetAttributes(attribute.String("scrumlr.users.service.get_user_preview.id", userID.String()))

	user, err := service.database.GetUser(ctx, userID)
	if err != nil {
		return nil, service.lookupError(span, log, userID, err)
	}

	boardCount, err := service.database.CountBoardSessions(ctx, userID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to count board sessions"))
		log.Errorw("unable to count board sessions", "user", userID, "err", err)
		return nil, CreateUserError(Internal, "failed to count board sessions", err)
	}

	role := InstanceRoleUser
	if isInstanceAdmin(user) {
		role = InstanceRoleAdmin
	}

	return &AdminUserPreview{
		ID:           user.ID,
		Name:         user.Name,
		AccountType:  user.AccountType,
		InstanceRole: role,
		BoardCount:   boardCount,
	}, nil
}

// GrantInstanceAdmin makes an existing, non-anonymous user an instance admin. Granting the role to an admin changes nothing.
func (service *Service) GrantInstanceAdmin(ctx context.Context, userID uuid.UUID) (*User, bool, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.grant_instance_admin")
	defer span.End()

	span.SetAttributes(attribute.String("scrumlr.users.service.grant_instance_admin.id", userID.String()))

	user, err := service.database.GetUser(ctx, userID)
	if err != nil {
		return nil, false, service.lookupError(span, log, userID, err)
	}

	if user.AccountType == common.Anonymous {
		otel.RecordErrorSpan(span, ErrAnonymousInstanceAdmin, new("anonymous user cannot be instance admin"))
		return nil, false, CreateUserError(BadRequest, ErrAnonymousInstanceAdmin.Error(), ErrAnonymousInstanceAdmin)
	}

	if isInstanceAdmin(user) {
		return new(User).From(user), false, nil
	}

	updated, err := service.database.SetInstanceRole(ctx, userID, InstanceRoleAdmin)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			otel.RecordErrorSpan(span, err, new(userNotFoundMessage))
			return nil, false, CreateUserError(NotFound, userNotFoundMessage, err)
		}

		otel.RecordErrorSpan(span, err, new("failed to grant instance admin"))
		log.Errorw("unable to grant instance admin", "user", userID, "err", err)
		return nil, false, CreateUserError(Internal, "failed to grant instance admin", err)
	}

	return new(User).From(updated), true, nil
}

// RevokeInstanceAdmin removes the admin role. The store checks atomically that another admin remains.
func (service *Service) RevokeInstanceAdmin(ctx context.Context, userID uuid.UUID) (*User, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.revoke_instance_admin")
	defer span.End()

	span.SetAttributes(attribute.String("scrumlr.users.service.revoke_instance_admin.id", userID.String()))

	user, err := service.database.GetUser(ctx, userID)
	if err != nil {
		return nil, service.lookupError(span, log, userID, err)
	}

	if !isInstanceAdmin(user) {
		otel.RecordErrorSpan(span, ErrNotInstanceAdmin, new("user is no instance admin"))
		return nil, CreateUserError(BadRequest, ErrNotInstanceAdmin.Error(), ErrNotInstanceAdmin)
	}

	updated, err := service.database.RevokeInstanceAdmin(ctx, userID)
	if err != nil {
		switch {
		case errors.Is(err, ErrLastInstanceAdmin):
			otel.RecordErrorSpan(span, err, new("last instance admin"))
			return nil, CreateUserError(BadRequest, ErrLastInstanceAdmin.Error(), ErrLastInstanceAdmin)
		case errors.Is(err, sql.ErrNoRows):
			// the role was removed by another request in between
			otel.RecordErrorSpan(span, err, new("user is no instance admin"))
			return nil, CreateUserError(BadRequest, ErrNotInstanceAdmin.Error(), ErrNotInstanceAdmin)
		default:
			otel.RecordErrorSpan(span, err, new("failed to revoke instance admin"))
			log.Errorw("unable to revoke instance admin", "user", userID, "err", err)
			return nil, CreateUserError(Internal, "failed to revoke instance admin", err)
		}
	}

	return new(User).From(updated), nil
}
