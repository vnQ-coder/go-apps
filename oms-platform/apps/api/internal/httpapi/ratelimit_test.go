package httpapi

import (
	"testing"
	"time"
)

func TestKeyedLimiterIsolatesClients(t *testing.T) {
	// 0 tokens/sec, burst 2 => each key gets exactly 2 requests, then 429.
	kl := newKeyedLimiter(0, 2, time.Minute)
	now := time.Unix(0, 0)

	// Client A burns its 2 tokens.
	if !kl.allow("key:A", now) || !kl.allow("key:A", now) {
		t.Fatal("client A should get its first 2 requests")
	}
	if kl.allow("key:A", now) {
		t.Error("client A should be limited after its burst")
	}

	// Client B is unaffected by A exhausting its bucket.
	if !kl.allow("key:B", now) || !kl.allow("key:B", now) {
		t.Error("client B must have its OWN budget, independent of A")
	}
	if kl.allow("key:B", now) {
		t.Error("client B should be limited after ITS burst")
	}
}

func TestKeyedLimiterEvictsStaleBuckets(t *testing.T) {
	kl := newKeyedLimiter(1, 1, time.Minute)
	t0 := time.Unix(0, 0)
	kl.allow("key:A", t0)
	if len(kl.buckets) != 1 {
		t.Fatalf("expected 1 bucket, got %d", len(kl.buckets))
	}
	// Access far in the future for a different key: the sweep should evict A.
	kl.allow("key:B", t0.Add(2*time.Minute))
	if _, exists := kl.buckets["key:A"]; exists {
		t.Error("stale bucket A should have been evicted by the lazy sweep")
	}
}
