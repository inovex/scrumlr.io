package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"strings"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/otel"
	"scrumlr.io/server/sessions"

	"uuid"

	"scrumlr.io/server/common"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/realtime"
)

const userNotFoundMessage = "user not found"

// DeploymentOIDCProviderID is the provider id of the OIDC provider configured by the deployment.
var DeploymentOIDCProviderID = uuid.MustParse("00000000-0000-0000-0000-00000000001d")

type UserDatabase interface {
	CreateAnonymousUser(ctx context.Context, name string) (DatabaseUser, error)
	CreateAppleUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error)
	CreateAzureAdUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error)
	CreateGitHubUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error)
	CreateGoogleUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error)
	CreateMicrosoftUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error)
	// CreateOIDCUser creates or updates the user with the subject id at the given OIDC provider.
	// The same subject at two providers belongs to two different users.
	CreateOIDCUser(ctx context.Context, providerID uuid.UUID, id, name, avatarUrl string) (DatabaseUser, error)
	// GetOIDCProviderID returns the id of the OIDC provider the user signs in with (sql.ErrNoRows for non OIDC users).
	GetOIDCProviderID(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	UpdateUser(ctx context.Context, update DatabaseUserUpdate) (DatabaseUser, error)
	DeleteUser(ctx context.Context, id uuid.UUID) error
	GetUser(ctx context.Context, id uuid.UUID) (DatabaseUser, error)
	GetUsersByBoardID(ctx context.Context, boardID uuid.UUID) ([]DatabaseUser, error)
	GetExistingUserIDs(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error)

	IsUserAnonymous(ctx context.Context, id uuid.UUID) (bool, error)
	IsUserAvailableForKeyMigration(ctx context.Context, id uuid.UUID) (bool, error)
	SetKeyMigration(ctx context.Context, id uuid.UUID) (DatabaseUser, error)

	SetInstanceRole(ctx context.Context, id uuid.UUID, role InstanceRole) (DatabaseUser, error)
	GetUsersByInstanceRole(ctx context.Context, role InstanceRole) ([]DatabaseUser, error)
	// RevokeInstanceAdmin sets the role of the admin to USER in one atomic step, unless no other non-anonymous admin
	// would remain (ErrLastInstanceAdmin). sql.ErrNoRows if the user does not exist or is no admin.
	RevokeInstanceAdmin(ctx context.Context, id uuid.UUID) (DatabaseUser, error)
	// CountBoardSessions returns the number of boards the user has a session on.
	CountBoardSessions(ctx context.Context, id uuid.UUID) (int, error)
}

type Service struct {
	database       UserDatabase
	sessionService sessions.SessionService
	realtime       *realtime.Broker
	notesService   notes.NotesService
}

func NewUserService(db UserDatabase, rt *realtime.Broker, sessionService sessions.SessionService, notesService notes.NotesService) UserService {
	service := new(Service)
	service.database = db
	service.realtime = rt
	service.sessionService = sessionService
	service.notesService = notesService

	return service
}

func (service *Service) Create(ctx context.Context, id, name, avatarUrl string, accountType common.AccountType) (*User, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.create")
	defer span.End()

	err := validateUsername(name)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to validate user name"))
		return nil, err
	}

	span.SetAttributes(
		attribute.String("scrumlr.users.service.create.type", string(accountType)),
		attribute.String("scrumlr.users.service.create.name", name),
	)

	var user DatabaseUser
	var specificCounter metric.Int64Counter

	switch accountType {
	case common.Anonymous:
		specificCounter = anonymousUserCreatedCounter
		user, err = service.database.CreateAnonymousUser(ctx, name)
	case common.Apple:
		specificCounter = appleUserCreatedCounter
		user, err = service.database.CreateAppleUser(ctx, id, name, avatarUrl)
	case common.AzureAd:
		specificCounter = azureAdUserCreatedCounter
		user, err = service.database.CreateAzureAdUser(ctx, id, name, avatarUrl)
	case common.GitHub:
		specificCounter = githubUserCreatedCounter
		user, err = service.database.CreateGitHubUser(ctx, id, name, avatarUrl)
	case common.Google:
		specificCounter = googleUserCreatedCounter
		user, err = service.database.CreateGoogleUser(ctx, id, name, avatarUrl)
	case common.Microsoft:
		specificCounter = microsoftUserCreatedCounter
		user, err = service.database.CreateMicrosoftUser(ctx, id, name, avatarUrl)
	case common.TypeOIDC:
		specificCounter = oicdUserCreatedCounter
		user, err = service.database.CreateOIDCUser(ctx, DeploymentOIDCProviderID, id, name, avatarUrl)
	default:
		return nil, CreateUserError(BadRequest, "invalid account type", errors.New("invalid account type"))
	}

	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create user"))
		return nil, CreateUserError(Internal, "failed to create user", err)
	}

	userCreatedCounter.Add(ctx, 1)
	specificCounter.Add(ctx, 1)

	return new(User).From(user), nil
}

// CreateOIDCUser creates or updates the user with the subject id at the given OIDC provider.
func (service *Service) CreateOIDCUser(ctx context.Context, providerID uuid.UUID, id, name, avatarUrl string) (*User, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.create_oidc")
	defer span.End()

	if providerID == uuid.Nil() {
		err := errors.New("missing oidc provider")
		otel.RecordErrorSpan(span, err, new("missing oidc provider"))
		return nil, CreateUserError(BadRequest, "missing oidc provider", err)
	}

	if err := validateUsername(name); err != nil {
		otel.RecordErrorSpan(span, err, new("failed to validate user name"))
		return nil, err
	}

	span.SetAttributes(
		attribute.String("scrumlr.users.service.create.type", string(common.TypeOIDC)),
		attribute.String("scrumlr.users.service.create.provider", providerID.String()),
	)

	user, err := service.database.CreateOIDCUser(ctx, providerID, id, name, avatarUrl)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to create user"))
		return nil, CreateUserError(Internal, "failed to create user", err)
	}

	userCreatedCounter.Add(ctx, 1)
	oicdUserCreatedCounter.Add(ctx, 1)

	return new(User).From(user), nil
}

// GetOIDCProviderID returns the id of the OIDC provider the user signs in with.
func (service *Service) GetOIDCProviderID(ctx context.Context, userID uuid.UUID) (uuid.UUID, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.get_oidc_provider")
	defer span.End()

	providerID, err := service.database.GetOIDCProviderID(ctx, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil(), CreateUserError(NotFound, "no oidc login for this user", err)
		}
		otel.RecordErrorSpan(span, err, new("failed to get oidc provider"))
		return uuid.Nil(), CreateUserError(Internal, "failed to get oidc provider", err)
	}
	return providerID, nil
}

func (service *Service) Get(ctx context.Context, userID uuid.UUID) (*User, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.get")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.users.service.get.id", userID.String()),
	)

	user, err := service.database.GetUser(ctx, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			otel.RecordErrorSpan(span, err, new(userNotFoundMessage))
			return nil, CreateUserError(NotFound, userNotFoundMessage, err)
		}

		otel.RecordErrorSpan(span, err, new("failed to get user"))
		log.Errorw("unable to get user", "user", userID, "err", err)
		return nil, CreateUserError(Internal, "failed to get user", err)
	}

	return new(User).From(user), err
}

func (service *Service) GetExistingUserIDs(ctx context.Context, userIDs []uuid.UUID) ([]uuid.UUID, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.get_ids")
	defer span.End()

	retrievedIDs, err := service.database.GetExistingUserIDs(ctx, userIDs)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get user ids"))
		log.Errorw("unable to get retrieved ids", "userIDs", userIDs, "error", err)
		return nil, common.InternalServerError
	}
	return retrievedIDs, nil
}

func (service *Service) GetBoardUsers(ctx context.Context, boardID uuid.UUID) ([]*User, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.get_by_board")
	defer span.End()

	users, err := service.database.GetUsersByBoardID(ctx, boardID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get users"))
		log.Errorw("unable to get users", "board", boardID, "err", err)
		return nil, CreateUserError(Internal, "failed to get users", err)
	}

	return UserSlice(users), nil
}

func (service *Service) Update(ctx context.Context, body UserUpdateRequest) (*User, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.update")
	defer span.End()

	err := validateUsername(body.Name)
	if err != nil {
		span.SetStatus(codes.Error, "failed to validate user name")
		span.RecordError(err)
		return nil, err
	}

	span.SetAttributes(
		attribute.String("scrumlr.users.service.update.id", body.ID.String()),
		attribute.String("scrumlr.users.service.update.name", body.Name),
	)

	user, err := service.database.UpdateUser(ctx, DatabaseUserUpdate{
		ID:     body.ID,
		Name:   body.Name,
		Avatar: body.Avatar,
	})

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			otel.RecordErrorSpan(span, err, new("user to update not found"))
			log.Errorw("user to update not found", "user", body.ID, "err", err)
			return nil, CreateUserError(NotFound, userNotFoundMessage, err)
		}

		otel.RecordErrorSpan(span, err, new("failed to update user"))
		log.Errorw("unable to update user", "user", body.ID, "err", err)
		return nil, CreateUserError(Internal, "failed to update user", err)
	}

	service.updatedUser(ctx, user)

	return new(User).From(user), err
}

func (service *Service) Delete(ctx context.Context, id uuid.UUID) error {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.delete")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.users.service.delete.id", id.String()),
	)
	userBoards, err := service.sessionService.GetUserBoardSessions(ctx, id, false)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get user boards"))
		return err
	}

	for _, board := range userBoards {
		err = service.notesService.DeleteUserNotesFromBoard(ctx, id, board.Board)
		if err != nil {
			otel.RecordErrorSpan(span, err, new("failed to delete user notes"))
			log.Errorw("failed to delete user notes from board", "board", board.Board, "user", id, "err", err)
		}
	}

	err = service.database.DeleteUser(ctx, id)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to delete user"))
		log.Errorw("failed to delete user", "user", id, "err", err)
		return CreateUserError(Internal, "failed to delete user", err)
	}

	deletedUserCounter.Add(ctx, 1)
	return err
}

func (service *Service) IsUserAvailableForKeyMigration(ctx context.Context, id uuid.UUID) (bool, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.available_key_migration")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.users.service.available_key_migration.id", id.String()),
	)

	isUserAvailable, err := service.database.IsUserAvailableForKeyMigration(ctx, id)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to check user availability for key migration"))
		return false, CreateUserError(Internal, "failed to check user availability for key migration", err)
	}

	return isUserAvailable, nil
}

func (service *Service) SetKeyMigration(ctx context.Context, id uuid.UUID) (*User, error) {
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.set_key_migration")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.users.service.set_key_migration.id", id.String()),
	)

	user, err := service.database.SetKeyMigration(ctx, id)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to set key migration"))
		return nil, CreateUserError(Internal, "failed to set key migration", err)
	}

	return new(User).From(user), nil
}

func (service *Service) SetInstanceRole(ctx context.Context, userID uuid.UUID, role InstanceRole) (*User, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.set_instance_role")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.users.service.set_instance_role.id", userID.String()),
		attribute.String("scrumlr.users.service.set_instance_role.role", string(role)),
	)

	if !role.IsValid() {
		err := fmt.Errorf("unsupported instance role %q", role)
		otel.RecordErrorSpan(span, err, new("invalid instance role"))
		return nil, CreateUserError(BadRequest, "invalid instance role", err)
	}

	user, err := service.database.GetUser(ctx, userID)
	if err != nil {
		return nil, service.lookupError(span, log, userID, err)
	}

	if role == InstanceRoleAdmin && user.AccountType == common.Anonymous {
		otel.RecordErrorSpan(span, ErrAnonymousInstanceAdmin, new("anonymous user cannot be instance admin"))
		return nil, CreateUserError(BadRequest, ErrAnonymousInstanceAdmin.Error(), ErrAnonymousInstanceAdmin)
	}

	updated, err := service.database.SetInstanceRole(ctx, userID, role)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			otel.RecordErrorSpan(span, err, new(userNotFoundMessage))
			return nil, CreateUserError(NotFound, userNotFoundMessage, err)
		}

		otel.RecordErrorSpan(span, err, new("failed to set instance role"))
		log.Errorw("unable to set instance role", "user", userID, "role", role, "err", err)
		return nil, CreateUserError(Internal, "failed to set instance role", err)
	}

	return new(User).From(updated), nil
}

func (service *Service) ListAdmins(ctx context.Context) ([]*User, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.list_admins")
	defer span.End()

	dbUsers, err := service.database.GetUsersByInstanceRole(ctx, InstanceRoleAdmin)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to list admins"))
		log.Errorw("unable to list instance admins", "err", err)
		return nil, CreateUserError(Internal, "failed to list admins", err)
	}

	admins := make([]*User, 0, len(dbUsers))
	for _, user := range dbUsers {
		if isInstanceAdmin(user) {
			admins = append(admins, new(User).From(user))
		}
	}

	return admins, nil
}

func (service *Service) IsInstanceAdmin(ctx context.Context, userID uuid.UUID) (bool, error) {
	log := logger.FromContext(ctx)
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.is_instance_admin")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.users.service.is_instance_admin.id", userID.String()),
	)

	user, err := service.database.GetUser(ctx, userID)
	if err != nil {
		return false, service.lookupError(span, log, userID, err)
	}

	return isInstanceAdmin(user), nil
}

// isInstanceAdmin is the single admin rule: an admin role on a non-anonymous account.
func isInstanceAdmin(user DatabaseUser) bool {
	return user.InstanceRole == InstanceRoleAdmin && user.AccountType != common.Anonymous
}

func (service *Service) lookupError(span trace.Span, log *zap.SugaredLogger, userID uuid.UUID, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		otel.RecordErrorSpan(span, err, new(userNotFoundMessage))
		return CreateUserError(NotFound, userNotFoundMessage, err)
	}

	otel.RecordErrorSpan(span, err, new("failed to get user"))
	log.Errorw("unable to get user", "user", userID, "err", err)
	return CreateUserError(Internal, "failed to get user", err)
}

func (service *Service) updatedUser(ctx context.Context, user DatabaseUser) {
	ctx, span := tracer.Start(ctx, "scrumlr.users.service.update")
	defer span.End()

	span.SetAttributes(
		attribute.String("scrumlr.users.service.update.id", user.ID.String()),
		attribute.String("scrumlr.users.service.update.name", user.Name),
		attribute.String("scrumlr.users.service.update.type", string(user.AccountType)),
	)

	connectedBoards, err := service.sessionService.GetUserBoardSessions(ctx, user.ID, true)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get connected boards"))
		return
	}

	for _, session := range connectedBoards {
		_ = service.realtime.BroadcastToBoard(ctx, session.Board, realtime.BoardEvent{
			Type: realtime.BoardEventParticipantUpdated,
			Data: new(User).From(user),
		})
	}
}

func validateUsername(name string) error {
	if strings.TrimSpace(name) == "" {
		return CreateUserError(BadRequest, "name may not be empty", nil)
	}

	if strings.Contains(name, "\n") {
		return CreateUserError(BadRequest, "name may not contain newline characters", nil)
	}

	return nil
}
