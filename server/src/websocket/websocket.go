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

// Connection abstracts a WebSocket connection
// Connection is used as a map key to track every open connection, so implementations
// must be comparable (e.g. pointer types).
type Connection interface {
	WriteJSON(ctx context.Context, data any) error
	Read(ctx context.Context) (MessageType, []byte, error)
	Close(reason string) error
}

type Upgrader interface {
	Accept(w http.ResponseWriter, r *http.Request, checkOrigin bool) (Connection, error)
	IsNormalClose(err error) bool
}
