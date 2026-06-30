package todo

// This file defines the DOMAIN EVENTS the service emits when todos change, plus
// the EventPublisher port. The WebSocket hub (an adapter in package realtime)
// implements EventPublisher and pushes these events to connected clients in
// real time. Defining the interface HERE (the consumer) keeps the domain free
// of any websocket import — the same dependency-inversion rule as the repo.

// EventType names a kind of change to a todo.
type EventType string

const (
	EventCreated   EventType = "todo.created"
	EventUpdated   EventType = "todo.updated"
	EventCompleted EventType = "todo.completed"
	EventDeleted   EventType = "todo.deleted"
)

// Event is what subscribers receive. For deletes only the ID is meaningful, so
// Todo is omitted; for the rest the full Todo is included.
type Event struct {
	Type EventType `json:"type"`
	Todo *Todo     `json:"todo,omitempty"`
	ID   string    `json:"id,omitempty"`
}

// EventPublisher is the port the service uses to announce changes. It is
// fire-and-forget: publishing must never block or fail the business operation
// (the hub buffers/drops as needed). A nil publisher is allowed — the service
// uses a no-op so callers that don't need events pay nothing.
type EventPublisher interface {
	Publish(Event)
}

// noopPublisher is used when no real publisher is injected.
type noopPublisher struct{}

func (noopPublisher) Publish(Event) {}
