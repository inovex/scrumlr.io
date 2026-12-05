package dataprotection

import (
	"context"

	"uuid"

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
}

type notifier struct {
	broker   *realtime.Broker
	notes    notes.NotesService
	sessions sessions.SessionService
}

// NewNotifier returns the Notifier broadcasting on the broker with the current notes and sessions.
func NewNotifier(broker *realtime.Broker, notes notes.NotesService, sessions sessions.SessionService) Notifier {
	return &notifier{broker: broker, notes: notes, sessions: sessions}
}

func (n *notifier) BoardDeleted(ctx context.Context, boardID uuid.UUID) error {
	return errNotImplemented
}

func (n *notifier) BoardContentsChanged(ctx context.Context, boardID uuid.UUID) error {
	return errNotImplemented
}

func (n *notifier) ParticipantsChanged(ctx context.Context, boardID uuid.UUID) error {
	return errNotImplemented
}
