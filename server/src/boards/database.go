package boards

import (
	"context"
	"time"

	"scrumlr.io/server/timeprovider"
	"scrumlr.io/server/votings"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
)

type DB struct {
	db    *bun.DB
	clock timeprovider.TimeProvider
}

func NewBoardDatabase(database *bun.DB, clock timeprovider.TimeProvider) BoardDatabase {
	db := new(DB)
	db.db = database
	db.clock = clock

	return db
}

func (d *DB) CreateBoard(ctx context.Context, board DatabaseBoardInsert) (DatabaseBoard, error) {
	var b DatabaseBoard
	_, err := d.db.NewInsert().
		Model(&board).
		Returning("*").
		Exec(ctx, &b)

	return b, err
}

func (d *DB) UpdateBoardTimer(ctx context.Context, update DatabaseBoardTimerUpdate) (DatabaseBoard, error) {
	var board DatabaseBoard
	_, err := d.db.NewUpdate().
		Model(&update).
		Column("timer_start", "timer_end").
		Where("id = ?", update.ID).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", d, "Result", &board), &board)

	return board, err
}

func (d *DB) UpdateBoard(ctx context.Context, update DatabaseBoardUpdate) (DatabaseBoard, error) {
	query := d.db.NewUpdate().
		Model(&update)

	var columns []string

	if !update.LastModifiedAt.IsZero() {
		columns = append(columns, "last_modified_at")
	}

	if update.TimerStart != nil {
		columns = append(columns, "timer_start")
	}
	if update.TimerEnd != nil {
		columns = append(columns, "timer_end")
	}
	if update.SharedNote != nil {
		columns = append(columns, "shared_note")
	} else if update.ClearSharedNote {
		query.Set("shared_note = NULL")
	}
	if update.Name != nil {
		columns = append(columns, "name")
	}
	if update.Description != nil {
		columns = append(columns, "description")
	}
	if update.AccessPolicy != nil {
		columns = append(columns, "access_policy", "passphrase", "salt")
	}
	if update.ShowAuthors != nil {
		columns = append(columns, "show_authors")
	}
	if update.ShowNotesOfOtherUsers != nil {
		columns = append(columns, "show_notes_of_other_users")
	}
	if update.ShowNoteReactions != nil {
		columns = append(columns, "show_note_reactions")
	}
	if update.AllowStacking != nil {
		columns = append(columns, "allow_stacking")
	}
	if update.IsLocked != nil {
		columns = append(columns, "is_locked")
	}

	// Without any column or SET clause bun would write every field of the model and
	// reset all board settings to their defaults, so an empty update is a no-op.
	if len(columns) == 0 && !update.ClearSharedNote && update.ShowVoting == nil {
		return d.GetBoard(ctx, update.ID)
	}
	if len(columns) > 0 {
		query.Column(columns...)
	}

	var board DatabaseBoard
	var err error
	if update.ShowVoting != nil {
		votingQuery := d.db.NewSelect().
			Model((*common.DatabaseVoting)(nil)).
			Column("id").
			Where("board = ?", update.ID).
			Where("id = ?", *update.ShowVoting).
			Where("status = ?", votings.Closed)

		_, err = query.
			With("voting", votingQuery).
			With("rankUpdate", common.GetRankUpdateQueryForClosedVoting(d.db, "voting")).
			Set("show_voting = (SELECT \"id\" FROM \"voting\")").
			Where("id = ?", update.ID).
			Returning("*").
			Exec(common.ContextWithValues(ctx, "Database", d, "Result", &board), &board)
	} else {
		_, err = query.
			Where("id = ?", update.ID).
			Returning("*").
			Exec(common.ContextWithValues(ctx, "Database", d, "Result", &board), &board)
	}

	return board, err

}

func (d *DB) UpdateBoardPassphrase(ctx context.Context, update DatabaseBoardPassphraseUpdate) (DatabaseBoard, error) {
	var board DatabaseBoard

	_, err := d.db.NewUpdate().
		Model(&update).
		Column("passphrase", "salt").
		Where("id = ?", update.ID).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", d, "Result", &board), &board)

	return board, err
}

func (d *DB) DeleteBoard(ctx context.Context, id uuid.UUID) error {
	_, err := d.db.NewDelete().
		Model((*DatabaseBoard)(nil)).
		Where("id = ?", id).
		Exec(common.ContextWithValues(ctx, "Database", d, identifiers.BoardIdentifier, id))

	return err
}

func (d *DB) GetBoard(ctx context.Context, id uuid.UUID) (DatabaseBoard, error) {
	var board DatabaseBoard
	err := d.db.NewSelect().
		Model(&board).
		Where("id = ?", id).
		Scan(ctx)

	return board, err
}

func (d *DB) GetBoards(ctx context.Context, userID uuid.UUID) ([]DatabaseBoard, error) {
	var boards []DatabaseBoard
	err := d.db.NewSelect().
		TableExpr("boards AS b").
		ColumnExpr("b.*").
		Join("INNER JOIN board_sessions AS s ON s.board = b.id").
		Where("s.user = ?", userID).
		Scan(ctx, &boards)

	return boards, err
}

func (u *LastModifiedUpdater) UpdateLastModified(ctx context.Context, boardID uuid.UUID, time time.Time) error {
	_, err := u.database.UpdateBoard(ctx, DatabaseBoardUpdate{ID: boardID, LastModifiedAt: time})
	return err
}
