package common

import (
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect/pgdialect"
)

func TestGetRankUpdateQueryForClosedVoting(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	require.NoError(t, err)
	db := bun.NewDB(sqlDB, pgdialect.New())
	t.Cleanup(func() {
		mock.ExpectClose()
		require.NoError(t, db.Close())
		require.NoError(t, mock.ExpectationsWereMet())
	})

	query := GetRankUpdateQueryForClosedVoting(db, "voting").String()

	assert.Contains(t, query, `WITH "_data" AS`)
	assert.Contains(t, query, `ROW_NUMBER() OVER (PARTITION BY "column" ORDER BY`)
	assert.Contains(t, query, `FROM "voting"`)
	assert.Contains(t, query, `UPDATE "notes" AS "note" SET rank = _data.new_rank`)
	assert.Contains(t, query, `WHERE (note.id = _data.id) OR (note.stack = _data.id)`)
}
