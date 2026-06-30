package order

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Repository is the storage contract the service depends on. We define the
// interface HERE, in the consumer, not in the implementation package. That is
// the idiomatic Go direction: the high-level policy (service) owns the
// abstraction; the low-level detail (postgresrepo) conforms to it implicitly.
// This lets us swap Postgres for an in-memory fake in tests with zero changes
// to the service.
type Repository interface {
	Create(ctx context.Context, o *Order) error
	GetByID(ctx context.Context, id string) (*Order, error)
	UpdateStatus(ctx context.Context, id string, expectedFrom, to Status, updatedAt time.Time) error
	List(ctx context.Context, p ListParams) ([]*Order, error)
	Count(ctx context.Context, status Status) (int, error)
}

// ListParams is the filter/paging input for listing orders. An empty Status
// means "all statuses". Limit/Offset drive simple offset pagination.
type ListParams struct {
	Status Status
	Limit  int
	Offset int
}

// ListResult is a page of orders plus the metadata a UI needs to paginate.
type ListResult struct {
	Orders []*Order `json:"orders"`
	Total  int      `json:"total"`
	Limit  int      `json:"limit"`
	Offset int      `json:"offset"`
}

// ErrNotFound is the service-level "no such order". The service translates
// storage errors into this so HTTP handlers depend only on the domain package.
var ErrNotFound = errors.New("order not found")

// Service is the application layer: it orchestrates domain objects and the
// repository to fulfill use cases (place, fetch, cancel). It holds NO HTTP or
// SQL knowledge. Business workflows live here; pure invariants live in the
// Order type; persistence lives in the repo.
type Service struct {
	repo  Repository
	idgen func() string    // injected so tests get deterministic IDs
	now   func() time.Time // injected clock, so tests control time
}

// NewService wires dependencies. Injecting idgen and now (rather than calling
// uuid/time.Now directly inside methods) is what makes the service unit-testable
// without a database, a real clock, or randomness.
func NewService(repo Repository, idgen func() string, now func() time.Time) *Service {
	return &Service{repo: repo, idgen: idgen, now: now}
}

// PlaceOrderInput is the validated-at-the-edge request shape. Keeping it
// separate from the Order entity means the API contract can evolve
// independently of the storage/domain model.
type PlaceOrderInput struct {
	CustomerID string
	Items      []Item
}

// PlaceOrder runs the "create order" use case: build a valid domain Order
// (which enforces all invariants) then persist it. If the domain rejects the
// input, we never touch the database.
func (s *Service) PlaceOrder(ctx context.Context, in PlaceOrderInput) (*Order, error) {
	o, err := New(s.idgen(), in.CustomerID, in.Items, s.now())
	if err != nil {
		return nil, err // domain validation error (ErrNoItems, etc.)
	}
	if err := s.repo.Create(ctx, o); err != nil {
		return nil, fmt.Errorf("persist order: %w", err)
	}
	return o, nil
}

// GetOrder fetches one order, normalizing the repo's not-found into the
// service-level ErrNotFound.
func (s *Service) GetOrder(ctx context.Context, id string) (*Order, error) {
	o, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapNotFound(err)
	}
	return o, nil
}

// ListOrders returns a page of orders. The service clamps paging to safe bounds
// (a caller can't request 1,000,000 rows) — defense in depth at the layer that
// owns the use case, not just at the HTTP edge.
func (s *Service) ListOrders(ctx context.Context, p ListParams) (ListResult, error) {
	if p.Limit <= 0 || p.Limit > 100 {
		p.Limit = 20
	}
	if p.Offset < 0 {
		p.Offset = 0
	}
	orders, err := s.repo.List(ctx, p)
	if err != nil {
		return ListResult{}, fmt.Errorf("list orders: %w", err)
	}
	total, err := s.repo.Count(ctx, p.Status)
	if err != nil {
		return ListResult{}, fmt.Errorf("count orders: %w", err)
	}
	return ListResult{Orders: orders, Total: total, Limit: p.Limit, Offset: p.Offset}, nil
}

// FailOrder moves a pending order to failed. Used as a COMPENSATING action: if
// inventory reservation or another step after order creation fails, the
// orchestrator calls this to mark the order failed rather than leaving it stuck
// in pending. Optimistic guard on the from-status keeps it safe under races.
func (s *Service) FailOrder(ctx context.Context, id string) (*Order, error) {
	o, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapNotFound(err)
	}
	from := o.Status
	if err := o.TransitionTo(StatusFailed, s.now()); err != nil {
		return nil, err
	}
	if err := s.repo.UpdateStatus(ctx, id, from, StatusFailed, o.UpdatedAt); err != nil {
		return nil, fmt.Errorf("fail order: %w", err)
	}
	return o, nil
}

// CancelOrder runs the "cancel" use case: load, ask the domain whether the
// transition is legal, then persist with an optimistic guard on the old status.
// Read-modify-write across the network is racy; the optimistic UpdateStatus
// turns a lost update into a detectable conflict instead of silent corruption.
func (s *Service) CancelOrder(ctx context.Context, id string) (*Order, error) {
	o, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, mapNotFound(err)
	}
	from := o.Status
	if err := o.TransitionTo(StatusCancelled, s.now()); err != nil {
		return nil, err // ErrInvalidTransition (e.g. already fulfilled)
	}
	if err := s.repo.UpdateStatus(ctx, id, from, StatusCancelled, o.UpdatedAt); err != nil {
		return nil, fmt.Errorf("cancel order: %w", err)
	}
	return o, nil
}

// mapNotFound collapses any repository "no rows" style error into the domain
// ErrNotFound. We match by string-free error identity: repos are expected to
// return an error whose chain contains a not-found sentinel. To keep the
// dependency direction clean, we compare against the domain ErrNotFound by
// wrapping at the repo boundary; here we treat repo errors carrying that intent.
func mapNotFound(err error) error {
	if errors.Is(err, ErrNotFound) {
		return ErrNotFound
	}
	return err
}
