package main

// TOPIC: Buffered vs unbuffered channels — the blocking semantics.
//
// WHAT:
//   make(chan T)      -> UNBUFFERED: capacity 0. A send blocks until a receiver
//                        is ready; a receive blocks until a sender is ready. It
//                        is a synchronous, rendezvous hand-off.
//   make(chan T, N)   -> BUFFERED: capacity N. A send succeeds immediately as
//                        long as the buffer has room; it only blocks when FULL.
//                        A receive blocks only when the buffer is EMPTY.
//
// WHY: Unbuffered channels SYNCHRONIZE two goroutines (both must meet). Buffered
// channels DECOUPLE them, smoothing bursts so a fast producer can run ahead of a
// slower consumer up to N items.
//
// ANALOGY: Unbuffered = handing a baton directly to the next runner; you cannot
// let go until they grip it. Buffered(N) = a shelf with N slots; you drop the
// baton on the shelf and keep moving — until the shelf is full, then you wait.
//
// JS: A Promise is "buffered" in spirit — resolving it stores the value for a
// later .then(), the producer never blocks. Go lets you CHOOSE: unbuffered for
// strict synchronization, buffered for throughput. JS gives you no blocking
// send at all.

import (
	"fmt"
	"sync"
	"time"
)

func main() {
	// ---- BUFFERED: sends do not block while there is room ----
	buf := make(chan int, 3) // capacity 3
	buf <- 10                // ok, buffer: [10]
	buf <- 20                // ok, buffer: [10 20]
	buf <- 30                // ok, buffer: [10 20 30] now FULL
	// buf <- 40             // would BLOCK forever here (deadlock) — buffer full,
	//                          no receiver. Left commented so the program runs.
	fmt.Printf("buffered channel len=%d cap=%d (filled without any receiver)\n",
		len(buf), cap(buf))
	fmt.Println("drained:", <-buf, <-buf, <-buf) // 10 20 30 in FIFO order

	// ---- UNBUFFERED: send and receive must rendezvous ----
	// We prove the hand-off is synchronous: the sender cannot proceed past its
	// send until the receiver has taken the value.
	un := make(chan string) // capacity 0
	var wg sync.WaitGroup
	wg.Add(1)

	go func() {
		defer wg.Done()
		fmt.Println("[sender] about to send (will block until received)")
		un <- "baton" // blocks until main receives
		fmt.Println("[sender] send completed — receiver had taken it")
	}()

	// Sleep so we can SEE the sender parked, waiting for us. The sender is blocked
	// on its send the whole time; only our receive below releases it.
	time.Sleep(50 * time.Millisecond)
	fmt.Println("[main] sleeping done, now receiving")
	got := <-un // rendezvous happens here
	fmt.Printf("[main] received %q\n", got)

	wg.Wait()

	// KEY TAKEAWAY:
	//   unbuffered -> use when you need a GUARANTEE the other side processed it.
	//   buffered   -> use to absorb bursts / avoid lock-step coupling.
	fmt.Println("done")
}
