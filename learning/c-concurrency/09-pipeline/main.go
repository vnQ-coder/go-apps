package main

// TOPIC: Pipeline — stages connected by channels.
//
// WHAT: A pipeline is a series of STAGES, each a function that takes an inbound
// channel, does some work on each value, and returns an outbound channel for the
// next stage. Data flows left to right; each stage runs in its own goroutine, so
// all stages process concurrently like an assembly line.
//
// WHY: Pipelines decompose a transformation into small, testable, composable
// steps. While stage 3 works on item #1, stage 2 can already be working on item
// #2 and stage 1 on item #3 — overlapping work for higher throughput.
//
// ANALOGY: A car factory assembly line. Station 1 attaches wheels, station 2
// paints, station 3 inspects. Each station works on a DIFFERENT car at the same
// moment; cars flow down the belt from station to station.
//
// JS: Comparable to chaining async iterators / generators
// (`for await` piping through transform generators) or stream.pipeline(). Go's
// version runs each stage as a genuinely parallel goroutine connected by typed,
// blocking channels — with natural backpressure built in.

import "fmt"

// STAGE 1 (source): emit the input numbers, then close.
func generate(nums ...int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out) // closing propagates "end of stream" to the next stage
		for _, n := range nums {
			out <- n
		}
	}()
	return out
}

// STAGE 2: double each number.
func double(in <-chan int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out)
		for v := range in { // ends when the previous stage closes `in`
			out <- v * 2
		}
	}()
	return out
}

// STAGE 3: add ten to each number.
func addTen(in <-chan int) <-chan int {
	out := make(chan int)
	go func() {
		defer close(out)
		for v := range in {
			out <- v + 10
		}
	}()
	return out
}

func main() {
	// Compose the stages. Note how the output of one is the input of the next.
	// Each stage is a goroutine; closing cascades cleanly down the line so every
	// stage terminates and no goroutine leaks. The result order is PRESERVED
	// because a single goroutine per stage processes items in sequence.
	stage1 := generate(1, 2, 3, 4, 5)
	stage2 := double(stage1) // 2 4 6 8 10
	stage3 := addTen(stage2) // 12 14 16 18 20

	// The final consumer drains the last stage. Output is deterministic here
	// (order preserved), so no sorting needed.
	fmt.Println("pipeline: n -> (n*2) -> (+10)")
	for v := range stage3 {
		fmt.Println("out:", v)
	}
	fmt.Println("done")
}
