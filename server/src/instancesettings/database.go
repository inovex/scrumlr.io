package instancesettings

import (
	"context"
	"encoding/json"
	"time"

	"github.com/uptrace/bun"
)

// DatabaseSetting is a row of the instance_settings table.
// Value holds the JSON text of the setting as is. It deliberately has no `type:jsonb` tag: with that tag bun
// would encode the string once more and store a JSON string instead of the JSON value.
type DatabaseSetting struct {
	bun.BaseModel `bun:"table:instance_settings,alias:s"`
	Key           Key       `bun:"key,pk"`
	Value         string    `bun:"value,notnull"`
	UpdatedAt     time.Time `bun:"updated_at,nullzero,notnull,default:current_timestamp"`
}

// DB stores the instance settings in PostgreSQL.
type DB struct {
	db *bun.DB
}

func NewSettingsDatabase(database *bun.DB) SettingsDatabase {
	return &DB{db: database}
}

func (d *DB) GetAll(ctx context.Context) (map[Key]json.RawMessage, error) {
	var rows []DatabaseSetting
	if err := d.db.NewSelect().Model(&rows).Scan(ctx); err != nil {
		return nil, err
	}

	values := make(map[Key]json.RawMessage, len(rows))
	for _, row := range rows {
		values[row.Key] = json.RawMessage(row.Value)
	}
	return values, nil
}

func (d *DB) InsertIfAbsent(ctx context.Context, values map[Key]json.RawMessage) error {
	if len(values) == 0 {
		return nil
	}
	rows := toRows(values)
	_, err := d.db.NewInsert().
		Model(&rows).
		Column("key", "value").
		On("CONFLICT (key) DO NOTHING").
		Exec(ctx)
	return err
}

// Upsert writes all values with a single statement, which is atomic.
func (d *DB) Upsert(ctx context.Context, values map[Key]json.RawMessage) error {
	if len(values) == 0 {
		return nil
	}
	rows := toRows(values)
	_, err := d.db.NewInsert().
		Model(&rows).
		Column("key", "value").
		On("CONFLICT (key) DO UPDATE").
		Set("value = EXCLUDED.value").
		Set("updated_at = now()").
		Exec(ctx)
	return err
}

func toRows(values map[Key]json.RawMessage) []DatabaseSetting {
	rows := make([]DatabaseSetting, 0, len(values))
	for key, value := range values {
		rows = append(rows, DatabaseSetting{Key: key, Value: string(value)})
	}
	return rows
}
