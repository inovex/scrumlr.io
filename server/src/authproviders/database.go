package authproviders

import (
	"context"
	"database/sql"
	"errors"

	"github.com/uptrace/bun"
)

// DB implements Database with bun.
type DB struct {
	db *bun.DB
}

func NewDatabase(db *bun.DB) Database {
	return &DB{db: db}
}

func (d *DB) ListProviders(ctx context.Context) ([]DatabaseProvider, error) {
	providers := []DatabaseProvider{}
	err := d.db.NewSelect().
		Model(&providers).
		Order("created_at", "slug").
		Scan(ctx)
	return providers, err
}

func (d *DB) ListDeploymentStates(ctx context.Context) ([]DatabaseDeploymentState, error) {
	states := []DatabaseDeploymentState{}
	err := d.db.NewSelect().
		Model(&states).
		Scan(ctx)
	return states, err
}

func (d *DB) SetDeploymentEnabled(ctx context.Context, slug string, enabled bool) error {
	state := DatabaseDeploymentState{Slug: slug, Enabled: enabled}
	_, err := d.db.NewInsert().
		Model(&state).
		Column("slug", "enabled").
		On("CONFLICT (slug) DO UPDATE").
		Set("enabled = EXCLUDED.enabled").
		Set("updated_at = now()").
		Exec(ctx)
	return err
}

func (d *DB) CreateProvider(ctx context.Context, provider DatabaseProvider) (DatabaseProvider, error) {
	var created DatabaseProvider
	err := d.db.NewInsert().
		Model(&provider).
		Column("id", "slug", "display_name", "discovery_url", "client_id", "client_secret_enc", "scopes", "enabled").
		On("CONFLICT (slug) DO NOTHING").
		Returning("*").
		Scan(ctx, &created)
	if errors.Is(err, sql.ErrNoRows) {
		// nothing was inserted: the slug exists
		return DatabaseProvider{}, ErrSlugTaken
	}
	return created, err
}

func (d *DB) SetProviderEnabled(ctx context.Context, slug string, enabled bool) (DatabaseProvider, error) {
	var updated DatabaseProvider
	err := d.db.NewUpdate().
		Model((*DatabaseProvider)(nil)).
		Set("enabled = ?", enabled).
		Set("updated_at = now()").
		Where("slug = ?", slug).
		Returning("*").
		Scan(ctx, &updated)
	return updated, err
}

func (d *DB) DeleteProvider(ctx context.Context, slug string) error {
	result, err := d.db.NewDelete().
		Model((*DatabaseProvider)(nil)).
		Where("slug = ?", slug).
		Exec(ctx)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return sql.ErrNoRows
	}
	return nil
}
