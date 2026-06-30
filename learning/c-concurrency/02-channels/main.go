package main

// TOPIC: Channels — typed pipes that goroutines use to communicate.
//
// WHAT: A channel `chan T` carries values of type T between goroutines.
//   ch <- v      // SEND v into ch
//   v := <-ch    // RECEIVE a value from ch
//   close(ch)    // no more values will ever be sent
//
// WHY: Go's motto is "Don't communicate by sharing memory; share memory by
// communicating." Instead of locking shared variables, you hand data to another
// goroutine through a channel. The channel itself is safe for concurrent use.
//
// ANALOGY: A channel is a conveyor belt between two kitchen stations. One cook
// places a plate on the belt (send); the next station takes it off (receive). An
// unbuffered belt has room for exactly nothing — the sender must wait until a
// receiver is physically there to take the plate, hand-to-hand. `close` is the
// manager flipping the belt off and shouting "that was the last plate!".
//
// JS: The nearest analogs are async generators / streams or a Promise that
// resolves once. But JS has no built-in blocking hand-off between concurrent
// threads, because there is only one thread. A Go receive `<-ch` genuinely PARKS
// the goroutine until data arrives, then resumes it — no callback, no .then().

import "fmt"

// Channel DIRECTION in a signature documents and enforces intent:
//
//	chan<- int  = send-only (this function may only send)
//	<-chan int  = receive-only (this function may only receive)
//
// The compiler rejects misuse. This is great for API clarity.
func produce(out chan<- int, n int) {
	for i := 1; i <= n; i++ {
		out <- i * i // send the square of i
	}
	close(out) // CRUCIAL: tell receivers no more values are coming.
	// Only the SENDER should close, and only once. Closing twice, or sending on a
	// closed channel, panics. Receiving from a closed channel never blocks: it
	// yields the zero value with ok=false.
}

func main() {
	ch := make(chan int) // unbuffered channel of ints

	// Launch the producer concurrently. If we called produce() directly (no `go`),
	// it would block on the first send forever because nobody is receiving yet ->
	// deadlock. The goroutine lets producer and consumer run together.
	go produce(ch, 5)

	// `range` over a channel receives values until the channel is CLOSED and
	// drained, then the loop ends cleanly. This is the idiomatic consumer loop.
	// JS: like `for await (const x of asyncIterable)` — but real blocking, not
	// microtask-scheduled callbacks.
	sum := 0
	for v := range ch {
		fmt.Printf("received: %d\n", v)
		sum += v
	}
	fmt.Printf("channel closed; sum of squares = %d\n", sum)

	// The comma-ok form, used WITHOUT range, to detect closure explicitly:
	done := make(chan string)
	go func() { done <- "task finished"; close(done) }()
	msg, ok := <-done
	fmt.Printf("got %q (channel still open? %v)\n", msg, ok) // ok=true: real value
	msg, ok = <-done
	fmt.Printf("got %q (channel still open? %v)\n", msg, ok) // ok=false: closed+empty
}
