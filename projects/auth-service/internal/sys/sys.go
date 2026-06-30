// Package sys holds tiny "system" adapters — the real implementations of the
// auth ports for things like the current time and ID generation. They're
// trivial, but isolating them means the core depends on interfaces (Clock,
// IDGenerator) and tests substitute fakes, while production plugs in these.
package sys

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// RealClock returns the actual wall-clock time. Satisfies auth.Clock.
//
// JS: a thin wrapper over Date.now(), injected so tests can fake time.
type RealClock struct{}

// Now returns the current UTC time. We standardize on UTC everywhere to avoid
// timezone bugs in token expiry math.
func (RealClock) Now() time.Time { return time.Now().UTC() }

// UUIDGen generates random 128-bit IDs rendered as hex. We avoid a third-party
// UUID dependency: crypto/rand + hex gives an opaque, collision-resistant,
// unguessable ID. Satisfies auth.IDGenerator.
//
// JS: like crypto.randomUUID(), here hand-rolled from randomBytes.
type UUIDGen struct{}

// NewID returns a 32-char hex string (128 bits of entropy).
func (UUIDGen) NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failing is catastrophic and essentially never happens;
		// panicking here is acceptable because a broken RNG must not silently
		// produce weak IDs.
		panic("sys: crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}
