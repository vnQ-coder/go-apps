package main

// ============================================================================
// TOPIC: Optimistic vs Pessimistic Locking (the LOST UPDATE problem)
// ----------------------------------------------------------------------------
// THE PROBLEM — "lost update":
//   Two requests read the same row, both compute a new value from the OLD value,
//   and both write back. The second write silently overwrites the first. One
//   update is LOST. Example: two people add $50 to a $100 balance; the right
//   answer is $200, but a lost update leaves it at $150.
//
// TWO STRATEGIES TO PREVENT IT:
//
//   PESSIMISTIC: "assume conflict WILL happen, so lock first."
//     Acquire an exclusive lock, then read-modify-write while holding it, then
//     release. Others WAIT. Simple and always-correct, but reduces concurrency
//     and risks deadlocks. SQL: SELECT ... FOR UPDATE (locks the row).
//     Here: a sync.Mutex held across the whole read-modify-write.
//
//   OPTIMISTIC: "assume conflict is RARE, so don't lock — detect & retry."
//     Read the row AND its version. Write only if the version is still what you
//     read (compare-and-swap). If someone changed it, your version is stale, the
//     write FAILS, and you retry from a fresh read. SQL:
//        UPDATE accounts SET balance=$new, version=version+1
//        WHERE id=$id AND version=$expected;   -- 0 rows updated == conflict
//
// ANALOGY:
//   Pessimistic = locking the bathroom door; others queue outside.
//   Optimistic  = editing a Google Doc and getting "document changed, reload"
//                 only if someone else saved while you were typing.
//
// JS: Optimistic locking is what TypeORM's @VersionColumn / Mongoose's __v field
//     implement. Pessimistic is `repo.findOne({ lock: { mode: 'pessimistic_write' }})`.
// ============================================================================

import (
	"fmt"
	"sync"
)

// account is a versioned row. `version` bumps on every successful write — the
// heart of optimistic concurrency control.
type account struct {
	balance int
	version int
}

// ---------------------------------------------------------------------------
//  1. THE RACE (no protection) — demonstrates a LOST UPDATE.
//     Each goroutine reads, adds, and writes back without coordination.
//
// ---------------------------------------------------------------------------
func demoLostUpdate() {
	acc := &account{balance: 100}
	var start sync.WaitGroup // used to release all goroutines at once
	start.Add(1)
	var done sync.WaitGroup

	for i := 0; i < 50; i++ {
		done.Add(1)
		go func() {
			defer done.Done()
			start.Wait()       // line everyone up to maximize the race
			old := acc.balance // READ
			// (no lock, no version check) MODIFY
			acc.balance = old + 1 // WRITE — may clobber a concurrent write
		}()
	}
	start.Done()
	done.Wait()
	// Expected if correct: 150. Race usually yields LESS — updates were lost.
	fmt.Printf("[race]        50 deposits of 1 onto 100 -> %d (expected 150; usually less = lost updates)\n", acc.balance)
}

// ---------------------------------------------------------------------------
// 2) PESSIMISTIC — hold a mutex across the entire read-modify-write.
// ---------------------------------------------------------------------------
func demoPessimistic() {
	acc := &account{balance: 100}
	var mu sync.Mutex // models SELECT ... FOR UPDATE
	var wg sync.WaitGroup

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mu.Lock()             // acquire exclusive lock; others block here
			old := acc.balance    // READ  (safe — we hold the lock)
			acc.balance = old + 1 // MODIFY + WRITE
			mu.Unlock()           // release; next waiter proceeds
		}()
	}
	wg.Wait()
	fmt.Printf("[pessimistic] always correct via locking            -> %d\n", acc.balance)
}

// ---------------------------------------------------------------------------
//  3. OPTIMISTIC — compare-and-swap on a version, retry on conflict.
//     We protect the CAS itself with a tiny mutex only to make the check+swap
//     atomic (a real DB does this atomically inside the UPDATE statement).
//
// ---------------------------------------------------------------------------
func demoOptimistic() {
	acc := &account{balance: 100}
	var cas sync.Mutex // stands in for the DB's atomic conditional UPDATE
	var wg sync.WaitGroup
	var retries int
	var retryMu sync.Mutex

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for { // retry loop — keep going until our write wins
				// READ a snapshot (balance + version) WITHOUT locking long-term.
				cas.Lock()
				readBal := acc.balance
				readVer := acc.version
				cas.Unlock()

				newBal := readBal + 1 // MODIFY locally, outside any lock

				// CONDITIONAL WRITE: succeed only if version is unchanged.
				cas.Lock()
				if acc.version == readVer { // nobody wrote since our read
					acc.balance = newBal
					acc.version = readVer + 1 // bump version
					cas.Unlock()
					return // committed
				}
				cas.Unlock()
				// Version moved -> stale read -> conflict. Retry from scratch.
				retryMu.Lock()
				retries++
				retryMu.Unlock()
			}
		}()
	}
	wg.Wait()
	fmt.Printf("[optimistic]  correct via version CAS + retry        -> %d (took %d retries)\n", acc.balance, retries)
}

func main() {
	fmt.Println("== Optimistic vs Pessimistic Locking demo ==")
	demoLostUpdate()
	demoPessimistic()
	demoOptimistic()
	// TAKEAWAY:
	//   - Pessimistic: fewer retries, lower concurrency, risk of contention.
	//   - Optimistic:  high concurrency, but wasted work under heavy contention
	//     (notice the retry count). Choose based on how often conflicts happen.
	fmt.Println("Done.")
}
