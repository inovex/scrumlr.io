package admin

import (
	"context"
	"errors"
	"os"

	"uuid"

	"github.com/urfave/cli/v3"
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
	return nil, errors.New("not implemented")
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
	return errors.New("not implemented")
}

func revoke(ctx context.Context, cmd *cli.Command) error {
	return errors.New("not implemented")
}

func list(ctx context.Context, cmd *cli.Command) error {
	return errors.New("not implemented")
}
