package main

// ============================================================================
// TOPIC: Connection Pooling (the concept)
// ----------------------------------------------------------------------------
// WHAT: A connection pool is a FIXED set of reusable, already-open connections.
//       Instead of opening a brand-new DB connection for every query, you BORROW
//       one from the pool, use it, and RETURN it for the next caller.
//
// WHY:  Opening a real connection is EXPENSIVE — TCP handshake, TLS negotiation,
//       authentication, server-side session setup. That can be tens of
//       milliseconds. A query itself might take 1ms. So per-query dialing means
//       you spend 95% of your time on setup. A pool pays that cost ONCE per
//       connection and amortizes it across thousands of queries.
//       It ALSO caps concurrency: a DB has a max connection limit; an unbounded
//       app would exhaust it. The pool's fixed size protects the database.
//
// ANALOGY: A pool of taxis at an airport. You don't BUILD a car each time you
//          need a ride — you grab a waiting taxi, ride, and the taxi returns to
//          the queue for the next passenger. If all taxis are out, you WAIT.
//
// JS: Node's `pg.Pool` does exactly this. `const client = await pool.connect();
//       try { await client.query(...) } finally { client.release() }`.
//     The `await pool.connect()` blocks when the pool is saturated — same as our
//     channel receive blocking below.
//
// GO IDIOM: a BUFFERED CHANNEL is a perfect bounded pool. Its capacity = pool
//   size. Receiving from it = "acquire" (blocks when empty). Sending back =
//   "release". This gives us blocking, fairness, and a hard cap for free.
// ============================================================================

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// conn simulates a real database connection. The `id` lets us SEE reuse.
type conn struct {
	id int
}

// query simulates doing work over the connection (a real round-trip to the DB).
func (c *conn) query(q string) string {
	time.Sleep(2 * time.Millisecond) // pretend the query takes a little time
	return fmt.Sprintf("conn#%d ran %q", c.id, q)
}

// Pool is a bounded pool backed by a buffered channel of *conn.
type Pool struct {
	conns chan *conn
}

// NewPool pre-creates `size` connections — the one-time expensive setup.
func NewPool(size int) *Pool {
	p := &Pool{conns: make(chan *conn, size)}
	for i := 1; i <= size; i++ {
		// In reality each of these is a costly dial+auth. We do it UP FRONT.
		p.conns <- &conn{id: i}
	}
	return p
}

// Acquire borrows a connection. If all are in use, the channel receive BLOCKS
// until someone Releases one. SQL-driver equivalent: pool.Get(ctx).
func (p *Pool) Acquire() *conn {
	return <-p.conns
}

// Release returns a connection so the next caller can reuse it.
// CORRECT: always Release (use defer). COMMON MISTAKE: forgetting to release on
// an early return/error path — that's a "connection leak" and the pool slowly
// drains until every Acquire hangs forever.
func (p *Pool) Release(c *conn) {
	p.conns <- c
}

func main() {
	fmt.Println("== Connection Pooling demo ==")

	const poolSize = 3
	const workers = 9
	pool := NewPool(poolSize)
	fmt.Printf("Created a pool of %d connections; running %d concurrent queries.\n", poolSize, workers)

	// `distinct` lets us prove that only `poolSize` real connections ever exist,
	// even though `workers` goroutines all want to query at once.
	var seen sync.Map
	var maxInFlight int64
	var inFlight int64

	var wg sync.WaitGroup
	for w := 1; w <= workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()

			c := pool.Acquire()   // borrow (may block until one is free)
			defer pool.Release(c) // ALWAYS return it

			// Track how many connections are simultaneously in use; this can
			// never exceed poolSize, proving the cap holds.
			n := atomic.AddInt64(&inFlight, 1)
			for {
				m := atomic.LoadInt64(&maxInFlight)
				if n <= m || atomic.CompareAndSwapInt64(&maxInFlight, m, n) {
					break
				}
			}

			seen.Store(c.id, true)
			_ = c.query(fmt.Sprintf("SELECT for worker %d", worker))

			atomic.AddInt64(&inFlight, -1)
		}(w)
	}
	wg.Wait()

	distinct := 0
	seen.Range(func(_, _ any) bool { distinct++; return true })

	fmt.Printf("Distinct real connections actually used: %d (== pool size, reused across %d queries)\n", distinct, workers)
	fmt.Printf("Peak simultaneous in-use connections: %d (never exceeds the cap)\n", maxInFlight)

	// WHY PER-QUERY DIALING IS SLOW — a back-of-envelope contrast in comments:
	//   pooled:    1 setup  + N queries  ~= N * query_cost
	//   unpooled:  N setups + N queries  ~= N * (setup_cost + query_cost)
	// With setup_cost >> query_cost, the unpooled path is many times slower and
	// can also blow past the DB's max-connections limit.
	fmt.Println("Done.")
}
