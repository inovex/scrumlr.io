package eventfilter

import (
	"context"
	"errors"
	"sync"

	"uuid"

	"scrumlr.io/server/boards"
	"scrumlr.io/server/columns"
	"scrumlr.io/server/sessions"
)

// boardSessions returns a lookup for the sessions of a board.
// The sessions are loaded on the first lookup and reused afterwards.
func boardSessions(ctx context.Context, sessionService sessions.SessionService, boardId uuid.UUID) func(userId uuid.UUID) (*sessions.BoardSession, error) {
	load := sync.OnceValues(func() (map[uuid.UUID]*sessions.BoardSession, error) {
		boardSessions, err := sessionService.GetAll(ctx, boardId, sessions.BoardSessionFilter{})
		if err != nil {
			return nil, err
		}

		sessionsByUser := make(map[uuid.UUID]*sessions.BoardSession, len(boardSessions))
		for _, session := range boardSessions {
			sessionsByUser[session.UserID] = session
		}

		return sessionsByUser, nil
	})

	return func(userId uuid.UUID) (*sessions.BoardSession, error) {
		sessionsByUser, err := load()
		if err != nil {
			return nil, err
		}

		session, exists := sessionsByUser[userId]
		if !exists {
			return nil, errors.New("session not found")
		}

		return session, nil
	}
}

// visibleColumns returns the ids of the visible columns of a board, loaded on the first call.
func visibleColumns(ctx context.Context, columnService columns.ColumnService, boardId uuid.UUID) func() ([]uuid.UUID, error) {
	return sync.OnceValues(func() ([]uuid.UUID, error) {
		boardColumns, err := columnService.GetAll(ctx, boardId)
		if err != nil {
			return nil, err
		}

		visibleColumnIds := make([]uuid.UUID, 0, len(boardColumns))
		for _, column := range boardColumns {
			if column.Visible {
				visibleColumnIds = append(visibleColumnIds, column.ID)
			}
		}

		return visibleColumnIds, nil
	})
}

// board returns the board, loaded on the first call.
func board(ctx context.Context, boardService boards.BoardService, boardId uuid.UUID) func() (*boards.Board, error) {
	return sync.OnceValues(func() (*boards.Board, error) {
		return boardService.Get(ctx, boardId)
	})
}
