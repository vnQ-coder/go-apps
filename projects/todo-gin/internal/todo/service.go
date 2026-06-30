package todo

import (
	"context"
	"fmt"
	"time"
)

// Repository is the storage contract the service depends on. We define the
// interface HERE (in the consumer), not in the mongorepo package. That is the
// idiomatic Go direction: the high-level policy (service) owns the abstraction;
// the low-level detail (Mongo) conforms to it. This lets tests swap a tiny
// in-memory fake with zero changes to the service.
//
// JS: like depending on a `TodoRepository` interface (TypeScript) and injecting
// either a Mongo-backed impl or an in-memory test double.
type Repository interface {
	Create(ctx context.Context, t *Todo) error
	GetByID(ctx context.Context, id string) (*Todo, error)
	List(ctx context.Context, p ListParams) ([]*Todo, error)
	Update(ctx context.Context, t *Todo) error
	Delete(ctx context.Context, id string) error
}

// ListParams is the filter + pagination input for listing todos. Empty Status /
// Priority means "any". Limit/Offset drive simple offset pagination.
type ListParams struct {
	Status   Status
	Priority Priority
	Limit    int
	Offset   int
}

// Service is the application layer: it orchestrates the domain and the
// repository to fulfill use cases. It holds NO HTTP or Mongo knowledge.
type Service struct {
	repo   Repository
	idgen  func() string    // injected so tests get deterministic IDs
	now    func() time.Time // injected clock, so tests control time
	events EventPublisher   // fire-and-forget change notifications (never nil)
}

// NewService wires dependencies. Injecting idgen + now (instead of calling
// uuid/time.Now inside methods) is what makes the service unit-testable without
// a database, a real clock, or randomness. A nil publisher becomes a no-op.
func NewService(repo Repository, idgen func() string, now func() time.Time, events EventPublisher) *Service {
	if events == nil {
		events = noopPublisher{}
	}
	return &Service{repo: repo, idgen: idgen, now: now, events: events}
}

// CreateInput is the validated-at-the-edge request to create a todo.
type CreateInput struct {
	Title       string
	Description string
	Priority    Priority
	Tags        []string
	DueDate     *time.Time
}

// Create builds a valid domain Todo (which enforces all invariants) then
// persists it. If the domain rejects the input, we never touch the database.
func (s *Service) Create(ctx context.Context, in CreateInput) (*Todo, error) {
	t, err := New(s.idgen(), in.Title, in.Description, in.Priority, in.Tags, in.DueDate, s.now())
	if err != nil {
		return nil, err
	}
	if err := s.repo.Create(ctx, t); err != nil {
		return nil, fmt.Errorf("persist todo: %w", err)
	}
	s.events.Publish(Event{Type: EventCreated, Todo: t})
	return t, nil
}

// Get fetches one todo (or ErrNotFound).
func (s *Service) Get(ctx context.Context, id string) (*Todo, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns a page of todos. The service clamps paging to safe bounds —
// defense in depth at the layer that owns the use case, not just the HTTP edge.
func (s *Service) List(ctx context.Context, p ListParams) ([]*Todo, error) {
	if p.Limit <= 0 || p.Limit > 100 {
		p.Limit = 20
	}
	if p.Offset < 0 {
		p.Offset = 0
	}
	return s.repo.List(ctx, p)
}

// UpdateInput is a PARTIAL update: every field is a pointer, and only non-nil
// fields are applied. This is how you model PATCH semantics cleanly — nil means
// "don't touch", which is different from "set to empty".
//
// JS: in TS you'd use `Partial<Todo>`; the nil-vs-absent distinction is the same
// problem you solve with `undefined` checks.
type UpdateInput struct {
	Title       *string
	Description *string
	Priority    *Priority
	Tags        *[]string
	DueDate     *time.Time
	ClearDue    bool // explicitly clear the due date (since *time.Time nil is ambiguous)
}

// Update loads the todo, applies the partial changes, re-validates, and saves.
func (s *Service) Update(ctx context.Context, id string, in UpdateInput) (*Todo, error) {
	t, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if in.Title != nil {
		nt, err := New(t.ID, *in.Title, t.Description, t.Priority, t.Tags, t.DueDate, t.CreatedAt)
		if err != nil {
			return nil, err // reuse the constructor's title validation
		}
		t.Title = nt.Title
	}
	if in.Description != nil {
		t.Description = *in.Description
	}
	if in.Priority != nil {
		if !in.Priority.valid() {
			return nil, fmt.Errorf("%w: %q", ErrInvalidPriority, *in.Priority)
		}
		t.Priority = *in.Priority
	}
	if in.Tags != nil {
		t.Tags = *in.Tags
	}
	if in.ClearDue {
		t.DueDate = nil
	} else if in.DueDate != nil {
		t.DueDate = in.DueDate
	}
	t.UpdatedAt = s.now()

	if err := s.repo.Update(ctx, t); err != nil {
		return nil, fmt.Errorf("update todo: %w", err)
	}
	s.events.Publish(Event{Type: EventUpdated, Todo: t})
	return t, nil
}

// Complete transitions a todo to done (via the domain state machine) and saves.
func (s *Service) Complete(ctx context.Context, id string) (*Todo, error) {
	t, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := t.TransitionTo(StatusDone, s.now()); err != nil {
		return nil, err
	}
	if err := s.repo.Update(ctx, t); err != nil {
		return nil, fmt.Errorf("complete todo: %w", err)
	}
	s.events.Publish(Event{Type: EventCompleted, Todo: t})
	return t, nil
}

// Delete removes a todo.
func (s *Service) Delete(ctx context.Context, id string) error {
	if err := s.repo.Delete(ctx, id); err != nil {
		return err
	}
	s.events.Publish(Event{Type: EventDeleted, ID: id})
	return nil
}
