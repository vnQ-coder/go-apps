package main

// TOPIC: select — wait on MULTIPLE channel operations at once.
//
// WHAT: `select` blocks until one of its `case` channel operations can proceed,
// then runs that case. If several are ready, it picks one at RANDOM (fairness).
// Special cases:
//   default:                    runs if NO case is ready -> makes select non-blocking.
//   case <-time.After(d):       fires after duration d -> implements a TIMEOUT.
//
// WHY: A goroutine often needs to react to whichever event happens first — data
// on channel A, data on channel B, a cancellation signal, or a timeout. `select`
// is the multiplexer for that.
//
// ANALOGY: A receptionist watching several phone lines. They answer whichever
// rings first. If none rings and they have a "default" (do paperwork), they do
// that instead of sitting idle. A kitchen timer (time.After) is one of the lines:
// if nothing else rings before it dings, they act on the timeout.
//
// JS: Closest analog is `Promise.race([a, b, timeout])` — react to whichever
// settles first. But `select` can also be NON-blocking via `default` (no JS
// equivalent in one expression) and integrates with cancellation channels.

import (
	"fmt"
	"time"
)

func main() {
	fast := make(chan string)
	slow := make(chan string)

	go func() { time.Sleep(20 * time.Millisecond); fast <- "fast result" }()
	go func() { time.Sleep(80 * time.Millisecond); slow <- "slow result" }()

	// ---- 1) Multiplex: take whichever arrives first, repeatedly ----
	// We expect "fast" then "slow" because of the sleeps above.
	for received := 0; received < 2; received++ {
		select {
		case v := <-fast:
			fmt.Println("got from fast channel:", v)
		case v := <-slow:
			fmt.Println("got from slow channel:", v)
		}
	}

	// ---- 2) default: non-blocking poll ----
	// Nothing is queued on this channel, so default runs immediately instead of
	// blocking. Great for "try to grab work, else do something else".
	idle := make(chan int)
	select {
	case n := <-idle:
		fmt.Println("unexpectedly got", n)
	default:
		fmt.Println("nothing ready -> default branch (non-blocking)")
	}

	// ---- 3) timeout via time.After ----
	// time.After(d) returns a channel that delivers ONE value after d. We race a
	// slow operation against it; whichever fires first wins.
	tooSlow := make(chan string)
	go func() { time.Sleep(200 * time.Millisecond); tooSlow <- "done eventually" }()

	select {
	case v := <-tooSlow:
		fmt.Println("operation finished in time:", v)
	case <-time.After(50 * time.Millisecond):
		// MISTAKE to avoid: re-using one time.After across many loop iterations
		// resets the deadline each time. For a single shot like this it is fine.
		fmt.Println("timed out after 50ms waiting for the slow operation")
	}

	fmt.Println("done")
}
