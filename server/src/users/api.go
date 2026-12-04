package users

import (
	"context"
	"net/http"

	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/otel"
	"scrumlr.io/server/sessions"
)

const parseUUIDFailureMessage = "unable to parse uuid"
const fetchUserFailureMessage = "could not fetch user"
const improperUserIDMessage = "invalid or missing user identifier in context"

type UserService interface {
	Create(ctx context.Context, id, name, avatarUrl string, accountType common.AccountType) (*User, error)
	// CreateOIDCUser creates or updates the user with the subject id at the given OIDC provider.
	CreateOIDCUser(ctx context.Context, providerID uuid.UUID, id, name, avatarUrl string) (*User, error)
	// GetOIDCProviderID returns the id of the OIDC provider the user signs in with.
	GetOIDCProviderID(ctx context.Context, userID uuid.UUID) (uuid.UUID, error)
	Get(ctx context.Context, id uuid.UUID) (*User, error)
	GetBoardUsers(ctx context.Context, boardID uuid.UUID) ([]*User, error)
	GetExistingUserIDs(ctx context.Context, userIDs []uuid.UUID) ([]uuid.UUID, error)
	Update(ctx context.Context, body UserUpdateRequest) (*User, error)
	Delete(ctx context.Context, id uuid.UUID) error
	IsUserAvailableForKeyMigration(ctx context.Context, id uuid.UUID) (bool, error)
	SetKeyMigration(ctx context.Context, id uuid.UUID) (*User, error)

	// SetInstanceRole sets the instance role of an existing user. Anonymous users cannot become admins.
	// It does not keep the last admin; to remove the admin role use InstanceAdminService.RevokeInstanceAdmin.
	SetInstanceRole(ctx context.Context, userID uuid.UUID, role InstanceRole) (*User, error)
	// ListAdmins returns all non-anonymous users with the admin instance role.
	ListAdmins(ctx context.Context) ([]*User, error)
	// IsInstanceAdmin reports whether the user is an instance admin. Anonymous users never are.
	IsInstanceAdmin(ctx context.Context, userID uuid.UUID) (bool, error)
}

type API struct {
	service  UserService
	sessions sessions.SessionService
}

func NewUserApi(service UserService, sessionService sessions.SessionService) UsersApi {
	api := new(API)
	api.service = service
	api.sessions = sessionService
	return api
}

// Get the logged in user
//
//	@Summary		Get the loged in user
//	@Description	Get the loged in user
//	@Tags			users
//	@Accept			json
//	@Param			Cookie	header	string	true	"jwt token to authenticate"
//	@Produce		json
//	@Success		200	{object}	CurrentUser
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/users [get]
func (api *API) GetUser(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.get")
	defer span.End()

	userId := ctx.Value(identifiers.UserIdentifier).(uuid.UUID)

	user, err := api.service.Get(ctx, userId)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get user"))
		common.Throw(w, r, err)
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, NewCurrentUser(user))
}

// Get a user by id
//
//	@Summary		Get a user by id
//	@Description	Get a user by id
//	@Tags			users
//	@Accept			json
//	@Param			Cookie	header	string	true	"jwt token to authenticate"
//	@Param			id		path	string	true	"id of the user"
//	@Produce		json
//	@Success		200	{object}	User
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/users/{id} [get]
func (api *API) GetUserByID(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.get")
	defer span.End()
	log := logger.FromContext(ctx)

	userParam := chi.URLParam(r, "user")
	requestedUserId, err := uuid.Parse(userParam)
	if err != nil {
		otel.RecordErrorSpan(span, err, new(parseUUIDFailureMessage))
		log.Errorw(parseUUIDFailureMessage, "err", err)
		common.Throw(w, r, err)
		return
	}

	user, err := api.service.Get(ctx, requestedUserId)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get user by id"))
		common.Throw(w, r, err)
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, user)
}

// Get all users from a board
//
//	@Summary		Get all users from a board
//	@Description	Get all users from a board
//	@Tags			users
//	@Accept			json
//	@Param			Cookie	header	string	true	"jwt token to authenticate"
//	@Param			boardId	path	string	true	"id of the board"
//	@Produce		json
//	@Success		200	{object}	[]User
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/users/board/{boardId} [get]
func (api *API) GetUsersFromBoard(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.getAll")
	defer span.End()

	boardID := ctx.Value(identifiers.BoardIdentifier).(uuid.UUID)

	users, err := api.service.GetBoardUsers(ctx, boardID)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to get users"))
		common.Throw(w, r, err)
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, users)
}

// Update the logged in user
//
//	@Summary		Update the logged in user
//	@Description	Update the logged in user
//	@Tags			users
//	@Accept			json
//	@Param			Cookie	header	string				true	"jwt token to authenticate"
//	@Param			user	body	UserUpdateRequest	true	"values to update the user"
//	@Produce		json
//	@Success		200	{object}	User
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/users [put]
func (api *API) Update(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.update")
	defer span.End()
	log := logger.FromContext(ctx)

	user := ctx.Value(identifiers.UserIdentifier).(uuid.UUID)

	var body UserUpdateRequest
	if err := render.Decode(r, &body); err != nil {
		otel.RecordErrorSpan(span, err, new("unable to decode body"))
		log.Errorw("unable to decode body", "err", err)
		common.Throw(w, r, common.BadRequestError(err))
		return
	}

	body.ID = user

	updatedUser, err := api.service.Update(ctx, body)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to update user"))
		common.Throw(w, r, common.InternalServerError)
		return
	}

	render.Status(r, http.StatusOK)
	render.Respond(w, r, updatedUser)
}

// Delete the logged in user
//
//	@Summary		Delete the logged in user
//	@Description	Delete the logged in user
//	@Tags			users
//	@Accept			json
//	@Param			Cookie	header	string	true	"jwt token to authenticate"
//	@Param			id		path	string	true	"id of the user to delete"
//	@Produce		json
//	@Success		204
//	@Failure		400	{object}	common.APIError
//	@Failure		403	{object}	common.APIError
//	@Failure		404	{object}	common.APIError
//	@Failure		500	{object}	common.APIError
//	@Router			/users/{id} [delete]
func (api *API) Delete(w http.ResponseWriter, r *http.Request) {
	ctx, span := tracer.Start(r.Context(), "scrumlr.users.api.delete")
	defer span.End()
	log := logger.FromContext(ctx)

	user := ctx.Value(identifiers.UserIdentifier).(uuid.UUID)

	err := api.service.Delete(ctx, user)
	if err != nil {
		otel.RecordErrorSpan(span, err, new("failed to delete user"))
		log.Errorw("failed to delete user", "user", user, "err", err)
		http.Error(w, "unable to delete user", http.StatusInternalServerError)
		return
	}

	render.Status(r, http.StatusNoContent)
	render.Respond(w, r, err)
}
