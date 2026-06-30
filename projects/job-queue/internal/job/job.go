// Package job is the domain core of the queue: the Job entity, its status
// state machine, the consumer-owned Store interface, and the Service that
// orchestrates enqueue/get/list.
//
// WHAT: Pure business types and rules. No SQL, no HTTP, no pgx imports here.
//
// WHY (hexagonal architecture): the domain sits at the center. Adapters
// (Postgres, HTTP) depend on it; it depends on nothing. That keeps the rules
// testable with in-memory fakes and lets us swap Postgres for anything later.
//
// Analogy: this package is the rulebook of a board game. The Postgres adapter
// is the physical board; the HTTP layer is the players' hands. The rulebook
// doesn't care what the board is made of.
//
// JS: In BullMQ the "job" concept lives inside the library. Here we own it
// explicitly — Job is our data, and Store is the port that any backend must
// implement, the way you'd define a TypeScript `interface JobStore`.
package job

import (
	"encoding/json"
	"errors"
	"time"
)

// Status is the lifecycle state of a job. It's a string for friendly DB storage
// and JSON output, but constrained to the constants below.
//
// State machine:
//
//	pending ──claim──▶ running ──success──▶ done        (terminal)
//	   ▲                   │
//	   └──reschedule───────┤ (handler error, attempts < max)
//	                       └──exhausted───▶ failed       (terminal, dead-letter)
type Status string

const (
	StatusPending Status = "pending" // Waiting to be claimed (run_at <= now).
	StatusRunning Status = "running" // Claimed by a worker, in flight.
	StatusDone    Status = "done"    // Completed successfully. Terminal.
	StatusFailed  Status = "failed"  // Exhausted retries / dead-lettered. Terminal.
)

// valid reports whether s is a known status value.
func (s Status) valid() bool {
	switch s {
	case StatusPending, StatusRunning, StatusDone, StatusFailed:
		return true
	default:
		return false
	}
}

// IsTerminal reports whether the job has reached a final state and will never
// be claimed again.
func (s Status) IsTerminal() bool {
	return s == StatusDone || s == StatusFailed
}

// Job is a unit of work persisted in the queue.
//
// WHY json.RawMessage for Payload: the queue is type-agnostic. It stores the
// payload as opaque bytes and hands them to the registered handler, which knows
// how to decode them. The queue never needs to understand the payload's shape.
//
// JS: equivalent to BullMQ's `job.data` being `any` — the worker that processes
// "email" jobs knows the shape; the queue itself does not.
type Job struct {
	ID          string          `json:"id"`
	Type        string          `json:"type"`         // Routing key -> handler (e.g. "email.send").
	Payload     json.RawMessage `json:"payload"`      // Opaque job data.
	Status      Status          `json:"status"`       // Current lifecycle state.
	Attempts    int             `json:"attempts"`     // How many times a handler has run for this job.
	MaxAttempts int             `json:"max_attempts"` // Ceiling before dead-lettering.
	LastError   string          `json:"last_error,omitempty"`
	RunAt       time.Time       `json:"run_at"`     // Earliest time the job may be claimed.
	CreatedAt   time.Time       `json:"created_at"` // When enqueued.
	UpdatedAt   time.Time       `json:"updated_at"` // Last state change.
}

// Sentinel errors. Callers compare with errors.Is, never by string.
//
// WHY sentinels: they let the HTTP layer map a domain error to a status code
// (e.g. ErrNotFound -> 404) without leaking SQL or implementation detail.
var (
	ErrNotFound      = errors.New("job: not found")
	ErrInvalidType   = errors.New("job: type is required")
	ErrInvalidStatus = errors.New("job: invalid status")
	ErrEmptyPayload  = errors.New("job: payload is required")
)
