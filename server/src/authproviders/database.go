package authproviders

import (
	"context"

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
	panic("not implemented")
}

func (d *DB) ListDeploymentStates(ctx context.Context) ([]DatabaseDeploymentState, error) {
	panic("not implemented")
}

func (d *DB) SetDeploymentEnabled(ctx context.Context, slug string, enabled bool) error {
	panic("not implemented")
}

func (d *DB) CreateProvider(ctx context.Context, provider DatabaseProvider) (DatabaseProvider, error) {
	panic("not implemented")
}

func (d *DB) SetProviderEnabled(ctx context.Context, slug string, enabled bool) (DatabaseProvider, error) {
	panic("not implemented")
}

func (d *DB) DeleteProvider(ctx context.Context, slug string) error {
	panic("not implemented")
}
