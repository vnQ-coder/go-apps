package main

// TOPIC: Fan-out / Fan-in.
//
// WHAT:
//   FAN-OUT: multiple goroutines read from the SAME input channel, spreading the
//            work across them.
//   FAN-IN:  multiple goroutines write into ONE output channel, merging many
//            streams back into a single stream.
//
// WHY: Fan-out parallelizes a slow stage across cores. Fan-in lets a downstream
// consumer read a single merged channel without caring how many producers there
// were. Together they form a scalable processing shape.
//
// ANALOGY: A highway toll plaza. Fan-out = one incoming lane splitting into many
// toll booths so cars are served in parallel. Fan-in = those booths merging back
// into one road afterward. The merge must wait for ALL booths before declaring
// the road "closed for the night" (closing the merged channel).
//
// JS: You might Promise.all() a batch (fan-out) then flatten results (fan-in), but
// it's eager arrays, not live streams. Go fans in a continuous STREAM of values
// through a channel as they're produced, with true parallel producers.

import (
	"fmt"
	"sort"
	"sync"
)

// gen emits the numbers 1..n onto a channel, then closes it. This is our source.
func gen(n int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out)
		for i := 1; i <= n; i++ {
			out <- i
		}
	}()
	return out
}

// square is one worker of the FAN-OUT: it reads from `in` and emits squares.
// We will start several of these reading from the SAME `in` channel.
func square(in <-chan int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out)
		for v := range in {
			out <- v * v
		}
	}()
	return out
}

// merge is the FAN-IN: it combines many channels into one. A goroutine per input
// copies its values into `out`; a WaitGroup tracks when all inputs are drained so
// we know exactly when to close `out`.
func merge(inputs ...<-chan int) <-chan int {
	out := make(chan int)
	var wg sync.WaitGroup
	wg.Add(len(inputs))
	for _, in := range inputs {
		go func(c <-chan int) {
			defer wg.Done()
			for v := range c {
				out <- v
			}
		}(in)
	}
	// Closer goroutine: wait for every input copier, THEN close the merged channel.
	go func() {
		wg.Wait()
		close(out)
	}()
	return out
}

func main() {
	source := gen(9) // 1..9

	// FAN-OUT: three workers all consume from `source`. Go's channel receive is
	// safe for concurrent use, so the three `square` workers split the 9 items
	// among themselves automatically — whoever is free grabs the next value.
	w1 := square(source)
	w2 := square(source)
	w3 := square(source)

	// FAN-IN: merge the three result streams back into one channel.
	merged := merge(w1, w2, w3)

	// Drain the single merged stream. Sort for deterministic, readable output
	// (the order items pop out is nondeterministic across the 3 workers).
	var got []int
	for v := range merged {
		got = append(got, v)
	}
	sort.Ints(got)

	fmt.Println("fanned out to 3 workers, fanned back in to 1 stream")
	fmt.Println("squares 1..9:", got)
	fmt.Println("done")
}
