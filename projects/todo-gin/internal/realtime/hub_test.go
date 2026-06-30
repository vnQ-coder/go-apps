package realtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/muhammadjamil/todo-gin/internal/todo"
)

// TestHubBroadcastsToClient is an END-TO-END test of the WebSocket path: a real
// client dials a real HTTP test server, the hub publishes a todo event (exactly
// as the service would), and we assert the client receives it intact. This is
// the proof that "create a todo -> connected clients get notified" works.
func TestHubBroadcastsToClient(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := NewHub(nil)
	go hub.Run(ctx)

	// A bare HTTP server whose only route upgrades to a WebSocket via the hub.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := Serve(hub, w, r); err != nil {
			t.Errorf("serve ws: %v", err)
		}
	}))
	defer srv.Close()

	// Dial the server as a WebSocket client.
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	// Registration is async (Serve sends the client to the hub's register channel,
	// which Run processes). Rather than reach into the hub's map (a data race), we
	// re-publish on a ticker until the client receives — once registration lands,
	// the next broadcast arrives. The read deadline bounds the whole attempt.
	want := todo.Event{Type: todo.EventCreated, Todo: &todo.Todo{ID: "t1", Title: "buy milk"}}

	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	go func() {
		hub.Publish(want)
		for range ticker.C {
			hub.Publish(want)
		}
	}()

	_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	var got todo.Event
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("unmarshal event: %v", err)
	}
	if got.Type != todo.EventCreated || got.Todo == nil || got.Todo.ID != "t1" {
		t.Fatalf("got %+v, want created event for t1", got)
	}
}
