package main

// ============================================================================
// TOPIC: The Outbox Pattern (reliable event publishing, at-least-once)
// ----------------------------------------------------------------------------
// THE PROBLEM ("dual write"): You want to (1) save a business record to your DB
//   AND (2) publish an event to a message broker (Kafka). If you do them as two
//   separate steps, a crash BETWEEN them leaves you inconsistent:
//     - saved row but no event  -> downstream never learns about it
//     - event but no row         -> downstream acts on data that doesn't exist
//   You cannot wrap a DB and a broker in one transaction (different systems).
//
// THE FIX (outbox): Write the event into an "outbox" TABLE in the SAME database
//   transaction as the business write. Now the row and the event commit
//   together — atomic, all-or-nothing. A separate DISPATCHER process then reads
//   unsent rows from the outbox and publishes them to the broker, marking each
//   sent. If publishing or marking fails, the row stays "unsent" and is retried
//   later -> AT-LEAST-ONCE delivery (which is why consumers must be idempotent;
//   see 01-idempotency-keys).
//
// ANALOGY: Instead of mailing a letter yourself the instant you finish writing
//          it (and maybe forgetting), you drop it in your OUTBOX tray. The
//          mail carrier (dispatcher) reliably picks up everything in the tray
//          and delivers it, ticking off each one.
//
// JS: Same pattern in Node — within a Prisma `$transaction`, insert the order
//     AND an `outbox` row; a cron/worker later publishes outbox rows to Kafka.
//
// REAL EQUIVALENT: `store` = your domain tables; `outbox` = an `outbox` table;
//   the dispatcher = a polling worker (or Debezium CDC reading the WAL).
// ============================================================================

import (
	"fmt"
)

// event is a message we want delivered to the broker.
type event struct {
	id   int
	kind string
	sent bool // false = still in the outbox waiting to be dispatched
}

// db bundles the business store and the outbox so they can be written together
// inside one transaction. In Postgres these are two tables in one database.
type db struct {
	orders map[int]string // business data: orderID -> description
	outbox []*event       // the outbox table
	nextEv int
}

func newDB() *db {
	return &db{orders: map[int]string{}}
}

// createOrder is the atomic business write + event enqueue. Modeled as one
// "transaction": both mutations happen, or (on rollback) neither does.
// SQL sketch:
//
//	BEGIN;
//	  INSERT INTO orders(id, desc) VALUES (...);
//	  INSERT INTO outbox(kind, sent) VALUES ('OrderCreated', false);
//	COMMIT;
func (d *db) createOrder(id int, desc string) {
	// --- begin tx (everything below commits together) ---
	d.orders[id] = desc
	d.nextEv++
	d.outbox = append(d.outbox, &event{id: d.nextEv, kind: fmt.Sprintf("OrderCreated(%d)", id)})
	// --- commit tx ---
	fmt.Printf("createOrder: stored order %d AND enqueued outbox event in one tx\n", id)
}

// broker simulates Kafka. `flaky` makes the FIRST publish of each event fail
// once, to demonstrate that unsent rows are safely retried (at-least-once).
type broker struct {
	delivered []string
	failOnce  map[int]bool
}

func newBroker() *broker { return &broker{failOnce: map[int]bool{}} }

func (b *broker) publish(e *event) error {
	if !b.failOnce[e.id] {
		b.failOnce[e.id] = true
		return fmt.Errorf("broker temporarily unavailable for event %d", e.id)
	}
	b.delivered = append(b.delivered, e.kind)
	return nil
}

// dispatch drains the outbox: publish each unsent event, mark it sent on
// success, leave it for the next run on failure. This is the separate worker.
func dispatch(d *db, b *broker) {
	for _, e := range d.outbox {
		if e.sent {
			continue // already delivered in a prior run; skip
		}
		if err := b.publish(e); err != nil {
			// Leave sent=false so it's retried next pass. We do NOT lose it.
			fmt.Printf("  dispatch: event %d (%s) FAILED: %v -> will retry\n", e.id, e.kind, err)
			continue
		}
		// COMMON MISTAKE: mark sent BEFORE the publish succeeds — a crash then
		// drops the event forever (at-most-once, data loss). CORRECT: mark sent
		// only AFTER a confirmed publish, accepting possible duplicates.
		e.sent = true
		fmt.Printf("  dispatch: event %d (%s) -> delivered, marked sent\n", e.id, e.kind)
	}
}

func main() {
	fmt.Println("== Outbox Pattern demo ==")
	d := newDB()
	b := newBroker()

	// Two atomic business writes; each also enqueues an event in the same tx.
	d.createOrder(101, "red shoes")
	d.createOrder(102, "blue hat")

	// First dispatch pass: our flaky broker fails each event's first attempt.
	fmt.Println("\nDispatcher pass #1 (broker is flaky):")
	dispatch(d, b)

	// Second pass: the still-unsent events are retried and now succeed.
	fmt.Println("\nDispatcher pass #2 (retry the unsent ones):")
	dispatch(d, b)

	// Third pass: nothing left to do — all marked sent. Proves no duplicates
	// from OUR side once marked, and no losses.
	fmt.Println("\nDispatcher pass #3 (everything already sent):")
	dispatch(d, b)

	fmt.Printf("\nBroker finally delivered: %v\n", b.delivered)
	fmt.Println("Guarantee: AT-LEAST-ONCE (retried until delivered; consumers must be idempotent).")
	fmt.Println("Done.")
}
