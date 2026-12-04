package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/common"
)

type DB struct {
	db *bun.DB
}

func NewUserDatabase(database *bun.DB) UserDatabase {
	db := new(DB)
	db.db = database

	return db
}

func (db *DB) CreateAnonymousUser(ctx context.Context, name string) (DatabaseUser, error) {
	var user DatabaseUser
	insert := DatabaseUserInsert{Name: strings.TrimSpace(name), AccountType: common.Anonymous}
	_, err := db.db.NewInsert().
		Model(&insert).
		Returning("*").
		Exec(ctx, &user)

	return user, err
}

func (db *DB) CreateAppleUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error) {
	return db.createExternalUser(ctx, id, name, avatarUrl, common.Apple, "apple_users", nil)
}

func (db *DB) CreateAzureAdUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error) {
	return db.createExternalUser(ctx, id, name, avatarUrl, common.AzureAd, "azure_ad_users", nil)
}

func (db *DB) CreateGitHubUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error) {
	return db.createExternalUser(ctx, id, name, avatarUrl, common.GitHub, "github_users", nil)
}

func (db *DB) CreateGoogleUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error) {
	return db.createExternalUser(ctx, id, name, avatarUrl, common.Google, "google_users", nil)
}

func (db *DB) CreateMicrosoftUser(ctx context.Context, id, name, avatarUrl string) (DatabaseUser, error) {
	return db.createExternalUser(ctx, id, name, avatarUrl, common.Microsoft, "microsoft_users", nil)
}

func (db *DB) CreateOIDCUser(ctx context.Context, providerID uuid.UUID, id, name, avatarUrl string) (DatabaseUser, error) {
	return db.createExternalUser(ctx, id, name, avatarUrl, common.TypeOIDC, "oidc_users", &providerID)
}

func (db *DB) GetOIDCProviderID(ctx context.Context, userID uuid.UUID) (uuid.UUID, error) {
	var providerID uuid.UUID
	err := db.db.NewSelect().
		Table("oidc_users").
		Column("provider_id").
		Where("\"user\" = ?", userID).
		Limit(1).
		Scan(ctx, &providerID)
	return providerID, err
}

func (db *DB) UpdateUser(ctx context.Context, update DatabaseUserUpdate) (DatabaseUser, error) {
	update.Name = strings.TrimSpace(update.Name)
	var user DatabaseUser
	_, err := db.db.NewUpdate().
		Model(&update).
		Where("id = ?", update.ID).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", db), &user)

	return user, err
}

func (db *DB) GetUser(ctx context.Context, id uuid.UUID) (DatabaseUser, error) {
	var user DatabaseUser
	err := db.db.NewSelect().
		Model((*DatabaseUser)(nil)).
		Where("id = ?", id).
		Scan(ctx, &user)

	return user, err
}

func (db *DB) GetUsersByBoardID(ctx context.Context, boardID uuid.UUID) ([]DatabaseUser, error) {
	var users []DatabaseUser

	err := db.db.NewSelect().
		Model((*DatabaseUser)(nil)).
		Join("JOIN board_sessions AS s ON s.user = id").
		Where("s.board = ?", boardID).
		Scan(ctx, &users)

	if err != nil {
		return []DatabaseUser{}, err
	}
	return users, err
}

func (db *DB) GetExistingUserIDs(ctx context.Context, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return []uuid.UUID{}, nil
	}
	existingIDs := make([]uuid.UUID, 0, len(ids))

	err := db.db.NewSelect().
		Table("users").
		Column("id").
		Where("id IN (?)", bun.List(ids)).
		Scan(ctx, &existingIDs)
	if err != nil {
		return nil, err
	}

	return existingIDs, err
}

func (db *DB) IsUserAnonymous(ctx context.Context, id uuid.UUID) (bool, error) {
	count, err := db.db.NewSelect().
		Table("users").
		Column("role").
		Where("id = ?", id).
		Where("account_type = ?", common.Anonymous).
		Count(ctx)

	if err != nil {
		return false, err
	}

	return count > 0, nil
}

func (db *DB) IsUserAvailableForKeyMigration(ctx context.Context, id uuid.UUID) (bool, error) {
	count, err := db.db.NewSelect().
		Table("users").
		Column("role").
		Where("id = ?", id).
		Where("account_type = ?", common.Anonymous).
		Where("key_migration IS NULL").
		Count(ctx)

	if err != nil {
		return false, err
	}

	return count > 0, nil
}

func (db *DB) SetKeyMigration(ctx context.Context, id uuid.UUID) (DatabaseUser, error) {
	var user DatabaseUser
	_, err := db.db.NewUpdate().
		Table("users").
		Set("key_migration = ?", time.Now()).
		Where("id = ?", id).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", db), &user)

	return user, err
}

// createExternalUser creates or updates the user with the external id. A non-nil providerID scopes the external id to
// that provider (OIDC), so that the same id at two providers belongs to two users.
func (db *DB) createExternalUser(ctx context.Context, id, name, avatarUrl string, accountType common.AccountType, table string, providerID *uuid.UUID) (DatabaseUser, error) {
	name = strings.TrimSpace(name)
	var user DatabaseUser
	err := db.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var extUser struct {
			UserID uuid.UUID `bun:"user"`
			Name   string    `bun:"name"`
		}
		query := tx.NewSelect().
			Table(table).
			Column("user", "name").
			Where("id = ?", id)
		if providerID != nil {
			query = query.Where("provider_id = ?", *providerID)
		}
		err := query.Scan(ctx, &extUser)

		if errors.Is(err, sql.ErrNoRows) {
			// add new external user to the database
			insert := DatabaseUserInsert{Name: name, AccountType: accountType}
			_, err = tx.NewInsert().
				Model(&insert).
				Returning("*").
				Exec(ctx, &user)

			if err != nil {
				return err
			}

			if providerID != nil {
				_, err = tx.NewRaw(
					fmt.Sprintf("INSERT INTO %s (\"user\", id, name, avatar_url, provider_id) VALUES (?, ?, ?, ?, ?)", table),
					user.ID, id, name, avatarUrl, *providerID,
				).Exec(ctx)
				return err
			}

			_, err = tx.NewRaw(
				fmt.Sprintf("INSERT INTO %s (\"user\", id, name, avatar_url) VALUES (?, ?, ?, ?)", table),
				user.ID, id, name, avatarUrl,
			).Exec(ctx)

			return err
		}

		if err != nil {
			return err
		}

		//external user exists
		err = tx.NewSelect().
			Model((*DatabaseUser)(nil)).
			Where("id = ?", extUser.UserID).
			Scan(ctx, &user)

		if err != nil {
			return err
		}

		if extUser.Name == user.Name && user.Name != name {
			_, err = tx.NewUpdate().
				Table("users").
				Set("name = ?", name).
				Where("id = ?", extUser.UserID).
				Returning("*").
				Exec(common.ContextWithValues(ctx, "Database", db), &user)
			if err != nil {
				return err
			}
		}

		update := tx.NewUpdate().
			Table(table).
			Set("name = ?", name).
			Set("avatar_url = ?", avatarUrl).
			Where("id = ?", id)
		if providerID != nil {
			update = update.Where("provider_id = ?", *providerID)
		}
		_, err = update.Exec(ctx)

		return err
	})

	return user, err
}

func (db *DB) DeleteUser(ctx context.Context, id uuid.UUID) error {
	_, err := db.db.NewDelete().
		Model((*DatabaseUser)(nil)).
		Where("id = ?", id).
		Exec(ctx)

	return err
}

func (db *DB) SetInstanceRole(ctx context.Context, id uuid.UUID, role InstanceRole) (DatabaseUser, error) {
	var user DatabaseUser
	res, err := db.db.NewUpdate().
		Table("users").
		Set("instance_role = ?", role).
		Where("id = ?", id).
		Returning("*").
		Exec(ctx, &user)
	if err != nil {
		return DatabaseUser{}, err
	}

	if rows, err := res.RowsAffected(); err == nil && rows == 0 {
		return DatabaseUser{}, sql.ErrNoRows
	}

	return user, nil
}

func (db *DB) GetUsersByInstanceRole(ctx context.Context, role InstanceRole) ([]DatabaseUser, error) {
	var users []DatabaseUser
	err := db.db.NewSelect().
		Model((*DatabaseUser)(nil)).
		Where("instance_role = ?", role).
		Order("created_at ASC").
		Scan(ctx, &users)
	if err != nil {
		return nil, err
	}

	return users, nil
}

// RevokeInstanceAdmin sets the role of an admin to USER. All admin rows are locked first, so concurrent revocations
// are serialized and can never remove the last non-anonymous admin.
func (db *DB) RevokeInstanceAdmin(ctx context.Context, id uuid.UUID) (DatabaseUser, error) {
	var user DatabaseUser
	err := db.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		var admins []DatabaseUser
		err := tx.NewSelect().
			Model(&admins).
			Where("instance_role = ?", InstanceRoleAdmin).
			Order("id").
			For("UPDATE").
			Scan(ctx)
		if err != nil {
			return err
		}

		found := false
		otherAdmins := 0
		for _, admin := range admins {
			switch {
			case admin.ID == id:
				found = true
			case admin.AccountType != common.Anonymous:
				otherAdmins++
			}
		}
		if !found {
			return sql.ErrNoRows
		}
		if otherAdmins == 0 {
			return ErrLastInstanceAdmin
		}

		_, err = tx.NewUpdate().
			Table("users").
			Set("instance_role = ?", InstanceRoleUser).
			Where("id = ?", id).
			Returning("*").
			Exec(ctx, &user)
		return err
	})
	if err != nil {
		return DatabaseUser{}, err
	}

	return user, nil
}

// CountBoardSessions returns the number of boards the user has a session on.
func (db *DB) CountBoardSessions(ctx context.Context, id uuid.UUID) (int, error) {
	count, err := db.db.NewSelect().
		Table("board_sessions").
		Where("\"user\" = ?", id).
		Count(ctx)
	return int(count), err
}
