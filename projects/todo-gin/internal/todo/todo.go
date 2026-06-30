// Package todo is the DOMAIN: the core Todo concept and its rules, with no
// knowledge of HTTP or MongoDB. Everything else depends on this package; this
// package depends on nothing infrastructural. Keeping the domain pure is the
// single most important decision for a maintainable service.
//
// JS: imagine a `Todo` class with validation in its constructor and methods
// that enforce legal state changes — but with zero Express/Mongoose imports.
package todo

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Status is the lifecycle state of a todo. A string-typed enum (not an int)
// because the value is persisted and serialized — a human-readable token is far
// safer than a magic number whose meaning shifts if someone reorders constants.
type Status string

const (
	StatusPending    Status = "pending"
	StatusInProgress Status = "in_progress"
	StatusDone       Status = "done"
)

// Priority is how urgent a todo is.
type Priority string

const (
	PriorityLow    Priority = "low"
	PriorityMedium Priority = "medium"
	PriorityHigh   Priority = "high"
)

// validTransitions encodes the state machine in ONE place. From a state, which
// next states are legal. Centralizing this beats scattering `if` checks across
// handlers.
var validTransitions = map[Status][]Status{
	StatusPending:    {StatusInProgress, StatusDone},
	StatusInProgress: {StatusDone, StatusPending},
	StatusDone:       {StatusPending}, // allow re-opening a completed task
}

// CanTransitionTo reports whether moving from s to next is allowed.
func (s Status) CanTransitionTo(next Status) bool {
	for _, allowed := range validTransitions[s] {
		if allowed == next {
			return true
		}
	}
	return false
}

func (s Status) valid() bool {
	switch s {
	case StatusPending, StatusInProgress, StatusDone:
		return true
	}
	return false
}

func (p Priority) valid() bool {
	switch p {
	case PriorityLow, PriorityMedium, PriorityHigh:
		return true
	}
	return false
}

// Domain sentinel errors. Exported so the service and HTTP layers can react via
// errors.Is rather than fragile string matching.
//
// JS: like exporting `class NotFoundError extends Error {}` and checking
// `err instanceof NotFoundError`.
var (
	ErrNotFound          = errors.New("todo not found")
	ErrEmptyTitle        = errors.New("title must not be empty")
	ErrTitleTooLong      = errors.New("title must be at most 200 characters")
	ErrInvalidStatus     = errors.New("invalid status")
	ErrInvalidPriority   = errors.New("invalid priority")
	ErrInvalidTransition = errors.New("invalid status transition")
)

// Todo is the aggregate: the consistency boundary for a task. All invariants
// are enforced through this type's constructor and methods — callers never set
// fields raw and bypass the rules.
//
// The `bson:"..."` tags tell the MongoDB driver how to (de)serialize each field
// in the database. The `json:"..."` tags do the same for the HTTP wire format.
// They are independent: the DB id is `_id` (Mongo convention) but the API
// exposes it as `id`.
type Todo struct {
	ID          string     `bson:"_id"          json:"id"`
	Title       string     `bson:"title"        json:"title"`
	Description string     `bson:"description"  json:"description"`
	Status      Status     `bson:"status"       json:"status"`
	Priority    Priority   `bson:"priority"     json:"priority"`
	Tags        []string   `bson:"tags"         json:"tags"`
	DueDate     *time.Time `bson:"due_date"     json:"due_date,omitempty"`
	CreatedAt   time.Time  `bson:"created_at"   json:"created_at"`
	UpdatedAt   time.Time  `bson:"updated_at"   json:"updated_at"`
}

// New constructs a VALID Todo or returns an error. It is the only blessed way to
// create one, so a Todo in the system is valid by construction. id and now are
// injected (not generated inside) to keep this function pure and testable.
func New(id, title, description string, priority Priority, tags []string, due *time.Time, now time.Time) (*Todo, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, ErrEmptyTitle
	}
	if len(title) > 200 {
		return nil, ErrTitleTooLong
	}
	if priority == "" {
		priority = PriorityMedium // sensible default
	}
	if !priority.valid() {
		return nil, fmt.Errorf("%w: %q", ErrInvalidPriority, priority)
	}
	return &Todo{
		ID:          id,
		Title:       title,
		Description: strings.TrimSpace(description),
		Status:      StatusPending,
		Priority:    priority,
		Tags:        tags,
		DueDate:     due,
		CreatedAt:   now,
		UpdatedAt:   now,
	}, nil
}

// TransitionTo moves the todo to next if the state machine permits it.
// Pointer receiver because it MUTATES the todo.
func (t *Todo) TransitionTo(next Status, now time.Time) error {
	if !next.valid() {
		return fmt.Errorf("%w: %q", ErrInvalidStatus, next)
	}
	if t.Status == next {
		return nil // idempotent: already there
	}
	if !t.Status.CanTransitionTo(next) {
		return fmt.Errorf("%s -> %s: %w", t.Status, next, ErrInvalidTransition)
	}
	t.Status = next
	t.UpdatedAt = now
	return nil
}
