package job

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// Service is the application service for the job domain. It validates input,
// assigns identity/timestamps, and delegates persistence to the Store.
//
// WHY a service layer between HTTP and Store: handlers stay thin (parse/format
// only) and all business rules live in one tested place. The HTTP layer could
// be replaced by a gRPC or CLI front-end with zero rule duplication.
//
// JS: this is the "service" in a NestJS controller->service->repository stack.
type Service struct {
	store       Store
	maxAttempts int
	now         func() time.Time // Injectable clock for deterministic tests.
}

// NewService constructs a Service. maxAttempts is the default retry ceiling
// stamped onto every enqueued job.
func NewService(store Store, maxAttempts int) *Service {
	return &Service{
		store:       store,
		maxAttempts: maxAttempts,
		now:         time.Now,
	}
}

// EnqueueParams is the validated input to Enqueue.
type EnqueueParams struct {
	Type    string
	Payload []byte
	// RunAt optionally delays the job. Zero value = run immediately.
	RunAt time.Time
}

// Enqueue validates and persists a new job, returning the stored Job.
//
// WHY the service mints the ID and timestamps (not the DB): identity is a
// domain concern, and generating it here keeps the Store a dumb persistence
// port. It also means the caller gets the ID back without a round-trip.
func (s *Service) Enqueue(ctx context.Context, p EnqueueParams) (Job, error) {
	if p.Type == "" {
		return Job{}, ErrInvalidType
	}
	if len(p.Payload) == 0 {
		return Job{}, ErrEmptyPayload
	}

	now := s.now().UTC()
	runAt := p.RunAt
	if runAt.IsZero() {
		runAt = now // Due immediately.
	}

	j := Job{
		ID:          newID(),
		Type:        p.Type,
		Payload:     p.Payload,
		Status:      StatusPending,
		Attempts:    0,
		MaxAttempts: s.maxAttempts,
		RunAt:       runAt.UTC(),
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	if err := s.store.Enqueue(ctx, j); err != nil {
		return Job{}, fmt.Errorf("enqueue job: %w", err)
	}
	return j, nil
}

// Get returns a job by ID, surfacing ErrNotFound unchanged so the HTTP layer
// can map it to 404.
func (s *Service) Get(ctx context.Context, id string) (Job, error) {
	j, err := s.store.GetByID(ctx, id)
	if err != nil {
		return Job{}, fmt.Errorf("get job %s: %w", id, err)
	}
	return j, nil
}

// List returns jobs filtered by status (empty status = all). limit <= 0
// defaults to 100.
func (s *Service) List(ctx context.Context, status Status, limit int) ([]Job, error) {
	if status != "" && !status.valid() {
		return nil, ErrInvalidStatus
	}
	if limit <= 0 {
		limit = 100
	}
	jobs, err := s.store.List(ctx, status, limit)
	if err != nil {
		return nil, fmt.Errorf("list jobs: %w", err)
	}
	return jobs, nil
}

// newID returns a random 128-bit hex identifier.
//
// WHY not a UUID library: a learning project should lean on the stdlib. 16
// random bytes from crypto/rand is collision-safe for our purposes and keeps
// the dependency tree small. rand.Read never fails on supported platforms, but
// we panic if it ever does because a queue that can't mint IDs is unusable.
func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("job: cannot generate id: %v", err))
	}
	return hex.EncodeToString(b[:])
}
