package sessions

import (
	"context"
	"fmt"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"pgregory.net/rapid"
	"scrumlr.io/server/columns"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/realtime"
)

type publishedEvent struct {
	subject string
	event   realtime.BoardEvent
}

// newPresenceTestService builds a session service whose database reflects the given
// connection state. connectedBoards are the boards on which the user is connected
// after the update (this is what GetUserBoardSessions(connectedOnly=true) returns).
func newPresenceTestService(t interface {
	mock.TestingT
	Cleanup(func())
}, boardId, userId uuid.UUID, connected bool, connectedBoards []uuid.UUID) (SessionService, *[]publishedEvent) {
	mockSessiondb := NewMockSessionDatabase(t)
	mockSessiondb.EXPECT().Update(mock.Anything, mock.Anything).
		Return(DatabaseBoardSession{Board: boardId, User: userId, Connected: connected}, nil)

	sessions := make([]DatabaseBoardSession, 0, len(connectedBoards))
	for _, b := range connectedBoards {
		sessions = append(sessions, DatabaseBoardSession{Board: b, User: userId, Connected: true})
	}
	mockSessiondb.EXPECT().GetUserBoardSessions(mock.Anything, userId, mock.Anything).
		Return(sessions, nil).Maybe()
	mockSessiondb.EXPECT().Get(mock.Anything, mock.Anything, userId).
		RunAndReturn(func(_ context.Context, b, u uuid.UUID) (DatabaseBoardSession, error) {
			return DatabaseBoardSession{Board: b, User: u, Connected: b != boardId || connected}, nil
		}).Maybe()

	published := &[]publishedEvent{}
	mockBroker := realtime.NewMockClient(t)
	mockBroker.EXPECT().Publish(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, subject string, event any) error {
			*published = append(*published, publishedEvent{subject: subject, event: event.(realtime.BoardEvent)})
			return nil
		}).Maybe()
	broker := new(realtime.Broker)
	broker.Con = mockBroker

	mockColumnService := columns.NewMockColumnService(t)
	mockColumnService.EXPECT().GetAll(mock.Anything, mock.Anything).Return([]*columns.Column{}, nil).Maybe()
	mockNoteService := notes.NewMockNotesService(t)
	mockNoteService.EXPECT().GetAll(mock.Anything, mock.Anything, mock.Anything).Return([]*notes.Note{}, nil).Maybe()

	return NewSessionService(mockSessiondb, broker, mockColumnService, mockNoteService), published
}

func sessionUpdatesFor(published []publishedEvent, boardId uuid.UUID) []*BoardSession {
	var updates []*BoardSession
	for _, p := range published {
		if p.subject == fmt.Sprintf("board.%s", boardId) && p.event.Type == realtime.BoardEventSessionUpdated {
			updates = append(updates, p.event.Data.(*BoardSession))
		}
	}
	return updates
}

// Regression: when a user disconnects, the board session is no longer "connected", so
// it must still be announced on that board, otherwise other participants keep seeing
// the user as online.
func TestDisconnectSession_BroadcastsSessionUpdateToBoardTheUserLeft(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()

	service, published := newPresenceTestService(t, boardId, userId, false, nil)

	err := service.Disconnect(context.Background(), boardId, userId)

	assert.NoError(t, err)
	updates := sessionUpdatesFor(*published, boardId)
	if assert.Len(t, updates, 1) {
		assert.Equal(t, userId, updates[0].UserID)
		assert.False(t, updates[0].Connected)
	}
}

// Property: whatever other boards the user is connected to, a connect or disconnect
// is announced exactly once on the affected board, carrying the new connection state.
func TestConnectionChange_AlwaysAnnouncedExactlyOnceOnAffectedBoard(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		boardId := uuid.New()
		userId := uuid.New()
		connect := rapid.Bool().Draw(rt, "connect")

		otherBoards := make([]uuid.UUID, rapid.IntRange(0, 4).Draw(rt, "otherBoards"))
		for i := range otherBoards {
			otherBoards[i] = uuid.New()
		}
		connectedBoards := append([]uuid.UUID{}, otherBoards...)
		if connect {
			position := rapid.IntRange(0, len(connectedBoards)).Draw(rt, "position")
			connectedBoards = append(connectedBoards[:position], append([]uuid.UUID{boardId}, connectedBoards[position:]...)...)
		}

		service, published := newPresenceTestService(rt, boardId, userId, connect, connectedBoards)

		var err error
		if connect {
			err = service.Connect(context.Background(), boardId, userId)
		} else {
			err = service.Disconnect(context.Background(), boardId, userId)
		}
		if err != nil {
			rt.Fatalf("unexpected error: %v", err)
		}

		updates := sessionUpdatesFor(*published, boardId)
		if len(updates) != 1 {
			rt.Fatalf("expected exactly one SESSION_UPDATED on the affected board, got %d", len(updates))
		}
		if updates[0].Connected != connect {
			rt.Fatalf("announced connected=%v, expected %v", updates[0].Connected, connect)
		}
		for _, other := range otherBoards {
			if got := len(sessionUpdatesFor(*published, other)); got != 1 {
				rt.Fatalf("expected one SESSION_UPDATED on other connected board, got %d", got)
			}
		}
	})
}
