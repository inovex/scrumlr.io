package websocket

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type webSocketConnection struct {
	conn    *websocket.Conn
	aborted atomic.Bool
}

func (c *webSocketConnection) WriteJSON(ctx context.Context, data any) error {
	return wsjson.Write(ctx, c.conn, data)
}

func (c *webSocketConnection) Read(ctx context.Context) (MessageType, []byte, error) {
	msgType, data, err := c.conn.Read(ctx)
	return MessageType(msgType), data, err
}

func (c *webSocketConnection) Close(reason string) error {
	if c.aborted.Load() {
		return nil
	}
	return c.conn.Close(websocket.StatusNormalClosure, reason)
}

func (c *webSocketConnection) Abort(reason string) error {
	if c.aborted.Swap(true) {
		return nil
	}
	return c.conn.Close(websocket.StatusTryAgainLater, reason)
}

type webSocketUpgrader struct{}

func NewWebSocketUpgrader() Upgrader {
	return &webSocketUpgrader{}
}

func (c *webSocketUpgrader) Accept(w http.ResponseWriter, r *http.Request, checkOrigin bool) (Connection, error) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: !checkOrigin,
		CompressionMode:    websocket.CompressionDisabled, // compression doesn't work with Safari and led to #5777: see https://pkg.go.dev/github.com/coder/websocket#CompressionMode
	})
	if err != nil {
		return nil, err
	}
	return &webSocketConnection{conn: conn}, nil
}

func (c *webSocketUpgrader) IsNormalClose(err error) bool {
	if err == nil {
		return false
	}
	status := websocket.CloseStatus(err)
	return status == websocket.StatusNormalClosure || status == websocket.StatusGoingAway
}
