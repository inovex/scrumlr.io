package websocket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// closeFrom starts a server that accepts a websocket and closes it with the given function, and returns the
// server side connection together with the close error the client receives.
func closeFrom(t *testing.T, closeConnection func(connection Connection) error) (Connection, error) {
	t.Helper()

	accepted := make(chan Connection, 1)
	closeResult := make(chan error, 1)
	upgrader := NewWebSocketUpgrader()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connection, err := upgrader.Accept(w, r, false)
		if err != nil {
			closeResult <- err
			return
		}
		accepted <- connection
		closeResult <- closeConnection(connection)
	}))
	t.Cleanup(server.Close)

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()

	client, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	require.NoError(t, err)
	defer func() { _ = client.CloseNow() }()

	_, _, readErr := client.Read(ctx)

	select {
	case err := <-closeResult:
		assert.NoError(t, err, "closing the connection on the server must succeed")
	case <-ctx.Done():
		t.Fatal("the server did not close the connection")
	}

	return <-accepted, readErr
}

func TestWebSocketConnection_CloseWithStatusSendsTheGivenStatusAndReason(t *testing.T) {
	_, readErr := closeFrom(t, func(connection Connection) error {
		return connection.CloseWithStatus(StatusAccountDeleted, "account deleted")
	})

	var closeErr websocket.CloseError
	require.ErrorAs(t, readErr, &closeErr, "the client must receive a close frame")
	assert.Equal(t, websocket.StatusCode(4401), closeErr.Code)
	assert.Equal(t, "account deleted", closeErr.Reason)
}

func TestWebSocketConnection_CloseKeepsTheNormalClosureStatus(t *testing.T) {
	_, readErr := closeFrom(t, func(connection Connection) error {
		return connection.Close("normal close")
	})

	var closeErr websocket.CloseError
	require.ErrorAs(t, readErr, &closeErr)
	assert.Equal(t, websocket.StatusNormalClosure, closeErr.Code)
	assert.Equal(t, "normal close", closeErr.Reason)
}

func TestWebSocketConnection_ClosedWithStatusReportsTheStatusAfterCloseWithStatus(t *testing.T) {
	connection, _ := closeFrom(t, func(connection Connection) error {
		return connection.CloseWithStatus(StatusAccountDeleted, "account deleted")
	})

	code, closed := connection.ClosedWithStatus()
	assert.True(t, closed)
	assert.Equal(t, StatusCode(4401), code)
}

func TestWebSocketConnection_ClosedWithStatusIsFalseForNormallyClosedConnections(t *testing.T) {
	connection, _ := closeFrom(t, func(connection Connection) error {
		return connection.Close("normal close")
	})

	_, closed := connection.ClosedWithStatus()
	assert.False(t, closed, "only CloseWithStatus marks a connection as closed with a status")
}
