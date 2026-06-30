package main

// ============================================================================
// TOPIC: Rate Limiting — Token Bucket (built from scratch)
// ----------------------------------------------------------------------------
// WHAT: A token-bucket limiter holds a bucket with a maximum CAPACITY of tokens.
//       Each request must take ONE token to proceed. Tokens REFILL at a steady
//       rate (e.g. 5 per second). If the bucket is empty, the request is DENIED
//       (or must wait). Capacity allows short BURSTS; the refill rate caps the
//       sustained average.
//
// WHY:  Protect a service from being overwhelmed and enforce fair usage / API
//       quotas. Token bucket is popular because it permits bursts up to
//       `capacity` while still bounding the long-run rate to `refillRate`.
//
// TWO KNOBS:
//   capacity   — max tokens (the biggest instantaneous burst you allow)
//   refillRate — tokens added per second (the sustained throughput ceiling)
//
// ANALOGY: A bucket under a slow, steady tap. Each request scoops one cup. If
//          the bucket has water you go; if it's dry you wait for the tap to add
//          more. A full bucket lets a thirsty crowd drink all at once (burst).
//
// JS: Same idea as the `bottleneck` library or a hand-rolled limiter using
//     setInterval to add tokens and a counter you decrement per request.
//
// IMPLEMENTATION: a background goroutine refills under a mutex; Allow() tries to
//   take a token. (A common alternative computes refill lazily from elapsed time
//   on each call — no goroutine. We use the goroutine version as the prompt asks
//   and stop it cleanly with a done channel.)
// ============================================================================

import (
	"fmt"
	"sync"
	"time"
)

// TokenBucket is a from-scratch token-bucket rate limiter.
type TokenBucket struct {
	mu       sync.Mutex
	tokens   int           // current tokens available
	capacity int           // max tokens
	done     chan struct{} // closed to stop the refill goroutine
	once     sync.Once
}

// NewTokenBucket starts with a FULL bucket and launches a refiller that adds
// `perTick` tokens every `tick`. e.g. perTick=1, tick=100ms -> 10 tokens/sec.
func NewTokenBucket(capacity, perTick int, tick time.Duration) *TokenBucket {
	tb := &TokenBucket{
		tokens:   capacity, // start full so an initial burst is allowed
		capacity: capacity,
		done:     make(chan struct{}),
	}
	go tb.refill(perTick, tick)
	return tb
}

// refill runs in the background, topping up tokens up to capacity.
func (tb *TokenBucket) refill(perTick int, tick time.Duration) {
	ticker := time.NewTicker(tick)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			tb.mu.Lock()
			tb.tokens += perTick
			if tb.tokens > tb.capacity {
				tb.tokens = tb.capacity // never overflow the bucket
			}
			tb.mu.Unlock()
		case <-tb.done:
			return // clean shutdown — no leaked goroutine
		}
	}
}

// Allow tries to consume one token. Returns true if the request may proceed.
// This is the non-blocking "deny when empty" variant.
func (tb *TokenBucket) Allow() bool {
	tb.mu.Lock()
	defer tb.mu.Unlock()
	if tb.tokens > 0 {
		tb.tokens-- // take a token
		return true
	}
	return false // bucket empty -> deny
}

// Stop ends the refill goroutine. Safe to call once.
func (tb *TokenBucket) Stop() {
	tb.once.Do(func() { close(tb.done) })
}

func main() {
	fmt.Println("== Token Bucket Rate Limiter demo ==")

	// Capacity 5, refilling 1 token every 50ms (= 20 tokens/sec sustained).
	tb := NewTokenBucket(5, 1, 50*time.Millisecond)
	defer tb.Stop()

	// 1) BURST: fire 8 requests instantly. Bucket holds 5 -> first 5 allowed,
	//    next 3 denied (refill hasn't happened yet).
	fmt.Println("Burst of 8 immediate requests (capacity 5):")
	allowed, denied := 0, 0
	for i := 1; i <= 8; i++ {
		if tb.Allow() {
			allowed++
			fmt.Printf("  req %d: ALLOW\n", i)
		} else {
			denied++
			fmt.Printf("  req %d: DENY (bucket empty)\n", i)
		}
	}
	fmt.Printf("  -> %d allowed, %d denied\n", allowed, denied)

	// 2) WAIT for the tap to refill, then we can proceed again.
	fmt.Println("\nSleeping 220ms to let ~4 tokens refill...")
	time.Sleep(220 * time.Millisecond)
	allowed = 0
	for i := 1; i <= 6; i++ {
		if tb.Allow() {
			allowed++
		}
	}
	fmt.Printf("After refill, %d of 6 requests allowed (bounded by refilled tokens)\n", allowed)

	// 3) SUSTAINED rate: hammer for a while; long-run throughput converges to the
	//    refill rate, not the burst size. We pace requests faster than refill so
	//    most get denied, proving the average is capped.
	fmt.Println("\nSustained hammer for 300ms (requesting every 10ms):")
	allowed, denied = 0, 0
	deadline := time.Now().Add(300 * time.Millisecond)
	for time.Now().Before(deadline) {
		if tb.Allow() {
			allowed++
		} else {
			denied++
		}
		time.Sleep(10 * time.Millisecond)
	}
	fmt.Printf("  -> %d allowed, %d denied over 300ms (allowed ~ refillRate*time)\n", allowed, denied)

	fmt.Println("Done.")
}
