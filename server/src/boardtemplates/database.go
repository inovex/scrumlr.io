package boardtemplates

import (
	"context"
	"database/sql"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/columntemplates"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
)

type DB struct {
	db *bun.DB
}

func NewBoardTemplateDatabase(database *bun.DB) BoardTemplateDatabase {
	db := new(DB)
	db.db = database

	return db
}

func (db *DB) Create(ctx context.Context, board DatabaseBoardTemplateInsert) (DatabaseBoardTemplate, error) {
	var template DatabaseBoardTemplate
	_, err := db.db.NewInsert().
		Model(&board).
		Returning("*").
		Exec(ctx, &template)

	return template, err
}

func (db *DB) Get(ctx context.Context, id uuid.UUID) (DatabaseBoardTemplate, error) {
	var tBoard DatabaseBoardTemplate

	// Get settings
	err := db.db.NewSelect().
		Model(&tBoard).
		Where("id = ?", id).
		Scan(ctx)

	return tBoard, err
}

func (db *DB) GetAll(ctx context.Context, user uuid.UUID) ([]DatabaseBoardTemplateFull, error) {
	var tBoards []DatabaseBoardTemplate

	err := db.db.NewSelect().
		Model(&tBoards).
		Where("creator = ?", user).
		Order("created_at ASC").
		Scan(ctx)

	if err != nil {
		return []DatabaseBoardTemplateFull{}, err
	}

	var templates []DatabaseBoardTemplateFull
	for _, board := range tBoards {
		var cols []columntemplates.DatabaseColumnTemplate
		err = db.db.NewSelect().
			Model(&cols).
			Where("board_template = ?", board.ID).
			Scan(ctx)

		if err != nil {
			return []DatabaseBoardTemplateFull{}, err
		}

		dbBoardTemplate := DatabaseBoardTemplateFull{
			Template:        board,
			ColumnTemplates: cols,
		}
		templates = append(templates, dbBoardTemplate)
	}

	return templates, err
}

func (db *DB) Update(ctx context.Context, board DatabaseBoardTemplateUpdate) (DatabaseBoardTemplate, error) {
	// General Settings
	querySettings := db.db.NewUpdate().Model(&board)

	if board.Name != nil {
		querySettings.Column("name")
	}

	if board.Description != nil {
		querySettings.Column("description")
	}

	if board.Favourite != nil {
		querySettings.Column("favourite")
	}

	if !board.ModifiedAt.IsZero() {
		querySettings.Column("modified_at")
	}

	var boardTemplate DatabaseBoardTemplate
	_, err := querySettings.
		Where("id = ?", board.ID).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", db, "Result", &boardTemplate), &boardTemplate)

	return boardTemplate, err
}

func (db *DB) Delete(ctx context.Context, templateId uuid.UUID) error {
	_, err := db.db.NewDelete().
		Model((*DatabaseBoardTemplate)(nil)).
		Where("id = ?", templateId).
		Exec(common.ContextWithValues(ctx, "Database", db, identifiers.BoardTemplateIdentifier, templateId))

	return err
}

// GetInstanceTemplates returns all templates without a creator with their columns ordered by index.
func (db *DB) GetInstanceTemplates(ctx context.Context) ([]DatabaseBoardTemplateFull, error) {
	var tBoards []DatabaseBoardTemplate
	err := db.db.NewSelect().
		Model(&tBoards).
		Where("creator IS NULL").
		Order("created_at ASC", "name ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	templates := make([]DatabaseBoardTemplateFull, 0, len(tBoards))
	for _, board := range tBoards {
		cols, err := selectColumns(ctx, db.db, board.ID)
		if err != nil {
			return nil, err
		}
		templates = append(templates, DatabaseBoardTemplateFull{Template: board, ColumnTemplates: cols})
	}
	return templates, nil
}

// databaseInstanceTemplateInsert has no creator, so the template is stored without one.
type databaseInstanceTemplateInsert struct {
	bun.BaseModel `bun:"table:board_templates"`
	Name          string
	Description   string
	Favourite     bool
}

// CreateInstanceTemplate stores a template without creator and its columns in one transaction.
func (db *DB) CreateInstanceTemplate(ctx context.Context, template DatabaseInstanceTemplate) (DatabaseBoardTemplateFull, error) {
	var result DatabaseBoardTemplateFull
	err := db.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		insert := databaseInstanceTemplateInsert{Name: template.Name, Description: template.Description}
		if _, err := tx.NewInsert().Model(&insert).Returning("*").Exec(ctx, &result.Template); err != nil {
			return err
		}

		columns, err := insertColumns(ctx, tx, result.Template.ID, template.Columns)
		result.ColumnTemplates = columns
		return err
	})
	if err != nil {
		return DatabaseBoardTemplateFull{}, err
	}
	return result, nil
}

// ReplaceInstanceTemplate replaces name, description and all columns of a template without creator in one
// transaction. Returns sql.ErrNoRows if no such template exists.
func (db *DB) ReplaceInstanceTemplate(ctx context.Context, id uuid.UUID, template DatabaseInstanceTemplate) (DatabaseBoardTemplateFull, error) {
	var result DatabaseBoardTemplateFull
	err := db.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		res, err := tx.NewUpdate().
			Model((*DatabaseBoardTemplate)(nil)).
			Set("name = ?", template.Name).
			Set("description = ?", template.Description).
			Set("modified_at = now()").
			Where("id = ?", id).
			Where("creator IS NULL").
			Returning("*").
			Exec(ctx, &result.Template)
		if err != nil {
			return err
		}
		if affected, err := res.RowsAffected(); err != nil {
			return err
		} else if affected == 0 {
			return sql.ErrNoRows
		}

		if _, err := tx.NewDelete().
			Model((*columntemplates.DatabaseColumnTemplate)(nil)).
			Where("board_template = ?", id).
			Exec(ctx); err != nil {
			return err
		}

		columns, err := insertColumns(ctx, tx, id, template.Columns)
		result.ColumnTemplates = columns
		return err
	})
	if err != nil {
		return DatabaseBoardTemplateFull{}, err
	}
	return result, nil
}

func insertColumns(ctx context.Context, tx bun.Tx, board uuid.UUID, columns []columntemplates.DatabaseColumnTemplateInsert) ([]columntemplates.DatabaseColumnTemplate, error) {
	for i, column := range columns {
		column.BoardTemplate = board
		if column.Visible == nil {
			column.Visible = new(false)
		}
		if column.Index == nil {
			column.Index = new(i)
		}
		if _, err := tx.NewInsert().Model(&column).Exec(ctx); err != nil {
			return nil, err
		}
	}
	return selectColumns(ctx, tx, board)
}

func selectColumns(ctx context.Context, db bun.IDB, board uuid.UUID) ([]columntemplates.DatabaseColumnTemplate, error) {
	var cols []columntemplates.DatabaseColumnTemplate
	err := db.NewSelect().
		Model(&cols).
		Where("board_template = ?", board).
		Order("index ASC").
		Scan(ctx)
	return cols, err
}
