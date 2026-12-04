package websocket

import (
	"context"
	"net/http"
)

type MessageType int

const (
	MessageText   MessageType = 1
	MessageBinary MessageType = 2
)

// StatusCode is the status code of a WebSocket close frame.
type StatusCode int

// StatusAccountDeleted closes the connections of a user whose account was deleted. Clients must not reconnect.
const StatusAccountDeleted StatusCode = 4401

// Connection abstracts a WebSocket connection
type Connection interface {
	WriteJSON(ctx context.Context, data any) error
	Read(ctx context.Context) (MessageType, []byte, error)
	// Close closes the connection with the normal closure status.
	Close(reason string) error
	// CloseWithStatus closes the connection with the given status code.
	CloseWithStatus(code StatusCode, reason string) error
	// ClosedWithStatus reports the status code this side closed the connection with by CloseWithStatus.
	ClosedWithStatus() (StatusCode, bool)
}

type Upgrader interface {
	Accept(w http.ResponseWriter, r *http.Request, checkOrigin bool) (Connection, error)
	IsNormalClose(err error) bool
}
