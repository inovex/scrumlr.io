package notes

import (
	"context"
	"database/sql"

	"uuid"

	"github.com/uptrace/bun"
	"scrumlr.io/server/common"
	"scrumlr.io/server/identifiers"
)

type DB struct {
	db     *bun.DB
	cipher NoteTextCipher
}

// NewNotesDatabase stores and reads note texts as plaintext or ciphertext, depending on the mode of the cipher. The
// cipher is required, also in mode off (PlaintextCipher), so a missing key service never means plaintext.
func NewNotesDatabase(database *bun.DB, cipher NoteTextCipher) NotesDatabase {
	if cipher == nil {
		panic("notes: a note text cipher is required to store note texts")
	}
	db := new(DB)
	db.db = database
	db.cipher = cipher
	return db
}

func (d *DB) CreateNote(ctx context.Context, insert DatabaseNoteInsert) (DatabaseNote, error) {
	id := uuid.New()
	text, err := d.storeText(ctx, insert.Board, id, insert.Text)
	if err != nil {
		return DatabaseNote{}, err
	}

	var row databaseNoteRow
	_, err = d.db.NewInsert().
		Model(&databaseNoteWrite{ID: id, Author: insert.Author, Board: insert.Board, Column: insert.Column, Text: text.Text, TextEnc: text.TextEnc, TextLength: text.Length}).
		Value("rank", "coalesce((SELECT COUNT(*) as rank FROM notes WHERE board = ? AND \"column\" = ? AND stack IS NULL), 0)", insert.Board, insert.Column).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", d, identifiers.BoardIdentifier, insert.Board), &row)
	if err != nil {
		return DatabaseNote{}, err
	}

	return row.note(insert.Text), nil
}

func (d *DB) ImportNote(ctx context.Context, insert DatabaseNoteImport) (DatabaseNote, error) {
	id := uuid.New()
	text, err := d.storeText(ctx, insert.Board, id, insert.Text)
	if err != nil {
		return DatabaseNote{}, err
	}

	write := databaseNoteWrite{ID: id, Author: insert.Author, Board: insert.Board, Text: text.Text, TextEnc: text.TextEnc, TextLength: text.Length}
	if insert.Position != nil {
		write.Column = insert.Position.Column
		write.Rank = insert.Position.Rank
		write.Stack = insert.Position.Stack
	}

	var row databaseNoteRow
	_, err = d.db.NewInsert().
		Model(&write).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", d, identifiers.BoardIdentifier, insert.Board), &row)
	if err != nil {
		return DatabaseNote{}, err
	}

	return row.note(insert.Text), nil
}

func (d *DB) Get(ctx context.Context, id uuid.UUID) (DatabaseNote, error) {
	var row databaseNoteRow
	err := d.db.NewSelect().
		Model(&row).
		Where("id = ?", id).
		Scan(ctx)
	if err != nil {
		return DatabaseNote{}, err
	}

	return d.toNote(ctx, row)
}

func (d *DB) GetAll(ctx context.Context, board uuid.UUID, columns ...uuid.UUID) ([]DatabaseNote, error) {
	var rows []databaseNoteRow
	query := d.db.NewSelect().
		Model(&rows).
		Where("board = ?", board)

	if len(columns) > 0 {
		query = query.Where("\"column\" IN (?)", bun.List(columns))
	}

	err := query.
		OrderExpr("\"column\", stack DESC, rank DESC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return d.toNotes(ctx, rows)
}

func (d *DB) GetChildNotes(ctx context.Context, parentNote uuid.UUID) ([]DatabaseNote, error) {
	var rows []databaseNoteRow
	err := d.db.NewSelect().
		Model(&rows).
		Where("stack = ?", parentNote).
		Order("rank ASC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return d.toNotes(ctx, rows)
}

func (d *DB) UpdateNote(ctx context.Context, caller uuid.UUID, update DatabaseNoteUpdate) (DatabaseNote, error) {
	var note DatabaseNote
	var err error

	var text *storedText
	if update.Text != nil {
		stored, err := d.storeText(ctx, update.Board, update.ID, *update.Text)
		if err != nil {
			return DatabaseNote{}, err
		}
		text = &stored
	}

	if update.Text != nil && update.Position == nil {
		note, err = d.updateNoteText(ctx, update, *text)
	} else if update.Position != nil {
		if update.Position.Stack == nil {
			note, err = d.updateNoteWithoutStack(ctx, update, text)
		} else {
			note, err = d.updateNoteWithStack(ctx, update, text)
		}
	}

	return note, err
}

// setText sets the stored text of a note: plaintext or ciphertext, the other column NULL, and its length.
func setText(query *bun.UpdateQuery, text storedText) *bun.UpdateQuery {
	return query.
		Set("text = ?", text.Text).
		Set("text_enc = ?", text.TextEnc).
		Set("text_length = ?", text.Length)
}

// updatedNote returns the note an update returned; a text set by the update is known and not opened again.
func (d *DB) updatedNote(ctx context.Context, rows []databaseNoteRow, err error, update DatabaseNoteUpdate) (DatabaseNote, error) {
	if err != nil {
		return DatabaseNote{}, err
	}
	if len(rows) == 0 {
		return DatabaseNote{}, sql.ErrNoRows
	}
	if update.Text != nil {
		return rows[0].note(*update.Text), nil
	}
	return d.toNote(ctx, rows[0])
}

func (d *DB) DeleteNote(ctx context.Context, caller uuid.UUID, boardID uuid.UUID, id uuid.UUID, deleteStack bool) error {
	previous := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		Where("id = ?", id).
		Where("board = ?", boardID)

	children := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		Where("stack = ?", id)

	updateBoard := d.db.NewUpdate().
		Model((*common.DatabaseBoard)(nil)).
		Set("shared_note = null").
		Where("id = ? AND shared_note = ?", boardID, id)

	updateRanks := d.db.NewUpdate().
		With("previous", previous).
		With("children", children).
		Model((*DatabaseNote)(nil)).Set("rank = rank-1").
		Where("board = ?", boardID).
		Where("\"column\" = (SELECT \"column\" FROM previous)").
		WhereGroup(" AND ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
			return q.
				Where("rank > (SELECT rank FROM previous)").
				WhereGroup(" AND ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
					return q.
						WhereGroup(" OR ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
							return q.
								Where("(?) IS FALSE", deleteStack).
								Where("(SELECT stack FROM previous) IS NULL").
								Where("NOT EXISTS (?)", children).
								Where("stack IS NULL")
						}).
						WhereGroup(" OR ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
							return q.
								Where("(?) IS FALSE", deleteStack).
								Where("(SELECT stack FROM previous) IS NOT NULL").
								Where("stack = (SELECT stack FROM previous)")
						}).
						WhereGroup(" OR ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
							return q.
								Where("(?) IS TRUE", deleteStack).
								Where("stack IS NULL")
						})
				})
		})

	// the deleted row is not read: its text is not needed, so a ciphertext is not opened
	var notes []databaseNoteRow

	if deleteStack {
		_, err := d.db.NewDelete().
			With("update_board", updateBoard).
			With("update_ranks", updateRanks).
			Model((*DatabaseNote)(nil)).Where("id = ?", id).
			Where("board = ?", boardID).
			Returning("*").
			Exec(common.ContextWithValues(ctx, "Database", d, identifiers.BoardIdentifier, boardID, identifiers.NoteIdentifier, id, identifiers.UserIdentifier, caller, "DeleteStack", deleteStack, "Result", &notes), &notes)

		return err
	}

	nextParentSelect := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		Where("stack = ?", id).
		Where("rank = (SELECT MAX(rank) FROM notes WHERE stack = ?)", id).
		Limit((1))

	updateStackRefs := d.db.NewUpdate().
		With("next_parent", nextParentSelect).
		Model((*DatabaseNote)(nil)).Set("stack = (SELECT id FROM next_parent)").
		Where("board = ?", boardID).
		Where("stack = ?", id)

	updateNextParentStackId := d.db.NewUpdate().
		With("previous", previous).
		With("next_parent", nextParentSelect).
		Model((*DatabaseNote)(nil)).
		Set("stack = null").
		Set("rank = (SELECT rank FROM previous)").
		Where("id = (SELECT id FROM next_parent)")

	_, err := d.db.NewDelete().
		With("update_board", updateBoard).
		With("update_ranks", updateRanks).
		With("update_stackrefs", updateStackRefs).
		With("update_parentStackId", updateNextParentStackId).
		Model((*DatabaseNote)(nil)).
		Where("id = ?", id).
		Where("board = ?", boardID).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", d, identifiers.BoardIdentifier, boardID, identifiers.NoteIdentifier, id, identifiers.UserIdentifier, caller, "DeleteStack", deleteStack, "Result", &notes), &notes)

	return err
}

func (d *DB) updateNoteText(ctx context.Context, update DatabaseNoteUpdate, text storedText) (DatabaseNote, error) {
	var rows []databaseNoteRow
	_, err := setText(d.db.NewUpdate().Model((*databaseNoteRow)(nil)), text).
		Set("edited = ?", update.Edited).
		Where("id = ?", update.ID).
		Where("board = ?", update.Board).
		Returning("*").
		Exec(common.ContextWithValues(ctx, "Database", d, identifiers.BoardIdentifier, update.Board), &rows)

	return d.updatedNote(ctx, rows, err, update)
}

func (d *DB) updateNoteWithoutStack(ctx context.Context, update DatabaseNoteUpdate, text *storedText) (DatabaseNote, error) {
	// select previous configuration of note to update
	previous := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		Where("id = ?", update.ID).
		Where("board = ?", update.Board)

	// select whether the note is moved into another column or out from a stack. This will change the COUNT(*) of notes to consider
	rankAddition := d.db.NewSelect().
		ColumnExpr("CASE WHEN (SELECT \"column\" FROM previous) <> ? OR (SELECT stack FROM previous) IS NOT NULL THEN 0 ELSE -1 END as max_rank_addition", update.Position.Column)

	// select the max rank allowed for the column of the note
	rankRange := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		ColumnExpr("(COUNT(*) + (SELECT max_rank_addition FROM rank_addition)) as max_rank").
		Where("\"column\" = ?", update.Position.Column).
		Where("board = ?", update.Board).
		Where("stack IS NULL")

	// select the new rank to set based on the preceding queries
	rankSelection := d.db.NewSelect().
		ColumnExpr("LEAST((SELECT max_rank FROM rank_range), ?) as new_rank", update.Position.Rank)

	// make room for this note (shift notes by +1 above the new rank) if this note will be moved into a new column or out of a stack
	updateWhenPreviouslyStackedOrInOtherColumn := d.db.NewUpdate().
		Model((*DatabaseNote)(nil)).
		Set("rank=rank+1").
		Where("(SELECT max_rank_addition FROM rank_addition) = 0").
		Where("\"column\" = ?", update.Position.Column).
		Where("board = ?", update.Board).Where("rank >= (SELECT new_rank FROM rank_selection)")

	// If the note is moved into a new column, decrease the ranks of the notes in the previous column that where above the note
	decreaseRanksInPreviousColumn := d.db.NewUpdate().
		Model((*DatabaseNote)(nil)).
		Set("rank=rank-1").
		Where("\"column\" = (SELECT \"column\" FROM previous)").
		Where("board = ?", update.Board).Where("rank > (SELECT rank FROM previous)").
		Where("stack IS NULL").
		Where("\"column\" <> ?", update.Position.Column)

	// shift notes within column if the new rank is lower than before
	updateWhenNewIsLower := d.db.NewUpdate().
		Model((*DatabaseNote)(nil)).
		Set("rank=rank+1").
		Where("(SELECT max_rank_addition FROM rank_addition) = -1").
		Where("(SELECT new_rank FROM rank_selection) < (SELECT rank FROM previous)").
		Where("\"column\" = ?", update.Position.Column).
		Where("board = ?", update.Board).
		Where("rank >= (SELECT new_rank FROM rank_selection)").
		Where("rank < (SELECT rank FROM previous)").
		Where("stack IS NULL")

	// shift notes within column if the new rank is higher than before
	updateWhenNewIsHigher := d.db.NewUpdate().
		Model((*DatabaseNote)(nil)).
		Set("rank=rank-1").
		Where("(SELECT max_rank_addition FROM rank_addition) = -1").
		Where("(SELECT new_rank FROM rank_selection) > (SELECT rank FROM previous)").
		Where("\"column\" = ?", update.Position.Column).
		Where("board = ?", update.Board).
		Where("rank <= (SELECT new_rank FROM rank_selection)").
		Where("rank > (SELECT rank FROM previous)").
		Where("stack IS NULL")

	// update column of child notes
	updateChildNotes := d.db.NewUpdate().
		Model((*DatabaseNote)(nil)).
		Set("\"column\" = ?", update.Position.Column).
		Where("stack = ?", update.ID)

	query := d.db.NewUpdate().
		Model(&update).
		With("previous", previous).
		With("rank_addition", rankAddition).
		With("rank_range", rankRange).
		With("rank_selection", rankSelection).
		With("decrease_rank", decreaseRanksInPreviousColumn).
		With("update_when_previously_stacked_or_in_other_column", updateWhenPreviouslyStackedOrInOtherColumn).
		With("update_when_new_is_lower", updateWhenNewIsLower).
		With("update_when_new_is_higher", updateWhenNewIsHigher).
		With("update_child_notes", updateChildNotes).
		Set("\"column\" = ?", update.Position.Column).
		Set("\"stack\" = ?", update.Position.Stack).
		Set("rank = (SELECT new_rank FROM rank_selection)").
		Where("id = ?", update.ID).
		Where("board = ?", update.Board).
		Returning("*")
	if text != nil {
		query = setText(query, *text)
	}

	var rows []databaseNoteRow
	_, err := query.Exec(common.ContextWithValues(ctx, "Database", d, identifiers.BoardIdentifier, update.Board), &rows)

	return d.updatedNote(ctx, rows, err, update)
}

func (d *DB) updateNoteWithStack(ctx context.Context, update DatabaseNoteUpdate, text *storedText) (DatabaseNote, error) {
	// select previous configuration of note to update
	previous := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		Where("id = ?", update.ID).
		Where("board = ?", update.Board)

	// select previous configuration of stack target
	stackTarget := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		Where("id = ?", update.Position.Stack).
		Where("board = ?", update.Board)

	// check whether this note should be updated
	updateCheck := d.db.
		NewSelect().
		ColumnExpr("CASE WHEN (SELECT \"stack\" FROM previous) IS NOT NULL AND (SELECT \"stack\" FROM previous) <> ? THEN true WHEN (SELECT \"stack\" FROM previous) IS NULL THEN true ELSE false END as is_new_in_stack", update.Position.Stack).
		ColumnExpr("CASE WHEN (SELECT \"stack\" FROM previous) = ? AND (SELECT \"rank\" FROM previous) <> ? THEN true ELSE false END as is_same_stack", update.Position.Stack, update.Position.Rank).
		ColumnExpr("CASE WHEN (SELECT \"stack\" FROM stack_target) = ? THEN true ELSE false END as is_stack_swap", update.ID).
		ColumnExpr("CASE WHEN (SELECT \"column\" FROM notes WHERE id = ?) = ? THEN true ELSE false END as valid_update", update.Position.Stack, update.Position.Column)

	// select the children of the note to update
	children := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		Column("*").
		ColumnExpr("row_number() over (ORDER BY rank DESC) as index").
		Where("stack = ?", update.ID)

	// select the new rank for the note based on the limits of the ranks pre-existing
	rankSelection := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		ColumnExpr("CASE "+
			"WHEN (SELECT is_stack_swap FROM update_check) THEN (SELECT rank FROM stack_target) "+
			"WHEN (SELECT is_same_stack FROM update_check) THEN LEAST((SELECT COUNT(*) FROM notes WHERE \"stack\" = ?)-1, ?) "+
			"WHEN (SELECT is_new_in_stack FROM update_check) THEN COUNT(*) + (SELECT COUNT(*) FROM children) "+
			"ELSE (SELECT rank FROM previous) END as new_rank", update.Position.Stack, update.Position.Rank).
		Where("\"column\" = ?", update.Position.Column).
		Where("board = ?", update.Board).
		Where("stack = ?", update.Position.Stack)

	// shift notes within stack if the new rank is lower than before
	updateWhenNewIsLower := d.db.NewUpdate().
		Model((*DatabaseNote)(nil)).
		Set("rank=rank+1").
		Where("(SELECT is_same_stack FROM update_check)").
		Where("(SELECT new_rank FROM rank_selection) < (SELECT rank FROM previous)").
		Where("\"stack\" = ?", update.Position.Stack).
		Where("board = ?", update.Board).
		Where("rank >= (SELECT new_rank FROM rank_selection)").
		Where("rank < (SELECT rank FROM previous)")

	// shift notes within stack if the new rank is higher than before
	updateWhenNewIsHigher := d.db.NewUpdate().
		Model((*DatabaseNote)(nil)).
		Set("rank=rank-1").
		Where("(SELECT is_same_stack FROM update_check)").
		Where("(SELECT new_rank FROM rank_selection) > (SELECT rank FROM previous)").
		Where("\"stack\" = ?", update.Position.Stack).
		Where("board = ?", update.Board).
		Where("rank <= (SELECT new_rank FROM rank_selection)").
		Where("rank > (SELECT rank FROM previous)")

	// update the ranks of other notes if this note is moved freshly into a new stack
	updateWhenPreviouslyNotInStack := d.db.NewUpdate().
		Model((*DatabaseNote)(nil)).
		Set("rank=rank-1").
		Where("(SELECT is_new_in_stack FROM update_check)").
		Where("NOT (SELECT is_stack_swap FROM update_check)").
		Where("(SELECT valid_update FROM update_check)").
		Where("board = ?", update.Board).
		Where("\"column\" = (SELECT \"column\" FROM previous)").
		Where("rank >= (SELECT rank FROM previous)").
		WhereGroup(" AND ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
			return q.
				WhereGroup(" OR ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
					return q.
						Where("(SELECT stack FROM previous) IS NULL").
						Where("stack IS NULL")
				}).
				WhereGroup(" OR ", func(q *bun.UpdateQuery) *bun.UpdateQuery {
					return q.
						Where("(SELECT stack FROM previous) IS NOT NULL").
						Where("stack = (SELECT stack FROM previous)")
				})
		})

	// update the stack and rank of the children of the note to update, so that it matches the new configuration
	updateChildren := d.db.NewUpdate().
		TableExpr("notes as n").
		TableExpr("children as c").
		Set("stack = ?", update.Position.Stack).
		Set("rank = (SELECT new_rank FROM rank_selection) - c.index").
		Set("\"column\" = ?", update.Position.Column).
		Where("(SELECT valid_update FROM update_check)").
		Where("(SELECT is_new_in_stack FROM update_check)").
		Where("NOT (SELECT is_stack_swap FROM update_check)").
		Where("n.id = c.id")

	// update the stack and rank of the children of the note to update, so that it matches the new configuration
	updateChildrenInSwap := d.db.NewUpdate().
		TableExpr("notes as n").
		TableExpr("children as c").
		Set("stack = ?", update.Position.Stack).
		Set("\"column\" = ?", update.Position.Column).
		Where("(SELECT valid_update FROM update_check)").
		Where("(SELECT is_stack_swap FROM update_check)").
		Where("n.id = c.id")

	// update new stack root
	updateSwapNote := d.db.NewUpdate().Model((*DatabaseNote)(nil)).
		Set("rank = (SELECT rank FROM previous)").
		Set("stack = ?", nil).
		Where("(SELECT valid_update FROM update_check)").
		Where("(SELECT is_stack_swap FROM update_check)").
		Where("id = (SELECT id FROM stack_target)").
		Where("board = ?", update.Board)

	query := d.db.NewUpdate().Model(&update).
		With("previous", previous).
		With("stack_target", stackTarget).
		With("update_check", updateCheck).
		With("children", children).
		With("rank_selection", rankSelection).
		With("update_lower", updateWhenNewIsLower).
		With("update_higher", updateWhenNewIsHigher).
		With("update_when_previously_not_in_stack", updateWhenPreviouslyNotInStack).
		With("update_children", updateChildren).
		With("update_children_in_swap", updateChildrenInSwap).
		With("update_stack_target", updateSwapNote).
		Set("\"column\" = ?", update.Position.Column).
		Set("stack = ?", update.Position.Stack).
		Set("rank = (SELECT new_rank FROM rank_selection)").
		Where("(SELECT valid_update FROM update_check)").
		Where("id = ?", update.ID).
		Where("board = ?", update.Board).
		Returning("*")
	if text != nil {
		query = setText(query, *text)
	}

	var rows []databaseNoteRow
	_, err := query.Exec(common.ContextWithValues(ctx, "Database", d, identifiers.BoardIdentifier, update.Board), &rows)

	return d.updatedNote(ctx, rows, err, update)
}

func (d *DB) GetStack(ctx context.Context, noteID uuid.UUID) ([]DatabaseNote, error) {
	var rows []databaseNoteRow
	err := d.db.NewSelect().
		Model(&rows).
		Where("id = ?", noteID).
		WhereOr("stack = ?", noteID).
		OrderExpr("rank ASC NULLS FIRST").
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return d.toNotes(ctx, rows)
}

func (d *DB) GetPrecondition(ctx context.Context, id uuid.UUID, board uuid.UUID, caller uuid.UUID) (Precondition, error) {
	var precondition Precondition
	boardSelect := d.db.NewSelect().
		Model((*common.DatabaseBoard)(nil)).
		Column("allow_stacking").
		Where("id = ?", board)

	sessionSelect := d.db.NewSelect().
		Model((*common.DatabaseBoardSession)(nil)).
		Column("role").
		Where("\"user\" = ?", caller).
		Where("board = ?", board)

	noteSelect := d.db.NewSelect().
		Model((*DatabaseNote)(nil)).
		Column("author").
		Where("id = ?", id).
		Where("board = ?", board)

	err := d.db.NewSelect().
		ColumnExpr("(?) AS stacking_allowed", boardSelect).
		ColumnExpr("(?) AS caller_role", sessionSelect).
		ColumnExpr("(?) as author", noteSelect).
		Scan(ctx, &precondition)

	return precondition, err
}

func (d *DB) GetByUserAndBoard(ctx context.Context, user uuid.UUID, board uuid.UUID) ([]DatabaseNote, error) {
	var rows []databaseNoteRow
	err := d.db.NewSelect().
		Model(&rows).
		Where("note.board = ?", board).
		Where("note.author = ?", user).
		Scan(ctx)
	if err != nil {
		return nil, err
	}

	return d.toNotes(ctx, rows)
}
