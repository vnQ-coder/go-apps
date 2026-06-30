package main

// TOPIC: Worker pool — the canonical fan-out with a FIXED number of workers.
//
// WHAT: Instead of spawning one goroutine per job (which could be millions), you
// start N worker goroutines that all pull from a shared `jobs` channel and push
// to a shared `results` channel. N bounds your concurrency.
//
// WHY: Unbounded goroutines can exhaust memory, file handles, or hammer a
// downstream service. A pool gives you CONTROLLED parallelism — exactly N things
// in flight at once, no more.
//
// ANALOGY: A call center with N agents and one queue of incoming calls. Each free
// agent grabs the next call. Hiring 3 agents means at most 3 calls handled at
// once, regardless of how many are waiting — the queue (channel) buffers the rest.
//
// JS: You'd emulate this with a concurrency-limited queue (e.g. p-limit) over a
// pool of promises. There's no real parallelism — N "workers" still share one
// thread and interleave on I/O. Go's N workers run on N cores for CPU-bound work.

import (
	"fmt"
	"sort"
	"sync"
)

// worker pulls jobs until the `jobs` channel is closed and drained (range ends),
// then returns. Many copies of this run at once.
//
//	jobs    <-chan int : receive-only -> a worker only consumes jobs
//	results chan<- int : send-only    -> a worker only produces results
func worker(id int, jobs <-chan int, results chan<- int, wg *sync.WaitGroup) {
	defer wg.Done()
	for j := range jobs { // blocks for next job; loop ends when jobs is closed
		results <- j * j // the "work": square the number
		_ = id           // (id available for logging if desired)
	}
}

func main() {
	const numWorkers = 3
	const numJobs = 9

	jobs := make(chan int, numJobs)    // buffered so we can enqueue without blocking
	results := make(chan int, numJobs) // buffered so workers never block sending
	var wg sync.WaitGroup

	// 1) Start the fixed pool of workers. They block on `range jobs` until work
	//    appears, so launching them before sending jobs is fine.
	for w := 1; w <= numWorkers; w++ {
		wg.Add(1)
		go worker(w, jobs, results, &wg)
	}

	// 2) Enqueue all jobs, then CLOSE the jobs channel. Closing is the signal that
	//    tells every worker's `range` loop to finish once the queue is empty.
	//    MISTAKE: forgetting to close jobs -> workers block forever on range ->
	//    wg.Wait() never returns -> deadlock/hang.
	for j := 1; j <= numJobs; j++ {
		jobs <- j
	}
	close(jobs)

	// 3) Close `results` once ALL workers are done, in a SEPARATE goroutine. We
	//    cannot Wait() here on the main goroutine before draining results, or the
	//    workers could block on a full results channel. The closer goroutine waits
	//    for the pool, then closes results so our range below terminates.
	go func() {
		wg.Wait()
		close(results)
	}()

	// 4) Drain results until closed. Collect, then sort for deterministic output.
	var collected []int
	for r := range results {
		collected = append(collected, r)
	}
	sort.Ints(collected)

	fmt.Printf("%d workers processed %d jobs\n", numWorkers, numJobs)
	fmt.Println("squares:", collected)
	fmt.Println("done")
}
