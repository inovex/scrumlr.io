package eventfilter

import (
	"context"
	"errors"
	"sync"

	"uuid"

	"scrumlr.io/server/boards"
	"scrumlr.io/server/columns"
	"scrumlr.io/server/logger"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessions"
)

type noteEventRules struct {
	boardService   boards.BoardService
	sessionService sessions.SessionService
	columnService  columns.ColumnService
}

func NewNoteRuleFilter(boardService boards.BoardService, columnService columns.ColumnService, sessionService sessions.SessionService) FilterRule {
	filterRule := new(noteEventRules)
	filterRule.boardService = boardService
	filterRule.columnService = columnService
	filterRule.sessionService = sessionService

	return filterRule
}

func (noteRules *noteEventRules) Supports(ctx context.Context, eventType realtime.BoardEventType) bool {
	switch eventType {
	case realtime.BoardEventNotesUpdated, realtime.BoardEventNotesSync:
		return true
	default:
		return false
	}
}

func (noteRules *noteEventRules) Prepare(ctx context.Context, event *realtime.BoardEvent, boardId uuid.UUID) UserFilter {
	log := logger.FromContext(ctx)

	switch event.Type {
	case realtime.BoardEventNotesUpdated, realtime.BoardEventNotesSync:
	default:
		return func(uuid.UUID) (*realtime.BoardEvent, error) {
			return nil, errors.New("event not supported")
		}
	}

	session := boardSessions(ctx, noteRules.sessionService, boardId)
	visibleColumnIds := visibleColumns(ctx, noteRules.columnService, boardId)
	board := board(ctx, noteRules.boardService, boardId)

	eventNotes := sync.OnceValues(func() (notes.NoteSlice, error) {
		return notes.UnmarshallNoteData(event.Data)
	})

	return func(userId uuid.UUID) (*realtime.BoardEvent, error) {
		session, err := session(userId)
		if err != nil {
			return nil, err
		}

		if session.Role.CanSeeHiddenColumns() {
			return event, nil
		}

		eventNotes, err := eventNotes()
		if err != nil {
			log.Errorw("unable to parse notesUpdated or eventNotesSync in event filter", "err", err)
			return nil, err
		}

		visibleColumnIds, err := visibleColumnIds()
		if err != nil {
			log.Errorw("unable to get columns to filter notes in event filter", "err", err)
			return nil, err
		}

		board, err := board()
		if err != nil {
			log.Errorw("unable to get board", "err", err)
			return nil, err
		}

		// filtering hides the authors in place, so every user gets its own copy of the notes
		userNotes := make(notes.NoteSlice, 0, len(eventNotes))
		for _, note := range eventNotes {
			userNote := *note
			userNotes = append(userNotes, &userNote)
		}

		filteredNotes := userNotes.FilterNotesByBoardSettingsOrAuthorInformation(userId, board.ShowNotesOfOtherUsers, board.ShowAuthors, visibleColumnIds)

		return &realtime.BoardEvent{
			Type: event.Type,
			Data: filteredNotes,
		}, nil
	}
}
