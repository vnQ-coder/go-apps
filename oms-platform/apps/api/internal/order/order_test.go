package order

import (
	"errors"
	"testing"
	"time"
)

var testNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func validItems() []Item {
	return []Item{
		{SKU: "BOOK-1", Quantity: 2, UnitPriceCents: 1500}, // 3000
		{SKU: "PEN-9", Quantity: 3, UnitPriceCents: 100},   // 300
	}
}

func TestNew(t *testing.T) {
	cases := []struct {
		name       string
		customerID string
		items      []Item
		wantErr    error // sentinel to match via errors.Is; nil = expect success
	}{
		{"valid", "cust-1", validItems(), nil},
		{"no customer", "", validItems(), ErrEmptyCustomer},
		{"no items", "cust-1", nil, ErrNoItems},
		{"zero quantity", "cust-1", []Item{{SKU: "X", Quantity: 0, UnitPriceCents: 100}}, ErrInvalidQuantity},
		{"negative price", "cust-1", []Item{{SKU: "X", Quantity: 1, UnitPriceCents: -5}}, ErrInvalidPrice},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o, err := New("ord-1", tc.customerID, tc.items, testNow)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err: got %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if o.Status != StatusPending {
				t.Errorf("status: got %s, want pending", o.Status)
			}
			if o.TotalCents != 3300 {
				t.Errorf("total: got %d, want 3300", o.TotalCents)
			}
		})
	}
}

func TestTransitions(t *testing.T) {
	cases := []struct {
		from, to Status
		ok       bool
	}{
		{StatusPending, StatusPaid, true},
		{StatusPending, StatusCancelled, true},
		{StatusPending, StatusFulfilled, false}, // can't skip payment
		{StatusPaid, StatusFulfilled, true},
		{StatusFulfilled, StatusCancelled, false}, // terminal
		{StatusCancelled, StatusPaid, false},      // terminal
	}

	for _, tc := range cases {
		o := &Order{Status: tc.from}
		err := o.TransitionTo(tc.to, testNow)
		if tc.ok && err != nil {
			t.Errorf("%s->%s: unexpected error %v", tc.from, tc.to, err)
		}
		if !tc.ok {
			if !errors.Is(err, ErrInvalidTransition) {
				t.Errorf("%s->%s: got %v, want ErrInvalidTransition", tc.from, tc.to, err)
			}
			if o.Status != tc.from {
				t.Errorf("%s->%s: status changed despite invalid transition", tc.from, tc.to)
			}
		}
	}
}
