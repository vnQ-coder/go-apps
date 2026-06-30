package todo

import (
	"errors"
	"testing"
)

func TestNewValidation(t *testing.T) {
	cases := []struct {
		name    string
		title   string
		prio    Priority
		wantErr error
	}{
		{"valid", "Buy milk", PriorityHigh, nil},
		{"empty title", "   ", PriorityLow, ErrEmptyTitle},
		{"bad priority", "x", Priority("urgent"), ErrInvalidPriority},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := New("id-1", tc.title, "", tc.prio, nil, nil, testNow)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("got %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestTransitions(t *testing.T) {
	cases := []struct {
		from, to Status
		ok       bool
	}{
		{StatusPending, StatusInProgress, true},
		{StatusPending, StatusDone, true},
		{StatusInProgress, StatusDone, true},
		{StatusDone, StatusPending, true},          // re-open allowed
		{StatusInProgress, StatusInProgress, true}, // same-state is a no-op
	}
	for _, tc := range cases {
		td := &Todo{Status: tc.from}
		err := td.TransitionTo(tc.to, testNow)
		if tc.ok && err != nil {
			t.Errorf("%s->%s: unexpected error %v", tc.from, tc.to, err)
		}
	}

	// An invalid status value is rejected.
	td := &Todo{Status: StatusPending}
	if err := td.TransitionTo(Status("archived"), testNow); !errors.Is(err, ErrInvalidStatus) {
		t.Errorf("invalid status: got %v, want ErrInvalidStatus", err)
	}
}
