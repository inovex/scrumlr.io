package admin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"uuid"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
	"github.com/urfave/cli/v3"
	"scrumlr.io/server/auditlog"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/users"
)

// AdminService is the part of the instance admin service the admin commands need.
// users.InstanceAdminService satisfies it.
type AdminService interface {
	GrantInstanceAdmin(ctx context.Context, userID uuid.UUID) (*users.User, bool, error)
	RevokeInstanceAdmin(ctx context.Context, userID uuid.UUID) (*users.User, error)
	ListAdmins(ctx context.Context) ([]*users.User, error)
}

// newAdminService builds the service from the global database flags of cmd.
// Tests replace it to run without a database.
var newAdminService = func(ctx context.Context, cmd *cli.Command) (AdminService, error) {
	db, err := sharedDatabase(ctx, cmd)
	if err != nil {
		return nil, err
	}

	return users.NewInstanceAdminService(users.NewUserDatabase(db)), nil
}

// newAuditWriter builds the audit log writer from the global database flags of cmd. Grant and revoke are recorded
// with the command line as actor (best effort). Tests replace it to run without a database.
var newAuditWriter = func(ctx context.Context, cmd *cli.Command) (auditlog.Writer, error) {
	db, err := sharedDatabase(ctx, cmd)
	if err != nil {
		return nil, err
	}

	return auditlog.NewWriter(auditlog.NewDatabase(db)), nil
}

// record writes an entry with the command line as actor after the change was made. If it cannot be recorded, the
// operator is told on the error output and the change still succeeds.
func record(ctx context.Context, cmd *cli.Command, entry auditlog.Entry) {
	writer, err := newAuditWriter(ctx, cmd)
	if err == nil && writer == nil {
		err = errors.New("no audit log configured")
	}
	if err == nil {
		_, err = writer.Write(ctx, entry)
	}
	if err != nil {
		logger.FromContext(ctx).Errorw("unable to write audit log entry", "action", entry.Action, "err", err)
		_, _ = fmt.Fprintf(cmd.Root().ErrWriter, "warning: the change was made but could not be recorded in the audit log: %v\n", err)
	}
}

// Command returns the "admin" command with the grant, revoke and list sub commands.
func Command() *cli.Command {
	return &cli.Command{
		Name:      "admin",
		Usage:     "Manage instance admins",
		UsageText: "scrumlr admin [sub command] [global options]",
		Category:  "management",
		Writer:    os.Stdout,
		Commands: []*cli.Command{
			{Name: "grant", Usage: "Make a user an instance admin", UsageText: "scrumlr admin grant <userId>", Action: grant},
			{Name: "revoke", Usage: "Remove the instance admin role from a user", UsageText: "scrumlr admin revoke <userId>", Action: revoke},
			{Name: "list", Aliases: []string{"ls"}, Usage: "List all instance admins", UsageText: "scrumlr admin list", Action: list},
		},
	}
}

func grant(ctx context.Context, cmd *cli.Command) error {
	defer closeDatabase(cmd)

	userID, service, err := userAndService(ctx, cmd)
	if err != nil {
		return err
	}

	user, granted, err := service.GrantInstanceAdmin(ctx, userID)
	if err != nil {
		return fmt.Errorf("failed to make user %s an instance admin: %w", userID, err)
	}

	if !granted {
		_, err = fmt.Fprintf(cmd.Root().Writer, "user %s (%s) is already an instance admin\n", user.ID, user.Name)
		return err
	}

	record(ctx, cmd, auditlog.AdminGranted(auditlog.CLIActor(), user.ID))

	_, err = fmt.Fprintf(cmd.Root().Writer, "user %s (%s) is now an instance admin\n", user.ID, user.Name)
	return err
}

// revoke removes the admin role with the same rule as the admin area: the last admin is never removed.
func revoke(ctx context.Context, cmd *cli.Command) error {
	defer closeDatabase(cmd)

	userID, service, err := userAndService(ctx, cmd)
	if err != nil {
		return err
	}

	user, err := service.RevokeInstanceAdmin(ctx, userID)
	if errors.Is(err, users.ErrNotInstanceAdmin) {
		_, err = fmt.Fprintf(cmd.Root().Writer, "user %s is not an instance admin, nothing changed\n", userID)
		return err
	}
	if err != nil {
		return fmt.Errorf("failed to remove the instance admin role of user %s: %w", userID, err)
	}

	record(ctx, cmd, auditlog.AdminRevoked(auditlog.CLIActor(), user.ID))

	_, err = fmt.Fprintf(cmd.Root().Writer, "user %s (%s) is no longer an instance admin\n", user.ID, user.Name)
	return err
}

func list(ctx context.Context, cmd *cli.Command) error {
	defer closeDatabase(cmd)

	service, err := newAdminService(ctx, cmd)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}

	admins, err := service.ListAdmins(ctx)
	if err != nil {
		return fmt.Errorf("failed to list instance admins: %w", err)
	}

	out := cmd.Root().Writer
	if len(admins) == 0 {
		_, err = fmt.Fprintln(out, "there are no instance admins")
		return err
	}

	for _, admin := range admins {
		if _, err = fmt.Fprintf(out, "%s\t%s\t%s\n", admin.ID, admin.Name, admin.AccountType); err != nil {
			return err
		}
	}

	return nil
}

// userAndService parses the single user id argument and builds the service.
func userAndService(ctx context.Context, cmd *cli.Command) (uuid.UUID, AdminService, error) {
	if cmd.Args().Len() != 1 {
		return uuid.Nil(), nil, fmt.Errorf("exactly one user id must be given, got %d", cmd.Args().Len())
	}

	arg := cmd.Args().First()
	userID, err := uuid.Parse(arg)
	if err != nil {
		return uuid.Nil(), nil, fmt.Errorf("invalid user id %q: %w", arg, err)
	}

	service, err := newAdminService(ctx, cmd)
	if err != nil {
		return uuid.Nil(), nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	return userID, service, nil
}

// databaseKey is the key of the connection pool in the metadata of the root command.
const databaseKey = "scrumlr.admin.database"

// sharedDatabase returns the connection pool of the running command, opened on first use, so the admin service and
// the audit log use the same pool.
func sharedDatabase(ctx context.Context, cmd *cli.Command) (*bun.DB, error) {
	root := cmd.Root()
	if db, ok := root.Metadata[databaseKey].(*bun.DB); ok {
		return db, nil
	}
	db, err := openDatabase(ctx, cmd)
	if err != nil {
		return nil, err
	}
	if root.Metadata == nil {
		root.Metadata = map[string]any{}
	}
	root.Metadata[databaseKey] = db
	return db, nil
}

// closeDatabase closes the connection pool of the running command, if one was opened.
func closeDatabase(cmd *cli.Command) {
	root := cmd.Root()
	if db, ok := root.Metadata[databaseKey].(*bun.DB); ok {
		_ = db.Close()
		delete(root.Metadata, databaseKey)
	}
}

// openDatabase opens a connection pool from the global database flags of cmd. Tests replace it.
var openDatabase = func(ctx context.Context, cmd *cli.Command) (*bun.DB, error) {
	log := logger.FromContext(ctx)

	var databaseUrl string
	if cmd.String("database") != "" {
		databaseUrl = cmd.String("database")
		log.Debug("using database url")
	} else if cmd.String("database-host") != "" && cmd.String("database-username") != "" && cmd.String("database-password") != "" {
		databaseUrl = fmt.Sprintf("postgresql://%s:%s@%s", cmd.String("database-username"), cmd.String("database-password"), cmd.String("database-host"))
		log.Debug("using specified database parameters")
	} else {
		return nil, errors.New("no valid database connection found")
	}

	db, err := sql.Open("postgres", databaseUrl)
	if err != nil {
		return nil, err
	}

	return bun.NewDB(db, pgdialect.New()), nil
}
