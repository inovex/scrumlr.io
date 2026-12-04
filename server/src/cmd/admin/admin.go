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
	"scrumlr.io/server/logger"
	"scrumlr.io/server/users"
)

// AdminService is the part of the user service the admin commands need.
// users.UserService satisfies it.
type AdminService interface {
	SetInstanceRole(ctx context.Context, userID uuid.UUID, role users.InstanceRole) (*users.User, error)
	ListAdmins(ctx context.Context) ([]*users.User, error)
}

// newAdminService builds the service from the global database flags of cmd.
// Tests replace it to run without a database.
var newAdminService = func(ctx context.Context, cmd *cli.Command) (AdminService, error) {
	db, err := openDatabase(ctx, cmd)
	if err != nil {
		return nil, err
	}

	// Changing and listing instance roles needs neither realtime, sessions nor notes.
	return users.NewUserService(users.NewUserDatabase(db), nil, nil, nil), nil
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
	user, err := setRole(ctx, cmd, users.InstanceRoleAdmin)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.Root().Writer, "user %s (%s) is now an instance admin\n", user.ID, user.Name)
	return err
}

func revoke(ctx context.Context, cmd *cli.Command) error {
	user, err := setRole(ctx, cmd, users.InstanceRoleUser)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(cmd.Root().Writer, "user %s (%s) is no longer an instance admin\n", user.ID, user.Name)
	return err
}

func list(ctx context.Context, cmd *cli.Command) error {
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

// setRole parses the single user id argument and sets the instance role of that user.
func setRole(ctx context.Context, cmd *cli.Command, role users.InstanceRole) (*users.User, error) {
	if cmd.Args().Len() != 1 {
		return nil, fmt.Errorf("exactly one user id must be given, got %d", cmd.Args().Len())
	}

	arg := cmd.Args().First()
	userID, err := uuid.Parse(arg)
	if err != nil {
		return nil, fmt.Errorf("invalid user id %q: %w", arg, err)
	}

	service, err := newAdminService(ctx, cmd)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	user, err := service.SetInstanceRole(ctx, userID, role)
	if err != nil {
		return nil, fmt.Errorf("failed to set instance role %s for user %s: %w", role, userID, err)
	}

	return user, nil
}

func openDatabase(ctx context.Context, cmd *cli.Command) (*bun.DB, error) {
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
