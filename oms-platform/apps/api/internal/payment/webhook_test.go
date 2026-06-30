package payment

import (
	"context"
	"testing"
	"time"
)

const testSecret = "whsec_test_secret"

// TestVerifySignature covers the authentication contract: a correctly-signed
// payload passes; a tampered body, a wrong secret, and garbage all fail.
func TestVerifySignature(t *testing.T) {
	payload := []byte(`{"payment_id":"pay-1","status":"succeeded"}`)
	good := SignPayload(payload, testSecret)

	tests := []struct {
		name    string
		payload []byte
		sig     string
		secret  string
		wantErr bool
	}{
		{
			name:    "valid signature accepted",
			payload: payload,
			sig:     good,
			secret:  testSecret,
			wantErr: false,
		},
		{
			name:    "tampered payload rejected",
			payload: []byte(`{"payment_id":"pay-1","status":"failed"}`), // body changed
			sig:     good,                                               // sig is for the original body
			secret:  testSecret,
			wantErr: true,
		},
		{
			name:    "wrong secret rejected",
			payload: payload,
			sig:     good,
			secret:  "wrong-secret",
			wantErr: true,
		},
		{
			name:    "non-hex signature rejected",
			payload: payload,
			sig:     "not-hex!!",
			secret:  testSecret,
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := VerifySignature(tc.payload, tc.sig, tc.secret)
			if tc.wantErr && err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestProcessEventDedup proves dedup: the same event_id twice updates the
// payment exactly once. We detect "processed twice" by counting status updates
// through a fake that the second call must NOT reach.
func TestProcessEventDedup(t *testing.T) {
	repo := newFakeRepo()
	clock := func() time.Time { return testNow }

	// Seed a pending payment that the webhook will mark succeeded.
	p, err := New("pay-1", "ord-1", 1500, testNow)
	if err != nil {
		t.Fatalf("build payment: %v", err)
	}
	if err := repo.CreateWithIdempotencyKey(context.Background(), p, "key-1"); err != nil {
		t.Fatalf("seed: %v", err)
	}

	proc := NewWebhookProcessor(repo, clock)
	payload := []byte(`{"payment_id":"pay-1","status":"succeeded"}`)

	// First delivery: should process and flip status to succeeded.
	if err := proc.ProcessEvent(context.Background(), "evt-1", payload); err != nil {
		t.Fatalf("first process: %v", err)
	}
	got, _ := repo.GetPaymentByID(context.Background(), "pay-1")
	if got.Status != StatusSucceeded {
		t.Fatalf("after first: got %s, want succeeded", got.Status)
	}

	// Tamper the stored status to detect whether a redelivery reprocesses.
	_ = repo.UpdatePaymentStatus(context.Background(), "pay-1", StatusPending, testNow)

	// Second delivery of the SAME event id: must be a no-op (dedup), so the
	// status we just set to pending stays pending.
	if err := proc.ProcessEvent(context.Background(), "evt-1", payload); err != nil {
		t.Fatalf("second process: %v", err)
	}
	got, _ = repo.GetPaymentByID(context.Background(), "pay-1")
	if got.Status != StatusPending {
		t.Errorf("dedup failed: event was reprocessed, status=%s", got.Status)
	}
}
