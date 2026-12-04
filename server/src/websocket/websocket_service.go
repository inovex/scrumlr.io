package websocket

import (
	"context"
	"net/http"
	"sync/atomic"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

type webSocketConnection struct {
	conn *websocket.Conn

	// closedStatus is the status code of CloseWithStatus, 0 while the connection was not closed with a status.
	closedStatus atomic.Int32
}

func (c *webSocketConnection) WriteJSON(ctx context.Context, data any) error {
	return wsjson.Write(ctx, c.conn, data)
}

func (c *webSocketConnection) Read(ctx context.Context) (MessageType, []byte, error) {
	msgType, data, err := c.conn.Read(ctx)
	return MessageType(msgType), data, err
}

func (c *webSocketConnection) Close(reason string) error {
	return c.conn.Close(websocket.StatusNormalClosure, reason)
}

func (c *webSocketConnection) CloseWithStatus(code StatusCode, reason string) error {
	// remember the status before closing: a concurrent reader fails as soon as the close handshake starts
	c.closedStatus.Store(int32(code))
	return c.conn.Close(websocket.StatusCode(code), reason)
}

func (c *webSocketConnection) ClosedWithStatus() (StatusCode, bool) {
	code := c.closedStatus.Load()
	return StatusCode(code), code != 0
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
