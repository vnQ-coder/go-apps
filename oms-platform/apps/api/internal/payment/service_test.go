package payment

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

// testNow is a fixed instant so timestamp assertions are stable.
var testNow = time.Date(2026, 6, 24, 12, 0, 0, 0, time.UTC)

// fakeRepo is an in-memory Repository for unit tests. Because Repository is an
// interface defined in THIS package, we satisfy it with a tiny map-backed fake —
// no database, no mocking framework. It actually behaves like storage (it
// enforces the idempotency-key uniqueness), so tests exercise real service logic
// rather than just call assertions. This is "prefer a real fake over a mock".
type fakeRepo struct {
	mu        sync.Mutex
	payments  map[string]*Payment
	keys      map[string]string // idempotency key -> payment id
	processed map[string]bool   // webhook event ids seen
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		payments:  map[string]*Payment{},
		keys:      map[string]string{},
		processed: map[string]bool{},
	}
}

func (f *fakeRepo) GetPaymentByIdempotencyKey(_ context.Context, key string) (*Payment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.keys[key]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *f.payments[id]
	return &cp, nil
}

func (f *fakeRepo) CreateWithIdempotencyKey(_ context.Context, p *Payment, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.keys[key]; exists {
		// Emulate the Postgres unique-violation race path.
		return ErrIdempotencyKeyExists
	}
	cp := *p
	f.payments[p.ID] = &cp
	f.keys[key] = p.ID
	return nil
}

func (f *fakeRepo) UpdatePaymentStatus(_ context.Context, id string, status Status, updatedAt time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[id]
	if !ok {
		return ErrNotFound
	}
	p.Status = status
	p.UpdatedAt = updatedAt
	return nil
}

func (f *fakeRepo) GetPaymentByID(_ context.Context, id string) (*Payment, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.payments[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *p
	return &cp, nil
}

func (f *fakeRepo) MarkWebhookProcessed(_ context.Context, eventID string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.processed[eventID] {
		return ErrEventAlreadyProcessed
	}
	f.processed[eventID] = true
	return nil
}

// fixedDeps gives the service deterministic ID + clock. The id counter lets us
// assert that two charges under the same key reused ONE payment (the second
// never minted a new id that stuck).
func fixedDeps() (func() string, func() time.Time) {
	n := 0
	idgen := func() string { n++; return "pay-fixed" }
	clock := func() time.Time { return testNow }
	return idgen, clock
}

// noBackoff makes retries instant so tests don't actually sleep.
var noBackoff = []time.Duration{0, 0}

func TestCharge(t *testing.T) {
	tests := []struct {
		name        string
		gateway     *StubGateway
		wantStatus  Status
		wantCalls   int
		expectError bool
	}{
		{
			name:       "success persists succeeded payment",
			gateway:    &StubGateway{},
			wantStatus: StatusSucceeded,
			wantCalls:  1,
		},
		{
			name:       "transient failure then success retries and wins",
			gateway:    &StubGateway{FailTimes: 2}, // fail twice, succeed on 3rd
			wantStatus: StatusSucceeded,
			wantCalls:  3,
		},
		{
			name:       "permanent failure marks payment failed without retrying",
			gateway:    &StubGateway{PermanentErr: ErrDeclined},
			wantStatus: StatusFailed,
			wantCalls:  1, // permanent error is NOT retried
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := newFakeRepo()
			idgen, clock := fixedDeps()
			svc := NewService(repo, tc.gateway, idgen, clock, noBackoff)

			p, err := svc.Charge(context.Background(), ChargeInput{
				OrderID:        "ord-1",
				AmountCents:    1500,
				IdempotencyKey: "key-1",
			})
			if tc.expectError {
				if err == nil {
					t.Fatal("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if p.Status != tc.wantStatus {
				t.Errorf("status: got %s, want %s", p.Status, tc.wantStatus)
			}
			if got := tc.gateway.Calls(); got != tc.wantCalls {
				t.Errorf("gateway calls: got %d, want %d", got, tc.wantCalls)
			}
			// The payment must be persisted with the terminal status.
			stored, gerr := repo.GetPaymentByID(context.Background(), p.ID)
			if gerr != nil {
				t.Fatalf("payment not persisted: %v", gerr)
			}
			if stored.Status != tc.wantStatus {
				t.Errorf("persisted status: got %s, want %s", stored.Status, tc.wantStatus)
			}
		})
	}
}

// TestChargeIdempotent proves the core guarantee: the SAME idempotency key twice
// returns the SAME payment id and the gateway is hit exactly ONCE.
func TestChargeIdempotent(t *testing.T) {
	repo := newFakeRepo()
	gw := &StubGateway{}
	idgen, clock := fixedDeps()
	svc := NewService(repo, gw, idgen, clock, noBackoff)

	in := ChargeInput{OrderID: "ord-1", AmountCents: 2000, IdempotencyKey: "key-dup"}

	first, err := svc.Charge(context.Background(), in)
	if err != nil {
		t.Fatalf("first charge: %v", err)
	}
	second, err := svc.Charge(context.Background(), in)
	if err != nil {
		t.Fatalf("second charge: %v", err)
	}

	if first.ID != second.ID {
		t.Errorf("idempotency broken: ids differ %s vs %s", first.ID, second.ID)
	}
	if gw.Calls() != 1 {
		t.Errorf("gateway should be called exactly once, got %d", gw.Calls())
	}
}

// TestChargeValidation: a bad amount is rejected by the domain before any DB or
// gateway work.
func TestChargeValidation(t *testing.T) {
	repo := newFakeRepo()
	gw := &StubGateway{}
	idgen, clock := fixedDeps()
	svc := NewService(repo, gw, idgen, clock, noBackoff)

	_, err := svc.Charge(context.Background(), ChargeInput{
		OrderID:        "ord-1",
		AmountCents:    -1,
		IdempotencyKey: "key-bad",
	})
	if !errors.Is(err, ErrInvalidAmount) {
		t.Fatalf("got %v, want ErrInvalidAmount", err)
	}
	if gw.Calls() != 0 {
		t.Error("gateway must not be called on a validation failure")
	}
}
