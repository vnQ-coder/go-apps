// Package realtime is the WebSocket adapter: a Hub that fans out todo events to
// all connected clients. It implements todo.EventPublisher, so the service can
// announce changes without knowing anything about WebSockets.
//
// Design — the canonical gorilla/websocket "hub" pattern:
//
//	          register/unregister
//	clients  ───────────────────►  Hub  ◄─── Publish(event)  (from the service)
//	   ▲                            │
//	   └──────── broadcast ─────────┘
//
// One Hub goroutine owns the clients map (so there are NO locks on it), and each
// client has its own send channel + write goroutine. This is "share memory by
// communicating": state changes flow through channels, not mutexes.
package realtime

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/muhammadjamil/todo-gin/internal/todo"
)

// Hub maintains the set of active clients and broadcasts messages to them.
type Hub struct {
	register   chan *Client
	unregister chan *Client
	broadcast  chan []byte
	clients    map[*Client]struct{}
	log        *slog.Logger
}

// NewHub builds a Hub. Call Run in a goroutine to start its event loop.
func NewHub(log *slog.Logger) *Hub {
	if log == nil {
		log = slog.Default()
	}
	return &Hub{
		register:   make(chan *Client),
		unregister: make(chan *Client),
		broadcast:  make(chan []byte, 64), // small buffer so Publish never blocks the service
		clients:    make(map[*Client]struct{}),
		log:        log,
	}
}

// Run is the hub's single owning goroutine. Because ONLY this goroutine touches
// the clients map, no mutex is needed. It exits when ctx is cancelled.
func (h *Hub) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			for c := range h.clients {
				close(c.send)
			}
			h.log.Info("websocket hub stopped", "reason", ctx.Err())
			return
		case c := <-h.register:
			h.clients[c] = struct{}{}
			h.log.Debug("ws client connected", "clients", len(h.clients))
		case c := <-h.unregister:
			if _, ok := h.clients[c]; ok {
				delete(h.clients, c)
				close(c.send)
			}
		case msg := <-h.broadcast:
			for c := range h.clients {
				select {
				case c.send <- msg:
				default:
					// The client's buffer is full (slow consumer). Drop it rather
					// than letting one slow client back up the whole hub.
					delete(h.clients, c)
					close(c.send)
				}
			}
		}
	}
}

// Publish implements todo.EventPublisher. It is fire-and-forget: it marshals the
// event and drops it onto the broadcast channel without blocking the caller (the
// service). If the buffer is full we drop the event — real-time feeds favor
// freshness over guaranteed delivery (clients can refetch on reconnect).
func (h *Hub) Publish(e todo.Event) {
	data, err := json.Marshal(e)
	if err != nil {
		h.log.Error("marshal event failed", "err", err)
		return
	}
	select {
	case h.broadcast <- data:
	default:
		h.log.Warn("broadcast buffer full; dropping event", "type", e.Type)
	}
}

// register/unregister are used by Client; exposed via methods so the field stays
// unexported.
func (h *Hub) add(c *Client)    { h.register <- c }
func (h *Hub) remove(c *Client) { h.unregister <- c }
