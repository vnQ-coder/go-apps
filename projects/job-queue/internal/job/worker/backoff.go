package worker

import (
	"math"
	"time"
)

// Backoff computes how long to wait before retrying after a failed attempt.
//
// WHAT: exponential backoff — base * 2^(attempt-1), capped at max.
//
// WHY exponential: if a downstream dependency (an email API, say) is having a
// bad minute, hammering it every second makes things worse. Backing off
// geometrically gives it room to recover while still eventually retrying.
//
// Analogy: knocking on a door. No answer? Wait a bit longer each time instead
// of pounding continuously.
//
// `attempt` here is the attempt number that JUST FAILED (1-based). So after the
// 1st failure we wait `base`, after the 2nd `2*base`, the 3rd `4*base`, etc.
//
// JS: BullMQ exposes this as `{ backoff: { type: 'exponential', delay } }`.
// This function is that policy, written out.
type Backoff struct {
	Base time.Duration // Delay after the first failure.
	Max  time.Duration // Ceiling so we never wait absurdly long.
}

// DefaultBackoff is a sensible production default: 1s, 2s, 4s, 8s … up to 1m.
var DefaultBackoff = Backoff{Base: 1 * time.Second, Max: 1 * time.Minute}

// Delay returns the wait duration after `attempt` failures (attempt >= 1).
func (b Backoff) Delay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	// 2^(attempt-1) as a float to detect overflow before it bites.
	mult := math.Pow(2, float64(attempt-1))
	d := time.Duration(float64(b.Base) * mult)
	// Guard against overflow (very large attempt) flipping the sign negative.
	if d <= 0 || d > b.Max {
		return b.Max
	}
	return d
}
