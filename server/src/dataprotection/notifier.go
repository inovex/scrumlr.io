package dataprotection

import (
	"context"
	"errors"
	"fmt"

	"uuid"

	"scrumlr.io/server/boards"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessions"
)

// Notifier tells the clients of a board about a change made by an admin. It is called after the commit only.
type Notifier interface {
	// BoardDeleted sends BOARD_DELETED to the board.
	BoardDeleted(ctx context.Context, boardID uuid.UUID) error
	// BoardContentsChanged sends NOTES_SYNC with all notes, then PARTICIPANTS_UPDATED with all sessions of the board.
	BoardContentsChanged(ctx context.Context, boardID uuid.UUID) error
	// ParticipantsChanged sends PARTICIPANTS_UPDATED with all sessions of the board.
	ParticipantsChanged(ctx context.Context, boardID uuid.UUID) error
	// BoardUpdated sends BOARD_UPDATED with the board, e.g. after its shared note was released.
	BoardUpdated(ctx context.Context, boardID uuid.UUID) error
}

// BoardReader reads a board as sent to its clients (boards.BoardService).
type BoardReader interface {
	Get(ctx context.Context, id uuid.UUID) (*boards.Board, error)
}

type notifier struct {
	broker   *realtime.Broker
	boards   BoardReader
	notes    notes.NotesService
	sessions sessions.SessionService
}

// NewNotifier returns the Notifier broadcasting on the broker with the current board, notes and sessions.
func NewNotifier(broker *realtime.Broker, boards BoardReader, notes notes.NotesService, sessions sessions.SessionService) Notifier {
	return &notifier{broker: broker, boards: boards, notes: notes, sessions: sessions}
}

func (n *notifier) BoardDeleted(ctx context.Context, boardID uuid.UUID) error {
	return n.broker.BroadcastToBoard(ctx, boardID, realtime.BoardEvent{Type: realtime.BoardEventBoardDeleted})
}

// BoardContentsChanged sends all notes, like a changed session does; the event filter hides notes per client. The
// participants are sent even if the notes cannot be read, so the deleted user disappears for everybody.
func (n *notifier) BoardContentsChanged(ctx context.Context, boardID uuid.UUID) error {
	var notesErr error
	boardNotes, err := n.notes.GetAll(ctx, boardID)
	if err != nil {
		notesErr = fmt.Errorf("unable to read the notes of board %s: %w", boardID, err)
	} else if err := n.broker.BroadcastToBoard(ctx, boardID, realtime.BoardEvent{Type: realtime.BoardEventNotesSync, Data: boardNotes}); err != nil {
		notesErr = fmt.Errorf("unable to send the notes of board %s: %w", boardID, err)
	}
	return errors.Join(notesErr, n.ParticipantsChanged(ctx, boardID))
}

func (n *notifier) ParticipantsChanged(ctx context.Context, boardID uuid.UUID) error {
	boardSessions, err := n.sessions.GetAll(ctx, boardID, sessions.BoardSessionFilter{})
	if err != nil {
		return fmt.Errorf("unable to read the participants of board %s: %w", boardID, err)
	}
	if err := n.broker.BroadcastToBoard(ctx, boardID, realtime.BoardEvent{Type: realtime.BoardEventParticipantsUpdated, Data: boardSessions}); err != nil {
		return fmt.Errorf("unable to send the participants of board %s: %w", boardID, err)
	}
	return nil
}

func (n *notifier) BoardUpdated(ctx context.Context, boardID uuid.UUID) error {
	board, err := n.boards.Get(ctx, boardID)
	if err != nil {
		return fmt.Errorf("unable to read board %s: %w", boardID, err)
	}
	if err := n.broker.BroadcastToBoard(ctx, boardID, realtime.BoardEvent{Type: realtime.BoardEventBoardUpdated, Data: board}); err != nil {
		return fmt.Errorf("unable to send board %s: %w", boardID, err)
	}
	return nil
}
