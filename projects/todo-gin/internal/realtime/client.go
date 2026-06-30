package realtime

import (
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

// These timings are the gorilla/websocket reference values. The ping/pong
// keepalive is what detects a dead TCP connection (a browser tab closed without
// a clean close frame) so we don't leak goroutines forever.
const (
	writeWait      = 10 * time.Second    // time allowed to write one message
	pongWait       = 60 * time.Second    // time allowed to read the next pong
	pingPeriod     = (pongWait * 9) / 10 // ping a bit faster than pongWait
	maxMessageSize = 1024                // we don't expect large inbound messages
)

// upgrader turns an HTTP connection into a WebSocket. CheckOrigin controls which
// browser origins may connect; "*" here is fine for a public, read-only feed.
// In production you'd validate the Origin header (the WS equivalent of CORS).
var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// Client is one connected WebSocket peer. It has its own buffered send channel;
// a dedicated writePump goroutine drains it. This per-client goroutine is why
// one slow client can't stall the others.
type Client struct {
	hub  *Hub
	conn *websocket.Conn
	send chan []byte
}

// Serve upgrades an HTTP request to a WebSocket and starts the client's pumps.
// Call this from your HTTP handler (Gin or stdlib). It returns once the upgrade
// is done; the pumps run in their own goroutines until the connection closes.
func Serve(h *Hub, w http.ResponseWriter, r *http.Request) error {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return err
	}
	c := &Client{hub: h, conn: conn, send: make(chan []byte, 16)}
	h.add(c)

	// Two goroutines per connection: one reads (to detect close/pong), one writes
	// (broadcasts + pings). This is the standard gorilla pattern.
	go c.writePump()
	go c.readPump()
	return nil
}

// readPump drains inbound frames. This feed is server→client only, so we don't
// process messages — but we MUST keep reading to receive pong/close control
// frames. When the read errors (client gone), we unregister and clean up.
func (c *Client) readPump() {
	defer func() {
		c.hub.remove(c)
		_ = c.conn.Close()
	}()
	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})
	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return // client disconnected or timed out
		}
	}
}

// writePump sends queued broadcast messages and periodic pings. It owns ALL
// writes to the connection (gorilla requires a single writer goroutine).
func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()
	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// Hub closed the channel → send a clean close frame and stop.
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return // peer gone
			}
		}
	}
}
