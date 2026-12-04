package admin

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/urfave/cli/v3"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/common"
	"scrumlr.io/server/users"
)

func recordCLIWrites(writer *auditlog.MockWriter, err error) *[]auditlog.Entry {
	var entries []auditlog.Entry
	writer.EXPECT().Write(mock.Anything, mock.Anything).
		Run(func(_ context.Context, entry auditlog.Entry) { entries = append(entries, entry) }).
		Return(uuid.New(), err)
	return &entries
}

func requireCLIEntry(t *testing.T, entries []auditlog.Entry, action auditlog.Action, target uuid.UUID) {
	t.Helper()
	require.Len(t, entries, 1)
	entry := entries[0]
	assert.Equal(t, action, entry.Action)
	assert.Equal(t, auditlog.ActorTypeCLI, entry.Actor.Type)
	assert.Nil(t, entry.Actor.ID, "the command line has no actor id")
	require.NotNil(t, entry.Target)
	assert.Equal(t, auditlog.TargetTypeUser, entry.Target.Type)
	assert.Equal(t, target.String(), entry.Target.ID)
	assert.Equal(t, auditlog.NoDetails{}, entry.Details)
}

func TestGrant_IsRecordedWithTheCommandLineAsActor(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleAdmin}, true, nil)
	writer := auditlog.NewMockWriter(t)
	entries := recordCLIWrites(writer, nil)

	_, err := runAdminWithAudit(t, service, writer, "grant", id.String())

	require.NoError(t, err)
	requireCLIEntry(t, *entries, auditlog.ActionAdminGranted, id)
}

func TestRevoke_IsRecordedWithTheCommandLineAsActor(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleUser}, nil)
	writer := auditlog.NewMockWriter(t)
	entries := recordCLIWrites(writer, nil)

	_, err := runAdminWithAudit(t, service, writer, "revoke", id.String())

	require.NoError(t, err)
	requireCLIEntry(t, *entries, auditlog.ActionAdminRevoked, id)
}

func TestAdminCommands_WithoutChangeRecordNothing(t *testing.T) {
	id := uuid.New()
	tests := []struct {
		name    string
		expect  func(service *MockAdminService)
		args    []string
		wantErr bool
	}{
		{name: "grant to an admin", expect: func(s *MockAdminService) {
			s.EXPECT().GrantInstanceAdmin(mock.Anything, id).
				Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleAdmin}, false, nil)
		}, args: []string{"grant", id.String()}},
		{name: "revoke from a non admin", expect: func(s *MockAdminService) {
			s.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(nil, users.ErrNotInstanceAdmin)
		}, args: []string{"revoke", id.String()}},
		{name: "grant fails", expect: func(s *MockAdminService) {
			s.EXPECT().GrantInstanceAdmin(mock.Anything, id).Return(nil, false, users.ErrAnonymousInstanceAdmin)
		}, args: []string{"grant", id.String()}, wantErr: true},
		{name: "revoke the last admin", expect: func(s *MockAdminService) {
			s.EXPECT().RevokeInstanceAdmin(mock.Anything, id).Return(nil, users.ErrLastInstanceAdmin)
		}, args: []string{"revoke", id.String()}, wantErr: true},
		{name: "list", expect: func(s *MockAdminService) {
			s.EXPECT().ListAdmins(mock.Anything).Return([]*users.User{}, nil)
		}, args: []string{"list"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service := NewMockAdminService(t)
			tt.expect(service)
			// the writer mock has no expectations: recording anything fails the test
			writer := auditlog.NewMockWriter(t)

			_, err := runAdminWithAudit(t, service, writer, tt.args...)

			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestGrant_SucceedsWhenRecordingFails(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
		Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleAdmin}, true, nil)
	writer := auditlog.NewMockWriter(t)
	entries := recordCLIWrites(writer, errors.New("connection lost"))

	out, err := runAdminWithAudit(t, service, writer, "grant", id.String())

	require.NoError(t, err)
	assert.Contains(t, out, "is now an instance admin")
	assert.Len(t, *entries, 1)
}

func TestRevoke_SucceedsWhenTheAuditLogIsUnavailable(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleUser}, nil)

	originalService, originalWriter := newAdminService, newAuditWriter
	t.Cleanup(func() { newAdminService, newAuditWriter = originalService, originalWriter })
	newAdminService = func(context.Context, *cli.Command) (AdminService, error) { return service, nil }
	writerRequested := false
	newAuditWriter = func(context.Context, *cli.Command) (auditlog.Writer, error) {
		writerRequested = true
		return nil, errors.New("audit log unavailable")
	}

	var out bytes.Buffer
	command := Command()
	command.Writer = &out
	command.ErrWriter = &out
	command.ExitErrHandler = func(context.Context, *cli.Command, error) {}
	err := command.Run(t.Context(), []string{"admin", "revoke", id.String()})

	require.NoError(t, err)
	assert.Contains(t, out.String(), "is no longer an instance admin")
	assert.True(t, writerRequested, "the change is attempted to be recorded")
}

// runAdminSeparateErr runs "admin <args...>" and returns standard output and error output separately.
func runAdminSeparateErr(t *testing.T, service AdminService, writer func() (auditlog.Writer, error), args ...string) (string, string, error) {
	t.Helper()
	originalService, originalWriter := newAdminService, newAuditWriter
	t.Cleanup(func() { newAdminService, newAuditWriter = originalService, originalWriter })
	newAdminService = func(context.Context, *cli.Command) (AdminService, error) { return service, nil }
	newAuditWriter = func(context.Context, *cli.Command) (auditlog.Writer, error) { return writer() }

	var out, errOut bytes.Buffer
	command := Command()
	command.Writer = &out
	command.ErrWriter = &errOut
	command.ExitErrHandler = func(context.Context, *cli.Command, error) {}
	err := command.Run(t.Context(), append([]string{"admin"}, args...))
	return out.String(), errOut.String(), err
}

func TestRoleChanges_TellTheOperatorWhenTheyCouldNotBeRecorded(t *testing.T) {
	id := uuid.New()
	failingWriter := func() (auditlog.Writer, error) {
		writer := auditlog.NewMockWriter(t)
		writer.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.Nil(), errors.New("connection lost")).Once()
		return writer, nil
	}
	unavailable := func() (auditlog.Writer, error) { return nil, errors.New("no database") }

	for name, writer := range map[string]func() (auditlog.Writer, error){"write fails": failingWriter, "audit log unavailable": unavailable} {
		t.Run(name, func(t *testing.T) {
			service := NewMockAdminService(t)
			service.EXPECT().GrantInstanceAdmin(mock.Anything, id).
				Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleAdmin}, true, nil)

			out, errOut, err := runAdminSeparateErr(t, service, writer, "grant", id.String())

			require.NoError(t, err, "the role change was made")
			assert.Contains(t, out, "is now an instance admin")
			assert.Contains(t, errOut, "audit log")
		})
	}
}

func TestRoleChanges_RecordedSilentlyWhenTheAuditLogWorks(t *testing.T) {
	id := uuid.New()
	service := NewMockAdminService(t)
	service.EXPECT().RevokeInstanceAdmin(mock.Anything, id).
		Return(&users.User{ID: id, Name: "Ada", AccountType: common.TypeOIDC, InstanceRole: users.InstanceRoleUser}, nil)
	writer := func() (auditlog.Writer, error) {
		w := auditlog.NewMockWriter(t)
		w.EXPECT().Write(mock.Anything, mock.Anything).Return(uuid.New(), nil).Once()
		return w, nil
	}

	_, errOut, err := runAdminSeparateErr(t, service, writer, "revoke", id.String())

	require.NoError(t, err)
	assert.Empty(t, errOut)
}

// fakeConnector lets sql.DB exist without a database; connecting fails.
type fakeConnector struct{}

func (fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return nil, errors.New("no database")
}
func (fakeConnector) Driver() driver.Driver { return nil }

func TestDatabase_IsOpenedOncePerCommandAndClosedAfterwards(t *testing.T) {
	original := openDatabase
	t.Cleanup(func() { openDatabase = original })
	opened := 0
	var sqlDB *sql.DB
	openDatabase = func(context.Context, *cli.Command) (*bun.DB, error) {
		opened++
		sqlDB = sql.OpenDB(fakeConnector{})
		return bun.NewDB(sqlDB, pgdialect.New()), nil
	}

	var first, second *bun.DB
	command := &cli.Command{
		Name: "admin",
		Action: func(ctx context.Context, cmd *cli.Command) error {
			defer closeDatabase(cmd)
			var err error
			if first, err = sharedDatabase(ctx, cmd); err != nil {
				return err
			}
			second, err = sharedDatabase(ctx, cmd)
			return err
		},
	}

	require.NoError(t, command.Run(t.Context(), []string{"admin"}))

	assert.Equal(t, 1, opened, "the admin service and the audit log share one connection pool")
	assert.Same(t, first, second)
	assert.ErrorContains(t, sqlDB.PingContext(t.Context()), "database is closed")
}
