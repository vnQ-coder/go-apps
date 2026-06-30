package payment

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// ErrBadSignature is returned when a webhook payload's HMAC signature does not
// match what we compute with the shared secret. A mismatch means the request is
// forged or tampered with, so we reject it (HTTP 401). It is a sentinel so the
// handler can map it precisely.
var ErrBadSignature = errors.New("invalid webhook signature")

// VerifySignature checks that signatureHeader is a valid HMAC-SHA256 (hex) of
// payload under secret. This is how we authenticate that a webhook genuinely
// came from our payment provider: only someone who knows the shared secret can
// produce a matching signature, and any change to the body changes the MAC.
//
// Two subtle-but-critical details:
//   - We compare with hmac.Equal, which is CONSTANT-TIME. A naive == compares
//     byte-by-byte and returns early on the first mismatch; an attacker can time
//     those early returns to recover the expected MAC one byte at a time. Always
//     use constant-time comparison for secrets/MACs.
//   - We compare the raw MAC BYTES (after hex-decoding the header), not the hex
//     strings, so casing/format quirks in the header don't matter.
func VerifySignature(payload []byte, signatureHeader string, secret string) error {
	// Compute the expected MAC over the exact bytes we received.
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	expected := mac.Sum(nil)

	// The header is the provider's hex-encoded MAC. If it isn't valid hex it
	// can't possibly match — reject.
	got, err := hex.DecodeString(signatureHeader)
	if err != nil {
		return ErrBadSignature
	}
	if !hmac.Equal(expected, got) {
		return ErrBadSignature
	}
	return nil
}

// SignPayload is the inverse helper: produce the hex HMAC a sender would put in
// the signature header. We expose it mainly so tests (and the provider stub) can
// generate correct signatures without re-implementing the scheme.
func SignPayload(payload []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

// webhookEvent is the minimal shape we parse out of a provider webhook body. A
// real provider sends much more; we only need enough to know which payment to
// update and to what. Keeping this DTO separate from the domain keeps the wire
// contract decoupled from our internal model.
type webhookEvent struct {
	PaymentID string `json:"payment_id"`
	Status    Status `json:"status"` // expected: "succeeded" or "failed"
}

// WebhookProcessor applies a verified webhook to our state. It is DEDUPLICATED:
// providers deliver at-least-once, so the same event_id can arrive repeatedly.
// We record processed event ids and short-circuit repeats so the side effect
// (status update) happens exactly once.
type WebhookProcessor struct {
	repo Repository
	now  func() time.Time
}

// NewWebhookProcessor wires the processor. now is injected for the same
// testability reasons as the service's clock.
func NewWebhookProcessor(repo Repository, now func() time.Time) *WebhookProcessor {
	return &WebhookProcessor{repo: repo, now: now}
}

// ProcessEvent applies one webhook event idempotently.
//
// Order of operations matters for dedup:
//  1. Try to record eventID as processed. If it was ALREADY recorded, the repo
//     returns ErrEventAlreadyProcessed and we return nil — a replay is a
//     successful no-op. Doing this FIRST (before the status update) means the
//     insert acts as a claim/lock on the event: a redelivery can't slip past.
//  2. Parse the payload and update the referenced payment's status.
//
// Note the tradeoff: recording-then-applying means a crash between step 1 and 2
// would drop the event. For a learning project that's acceptable; a production
// system would do both in one transaction (or use an outbox). We call this out
// rather than hiding it.
func (p *WebhookProcessor) ProcessEvent(ctx context.Context, eventID string, payload []byte) error {
	if err := p.repo.MarkWebhookProcessed(ctx, eventID, p.now()); err != nil {
		if errors.Is(err, ErrEventAlreadyProcessed) {
			return nil // dedup: already handled, nothing more to do
		}
		return fmt.Errorf("record webhook event: %w", err)
	}

	var ev webhookEvent
	if err := json.Unmarshal(payload, &ev); err != nil {
		return fmt.Errorf("decode webhook payload: %w", err)
	}
	if ev.PaymentID == "" {
		return errors.New("webhook payload missing payment_id")
	}

	// Confirm the payment exists (gives a clean ErrNotFound rather than a silent
	// no-op update) and then persist the new status.
	if _, err := p.repo.GetPaymentByID(ctx, ev.PaymentID); err != nil {
		return fmt.Errorf("load payment for webhook: %w", err)
	}
	if err := p.repo.UpdatePaymentStatus(ctx, ev.PaymentID, ev.Status, p.now()); err != nil {
		return fmt.Errorf("apply webhook status: %w", err)
	}
	return nil
}

// WebhookHandler is the HTTP adapter for POST /webhooks/payment. It is THIN: it
// reads and size-caps the body, verifies the signature, pulls the event id, and
// delegates to the processor. The secret is injected (never hardcoded) so it can
// come from config/secrets management.
type WebhookHandler struct {
	processor *WebhookProcessor
	secret    string
	logger    *slog.Logger
}

// NewWebhookHandler wires the handler. The integrator constructs this and mounts
// it on their mux. logger may be nil; we fall back to slog.Default.
func NewWebhookHandler(processor *WebhookProcessor, secret string, logger *slog.Logger) *WebhookHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &WebhookHandler{processor: processor, secret: secret, logger: logger}
}

// signatureHeader / eventIDHeader are the headers we expect from the provider.
const (
	signatureHeader = "X-Signature"
	eventIDHeader   = "X-Event-Id"
)

// ServeHTTP makes WebhookHandler an http.Handler so the integrator can mount it
// directly: mux.Handle("POST /webhooks/payment", h).
//
// Status code contract:
//   - 401 on a bad/missing signature (the body is not authentic),
//   - 400 on an unreadable body or processing/decoding error,
//   - 200 on success OR dedup (a replayed event is still "accepted").
func (h *WebhookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Cap the body so a malicious sender can't OOM us. We must read the FULL raw
	// bytes (not a decoded struct) because the signature is computed over the
	// exact payload — decoding first would lose the original byte sequence.
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20) // 1 MiB
	payload, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}

	// Authenticate BEFORE doing any work or trusting any field in the body.
	if err := VerifySignature(payload, r.Header.Get(signatureHeader), h.secret); err != nil {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}

	eventID := r.Header.Get(eventIDHeader)
	if eventID == "" {
		http.Error(w, "missing event id", http.StatusBadRequest)
		return
	}

	if err := h.processor.ProcessEvent(r.Context(), eventID, payload); err != nil {
		// Processing failed (bad payload, unknown payment, DB error). We log the
		// detail server-side and return 400 without leaking internals. Returning
		// non-2xx tells the provider to retry, which is usually what we want for
		// a transient DB hiccup.
		h.logger.ErrorContext(r.Context(), "webhook processing failed", "err", err, "event_id", eventID)
		http.Error(w, "processing failed", http.StatusBadRequest)
		return
	}

	w.WriteHeader(http.StatusOK)
}
