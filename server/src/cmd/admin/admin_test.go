package admin

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/users"
)

// runAdmin runs "admin <args...>" against the given service and returns everything written to the output.
// Audit log entries are accepted but not checked.
func runAdmin(t *testing.T, service AdminService, args ...string) (string, error) {
	t.Helper()
	writer := auditlog.NewMockWriter(t)
	writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.New(), nil).Maybe()
	return runAdminWithAudit(t, service, writer, args...)
}

// runAdminWithAudit runs "admin <args...>" against the given service and audit writer.
func runAdminWithAudit(t *testing.T, service AdminService, writer auditlog.Writer, args ...string) (string, error) {
	t.Helper()
	original := newAdminService
	originalWriter := newAuditWriter
	t.Cleanup(func() {
		newAdminService = original
		newAuditWriter = originalWriter
	})
	newAdminService = func(context.Context, *cli.Command) (AdminService, error) { return service, nil }
	newAuditWriter = func(context.Context, *cli.Command) (auditlog.Writer, error) { return writer, nil }

	var out bytes.Buffer
	command := Command()
	command.Writer = &out
	command.ErrWriter = &out
	command.ExitErrHandler = func(context.Context, *cli.Command, error) {} // never call os.Exit in tests

	err := command.Run(t.Context(), append([]string{"admin"}, args...))
	return out.String(), err
}

func TestCommand_ProvidesGrantRevokeAndList(t *testing.T) {
	command := Command()

	assert.Equal(t, "admin", command.Name)
	for _, name := range []string{"grant", "revoke", "list"} {
		sub := command.Command(name)
		if assert.NotNil(t, sub, "missing sub command %q", name) {
			assert.NotNil(t, sub.Action, "sub command %q has no action", name)
		}
	}
}

func TestGrant_MakesUserInstanceAdmin(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleAdmin}, true, nil)

	out, err := runAdmin(t, service, "grant", id.String())

	require.NoError(t, err)
	assert.Contains(t, out, id.String())
	assert.Contains(t, out, "is now an instance admin")
}

func TestGrant_UserWhoIsAlreadyAdminSucceedsAndSaysSo(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleAdmin}, false, nil)

	out, err := runAdmin(t, service, "grant", id.String())

	require.NoError(t, err)
	assert.Contains(t, out, id.String())
	assert.Contains(t, out, "already an instance admin")
}

func TestRevoke_RemovesInstanceAdminRole(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleUser}, nil)

	out, err := runAdmin(t, service, "revoke", id.String())

	require.NoError(t, err)
	assert.Contains(t, out, id.String())
	assert.Contains(t, out, "is no longer an instance admin")
}

func TestRevoke_LastAdminIsNeverRemoved(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(nil, users.CreateUserError(users.BadRequest, users.ErrLastInstanceAdmin.Error(), users.ErrLastInstanceAdmin))

	out, err := runAdmin(t, service, "revoke", id.String())

	require.Error(t, err)
	assert.ErrorIs(t, err, users.ErrLastInstanceAdmin)
	assert.NotContains(t, out, "is no longer an instance admin")
}

func TestRevoke_UserWhoIsNotAdminSucceedsAndSaysSo(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	// revoking is idempotent for the operator: a user without the admin role is left as it is
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(nil, users.CreateUserError(users.BadRequest, users.ErrNotInstanceAdmin.Error(), users.ErrNotInstanceAdmin))

	out, err := runAdmin(t, service, "revoke", id.String())

	require.NoError(t, err)
	assert.Contains(t, out, id.String())
	assert.Contains(t, out, "is not an instance admin")
	assert.NotContains(t, out, "is no longer an instance admin")
}

func TestGrantAndRevoke_InvalidUUIDFailsWithoutChangingRoles(t *testing.T) {
	for _, sub := range []string{"grant", "revoke"} {
		t.Run(sub, func(t *testing.T) {
			service := NewMockAdminService(t) // no expectations: any call fails the test

			out, err := runAdmin(t, service, sub, "not-a-uuid")

			require.Error(t, err)
			assert.ErrorContains(t, err, "not-a-uuid")
			assert.NotContains(t, out, "instance admin")
		})
	}
}

func TestGrantAndRevoke_RequireExactlyOneUserID(t *testing.T) {
	for _, sub := range []string{"grant", "revoke"} {
		t.Run(sub+" without id", func(t *testing.T) {
			service := NewMockAdminService(t)

			_, err := runAdmin(t, service, sub)

			assert.ErrorContains(t, err, "exactly one user id")
		})
		t.Run(sub+" with two ids", func(t *testing.T) {
			service := NewMockAdminService(t)

			_, err := runAdmin(t, service, sub, uuid.New().String(), uuid.New().String())

			assert.ErrorContains(t, err, "exactly one user id")
		})
	}
}

func TestGrantAndRevoke_UnknownUserFails(t *testing.T) {
	notFound := users.CreateUserError(users.NotFound, "user not found", nil)
	tests := []struct {
		sub    string
		expect func(service *MockAdminService, id uuid.UUID)
	}{
		{"grant", func(service *MockAdminService, id uuid.UUID) {
			service.EXPECT().GrantInstanceAdmin(mock.Anything, id).Return(nil, false, notFound)
		}},
		{"revoke", func(service *MockAdminService, id uuid.UUID) {
			service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(nil, notFound)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.sub, func(t *testing.T) {
			id := uuid.New()
			service := NewMockAdminService(t)
			tt.expect(service, id)

			out, err := runAdmin(t, service, tt.sub, id.String())

			require.Error(t, err)
			var userErr users.UserError
			require.ErrorAs(t, err, &userErr, "the service error must be wrapped, not replaced")
			assert.Equal(t, users.NotFound, userErr.Category)
			assert.ErrorContains(t, err, id.String())
			assert.NotContains(t, out, "is now an instance admin")
			assert.NotContains(t, out, "is no longer an instance admin")
		})
	}
}

func TestGrant_AnonymousUserFails(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(nil, false, users.CreateUserError(users.BadRequest, "anonymous users cannot be instance admins", users.ErrAnonymousInstanceAdmin))

	out, err := runAdmin(t, service, "grant", id.String())

	require.Error(t, err)
	assert.ErrorIs(t, err, users.ErrAnonymousInstanceAdmin)
	assert.NotContains(t, out, "is now an instance admin")
}

func TestList_PrintsEachAdminOnItsOwnLine(t *testing.T) {
	ada := &users.User{ID: uuid.New(), Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleAdmin}
	grace := &users.User{ID: uuid.New(), Name: "Grace", AccountType: common.Google, InstanceRole: users.InstanceRoleAdmin}
	service := NewMockAdminService(t)
	service.EXPECT().ListAdmins(mock.Anything).Return([]*users.User{ada, grace}, nil)

	out, err := runAdmin(t, service, "list")

	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	require.Len(t, lines, 2)
	assert.Contains(t, lines[0], ada.ID.String())
	assert.Contains(t, lines[0], "Ada")
	assert.Contains(t, lines[1], grace.ID.String())
	assert.Contains(t, lines[1], "Grace")
}

func TestList_NoAdminsSaysSo(t *testing.T) {
	service := NewMockAdminService(t)
	service.EXPECT().ListAdmins(mock.Anything).Return([]*users.User{}, nil)

	out, err := runAdmin(t, service, "list")

	require.NoError(t, err)
	assert.Contains(t, out, "no instance admins")
}

func TestList_ServiceFailureFails(t *testing.T) {
	serviceErr := users.CreateUserError(users.Internal, "failed to list admins", errors.New("timeout"))
	service := NewMockAdminService(t)
	service.EXPECT().ListAdmins(mock.Anything).Return(nil, serviceErr)

	_, err := runAdmin(t, service, "list")

	assert.ErrorIs(t, err, serviceErr)
}

func TestAdminCommands_ServiceSetupFailureIsReported(t *testing.T) {
	setupErr := errors.New("no valid database connection found")
	original := newAdminService
	t.Cleanup(func() { newAdminService = original })
	newAdminService = func(context.Context, *cli.Command) (AdminService, error) { return nil, setupErr }

	for _, args := range [][]string{{"grant", uuid.New().String()}, {"revoke", uuid.New().String()}, {"list"}} {
		t.Run(args[0], func(t *testing.T) {
			command := Command()
			command.Writer = &bytes.Buffer{}
			command.ErrWriter = &bytes.Buffer{}
			command.ExitErrHandler = func(context.Context, *cli.Command, error) {}

			err := command.Run(t.Context(), append([]string{"admin"}, args...))

			assert.ErrorIs(t, err, setupErr)
		})
	}
}
