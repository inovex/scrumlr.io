package events

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"

	"uuid"

	"github.com/stretchr/testify/mock"
	"scrumlr.io/server/identifiers"
	"scrumlr.io/server/notes"
	"scrumlr.io/server/realtime"
	"scrumlr.io/server/sessions"
	"scrumlr.io/server/websocket"
)

func TestOpenBoardSocket_DoesNotDisconnectTheSessionOfADeletedAccount(t *testing.T) {
	boardId := uuid.New()
	userId := uuid.New()

	ctx := context.WithValue(t.Context(), identifiers.BoardIdentifier, boardId)
	ctx = context.WithValue(ctx, identifiers.UserIdentifier, userId)
	request := httptest.NewRequestWithContext(ctx, "GET", "/boards", nil)

	// the connection manager closed the connection because the account was deleted, so reading fails
	connection := websocket.NewMockConnection(t)
	connection.EXPECT().WriteJSON(mock.Anything, &realtime.BoardEvent{Type: realtime.BoardEventInit, Data: boardId}).Return(nil)
	connection.EXPECT().Read(mock.Anything).Return(0, nil, errors.New("connection closed"))
	connection.EXPECT().ClosedWithStatus().Return(websocket.StatusAccountDeleted, true).Maybe()
	connection.EXPECT().Close(mock.Anything).Return(nil).Maybe()

	ws := websocket.NewMockUpgrader(t)
	ws.EXPECT().Accept(mock.Anything, mock.Anything, false).Return(connection, nil)
	ws.EXPECT().IsNormalClose(mock.Anything).Return(false).Maybe()

	// the user does not exist anymore: Disconnect must not be called (the mock fails on an unexpected call)
	sessionService := sessions.NewMockSessionService(t)
	sessionService.EXPECT().Connect(mock.Anything, boardId, userId).Return(nil)

	boardConnection := NewMockBoardConnectionManager(t)
	boardConnection.EXPECT().Register(mock.Anything, connection, boardId, userId).Return(nil)
	boardConnection.EXPECT().Unregister(mock.Anything, boardId, userId).Maybe()

	listener := NewEventListener(ws, false, boardConnection, NewMockSessionRequestConnectionManager(t), sessionService, notes.NewMockNotesService(t))

	listener.OpenBoardSocket(httptest.NewRecorder(), request)
}
