package main

// ============================================================================
// TOPIC: Idempotency Keys ("charge once" semantics)
// ----------------------------------------------------------------------------
// WHAT: An operation is IDEMPOTENT if doing it twice has the same effect as
//       doing it once. An "idempotency key" is a client-supplied unique ID
//       attached to a request so the server can recognize a retry and AVOID
//       performing the side effect (e.g. a charge) a second time.
//
// WHY:  Networks are unreliable. A client sends "charge $20", the charge
//       SUCCEEDS, but the response is lost. The client retries. Without
//       idempotency you charge $20 TWICE. With a key, the second request returns
//       the SAME stored result without charging again.
//
// HOW:  - Client generates a key once per logical operation (a UUID).
//       - Server keeps a "seen" set mapping key -> stored result.
//       - First time: do the work, store result under the key, return it.
//       - Repeat: skip the work, return the stored result.
//
// ANALOGY: A coat-check ticket. You hand it in and get YOUR coat. Hand the same
//          ticket again and you get the same coat — they don't fetch a new one.
//
// JS: Stripe's API uses an `Idempotency-Key` header exactly this way. In Express
//     you'd keep a Map (or Redis) of key -> response and short-circuit retries.
//
// REAL EQUIVALENT: the in-memory `seen` map below is, in production, a Redis
//   key with a TTL (SET key result NX EX 86400) or a unique-constrained table
//   `idempotency_keys(key PRIMARY KEY, response JSONB)`.
// ============================================================================

import (
	"fmt"
	"sync"
)

// chargeResult is what the operation returns and what we cache per key.
type chargeResult struct {
	ChargeID string
	Amount   int
}

// PaymentHandler dedups by idempotency key. `charges` counts REAL charges so we
// can prove the side effect happens exactly once.
type PaymentHandler struct {
	mu      sync.Mutex
	seen    map[string]chargeResult // key -> cached result
	charges int                     // how many times we actually charged
	nextID  int
}

func NewPaymentHandler() *PaymentHandler {
	return &PaymentHandler{seen: make(map[string]chargeResult)}
}

// Charge is the idempotent handler. `key` is the client's idempotency key.
func (h *PaymentHandler) Charge(key string, amount int) (chargeResult, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	// 1) Have we seen this key? Return the stored result; do NOT re-charge.
	if res, ok := h.seen[key]; ok {
		return res, true // true == "this was a deduplicated replay"
	}

	// 2) First time: perform the side effect (the actual charge).
	h.charges++
	h.nextID++
	res := chargeResult{
		ChargeID: fmt.Sprintf("ch_%03d", h.nextID),
		Amount:   amount,
	}
	// 3) Store under the key BEFORE returning so any retry is covered.
	h.seen[key] = res
	return res, false
}

func main() {
	fmt.Println("== Idempotency Keys demo ==")
	h := NewPaymentHandler()

	// The client decides ONE key for ONE logical purchase, then may retry it.
	const key = "order-42-attempt"

	// First send: actually charges.
	r1, replay1 := h.Charge(key, 20)
	fmt.Printf("send #1: charge=%s amount=%d replay=%v\n", r1.ChargeID, r1.Amount, replay1)

	// Simulate two retries (lost responses / impatient client) with SAME key.
	for i := 2; i <= 3; i++ {
		r, replay := h.Charge(key, 20)
		fmt.Printf("send #%d: charge=%s amount=%d replay=%v (no new charge)\n", i, r.ChargeID, r.Amount, replay)
	}

	// A DIFFERENT key is a DIFFERENT operation and DOES charge.
	r4, _ := h.Charge("order-99", 75)
	fmt.Printf("send w/ new key: charge=%s amount=%d\n", r4.ChargeID, r4.Amount)

	fmt.Printf("\nTotal REAL charges performed: %d (expected 2 — one per unique key)\n", h.charges)

	// Concurrency note: the mutex makes check-and-store atomic. COMMON MISTAKE:
	// "check seen" and "store result" as two separate unlocked steps — two
	// simultaneous retries could both miss and both charge. CORRECT: hold the
	// lock across the whole check-do-store, as above. (Redis SET NX gives the
	// same atomicity at the datastore level.)
	fmt.Println("Done.")
}
