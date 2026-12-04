package columntemplates

import (
	"context"
	"database/sql"
	"fmt"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
)

type DB struct {
	db *bun.DB
}

func NewColumnTemplateDatabase(database *bun.DB) ColumnTemplateDatabase {
	db := new(DB)
	db.db = database

	return db
}

// CreateColumnTemplate creates a new column template. The index will be set to the highest available or the specified one. All other
// indices will be adopted (increased by 1) to the new index.
func (db *DB) Create(ctx context.Context, column DatabaseColumnTemplateInsert) (DatabaseColumnTemplate, error) {
	indexUpdate := db.db.NewUpdate().
		Model((*DatabaseColumnTemplate)(nil)).
		Set("index = index+1").
		Where("index >= ?", column.Index).
		Where("board_template = ?", column.BoardTemplate)

	var c DatabaseColumnTemplate
	_, err := db.db.NewInsert().
		Model(&column).
		With("indexUpdate", indexUpdate).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", db, identifiers.BoardTemplateIdentifier, column.BoardTemplate), &c)

	return c, err
}

// GetColumnTemplate returns the column template for the specified id.
func (db *DB) Get(ctx context.Context, board, id uuid.UUID) (DatabaseColumnTemplate, error) {
	var column DatabaseColumnTemplate
	err := db.db.NewSelect().
		Model(&column).
		Where("board_template = ?", board).
		Where("id = ?", id).
		Scan(ctx)

	return column, err
}

func (db *DB) GetAll(ctx context.Context, board uuid.UUID) ([]DatabaseColumnTemplate, error) {
	var columns []DatabaseColumnTemplate
	err := db.db.NewSelect().
		Model(&columns).
		Where("board_template = ?", board).
		Order("index ASC").
		Scan(ctx)

	return columns, err
}

func (db *DB) GetIndex(ctx context.Context, board uuid.UUID) (int, error) {
	index, err := db.db.NewSelect().
		Model((*DatabaseColumnTemplate)(nil)).
		Where("board_template = ?", board).
		Count(ctx)

	return int(index), err
}

// UpdateColumnTemplate updates the column template  and re-orders all indices of the column templates if necessary.
// Only a column of the given board template is changed; otherwise sql.ErrNoRows is returned and nothing changes.
func (db *DB) Update(ctx context.Context, column DatabaseColumnTemplateUpdate) (DatabaseColumnTemplate, error) {
	selectPrevious := db.db.NewSelect().
		Model((*DatabaseColumnTemplate)(nil)).
		Column("board_template", "index").
		Where("id = ?", column.ID).
		Where("board_template = ?", column.BoardTemplate)

	maxIndexSelect := db.db.NewSelect().
		Model((*DatabaseColumnTemplate)(nil)).
		Column("index").
		Where("board_template = ?", column.BoardTemplate)

	updateOnSmallerIndex := db.db.NewUpdate().
		Model((*DatabaseColumnTemplate)(nil)).
		Column("index").
		Set("index = index+1").
		Where("index < (SELECT index FROM \"selectPrevious\")").
		Where("board_template = ?", column.BoardTemplate).
		Where("(SELECT index FROM \"selectPrevious\") > ?", column.Index).
		Where("index >= ?", column.Index)

	updateOnGreaterIndex := db.db.NewUpdate().
		Model((*DatabaseColumnTemplate)(nil)).
		Column("index").
		Set("index = index-1").
		Where("index > (SELECT index FROM \"selectPrevious\")").
		Where("board_template = ?", column.BoardTemplate).
		Where("(SELECT index FROM \"selectPrevious\") < ?", column.Index).
		Where("index <= ?", column.Index)

	var c DatabaseColumnTemplate
	result, err := db.db.NewUpdate().
		With("selectPrevious", selectPrevious).
		With("maxIndexSelect", maxIndexSelect).
		With("updateOnSmallerIndex", updateOnSmallerIndex).
		With("updateOnGreaterIndex", updateOnGreaterIndex).
		Model(&column).
		Value("index", fmt.Sprintf("LEAST((SELECT COUNT(*) FROM \"maxIndexSelect\")-1, %d)", column.Index)).
		Where("id = ?", column.ID).
		Where("board_template = ?", column.BoardTemplate).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", db, identifiers.BoardTemplateIdentifier, column.BoardTemplate), &c)
	if err != nil {
		return DatabaseColumnTemplate{}, err
	}
	if err := requireAffectedRow(result); err != nil {
		return DatabaseColumnTemplate{}, err
	}

	return c, nil
}

// DeleteColumnTemplate  deletes a column template  and adapts all indices of the other columns.
// Only a column of the given board template is deleted; otherwise sql.ErrNoRows is returned and nothing changes.
func (db *DB) Delete(ctx context.Context, board, column uuid.UUID) error {
	var columns []DatabaseColumnTemplate
	selectPreviousIndex := db.db.NewSelect().
		Model((*DatabaseColumnTemplate)(nil)).
		Column("index", "board_template").
		Where("id = ?", column).
		Where("board_template = ?", board)

	indexUpdate := db.db.NewUpdate().
		With("selectPreviousIndex", selectPreviousIndex).
		Model((*DatabaseColumnTemplate)(nil)).Set("index = index-1").
		Where("board_template = (SELECT board_template from \"selectPreviousIndex\")").
		Where("index >= (SELECT index from \"selectPreviousIndex\")")

	result, err := db.db.NewDelete().
		With("indexUpdate", indexUpdate).
		Model((*DatabaseColumnTemplate)(nil)).
		Where("id = ?", column).
		Where("board_template = ?", board).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", db, identifiers.BoardTemplateIdentifier, board, identifiers.ColumnTemplateIdentifier, column, "Result", &columns), &columns)
	if err != nil {
		return err
	}

	return requireAffectedRow(result)
}

// requireAffectedRow reports sql.ErrNoRows if the statement did not change any row.
func requireAffectedRow(result sql.Result) error {
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// GetBoardTemplateCreator returns the creator of the board template, nil for an instance template,
// and sql.ErrNoRows if the board template does not exist.
func (db *DB) GetBoardTemplateCreator(ctx context.Context, board uuid.UUID) (*uuid.UUID, error) {
	var template struct {
		bun.BaseModel `bun:"table:board_templates"`
		Creator       *uuid.UUID
	}
	err := db.db.NewSelect().
		Model(&template).
		Column("creator").
		Where("id = ?", board).
		Scan(ctx)

	return template.Creator, err
}
