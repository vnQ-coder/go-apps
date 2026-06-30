package main

// ============================================================================
// TOPIC: The Transaction Pattern (begin / commit / rollback)
// ----------------------------------------------------------------------------
// WHAT: A transaction groups several writes into ONE atomic unit. Either ALL of
//       them happen, or NONE of them do. There is no in-between.
//
// WHY:  Consider a bank transfer: debit account A, credit account B. If the
//       process crashes AFTER the debit but BEFORE the credit, money vanishes.
//       A transaction guarantees that partial state never becomes permanent.
//
// THE ALL-OR-NOTHING RULE (atomicity):
//   begin    -> open a private scratchpad of pending changes
//   commit   -> apply ALL pending changes to the real store at once
//   rollback -> throw the scratchpad away; the real store is untouched
//
// ANALOGY: Editing a document with "Save" vs "Discard". While editing, nobody
//          else sees your edits. Hitting Save publishes everything at once;
//          hitting Discard reverts to the last saved version.
//
// JS: Like Prisma's `prisma.$transaction([...])` or TypeORM's `queryRunner`:
//       await qr.startTransaction(); try { ...; await qr.commitTransaction(); }
//       catch { await qr.rollbackTransaction(); }
//     We simulate exactly that flow below with an in-memory store.
//
// REAL SQL EQUIVALENT (in comments):
//   BEGIN;
//   UPDATE accounts SET balance = balance - 100 WHERE id = 'A';
//   UPDATE accounts SET balance = balance + 100 WHERE id = 'B';
//   COMMIT;   -- or ROLLBACK; on error
// ============================================================================

import (
	"errors"
	"fmt"
)

// Store is the "real" committed state — think of it as the table on disk.
type Store struct {
	balances map[string]int
}

func NewStore() *Store {
	return &Store{balances: map[string]int{}}
}

// Tx is a transaction: it buffers pending writes in `staged` and only touches
// the real Store when Commit is called. This models the DB's write-ahead idea.
type Tx struct {
	store  *Store
	staged map[string]int // pending overrides; nil-key means "not staged"
	done   bool           // a tx can only be committed/rolled back once
}

// Begin opens a transaction. SQL: BEGIN;
func (s *Store) Begin() *Tx {
	return &Tx{store: s, staged: map[string]int{}}
}

// read returns the value the tx currently "sees": its own staged write if any,
// otherwise the committed value. This mirrors how a DB shows you YOUR uncommitted
// changes inside the same transaction but hides them from others.
func (t *Tx) read(key string) int {
	if v, ok := t.staged[key]; ok {
		return v
	}
	return t.store.balances[key]
}

func (t *Tx) write(key string, value int) {
	t.staged[key] = value
}

// Commit applies every staged change to the real store atomically.
// SQL: COMMIT;
func (t *Tx) Commit() error {
	if t.done {
		return errors.New("transaction already finished")
	}
	for k, v := range t.staged {
		t.store.balances[k] = v // publish all-at-once
	}
	t.done = true
	return nil
}

// Rollback discards the scratchpad. The real store is never touched.
// SQL: ROLLBACK;
func (t *Tx) Rollback() {
	if t.done {
		return
	}
	t.staged = nil
	t.done = true
}

// transfer is business logic that uses a transaction. It returns an error if the
// transfer is invalid, in which case the CALLER rolls back.
func transfer(tx *Tx, from, to string, amount int) error {
	if tx.read(from) < amount {
		return fmt.Errorf("insufficient funds in %s", from)
	}
	tx.write(from, tx.read(from)-amount) // debit
	tx.write(to, tx.read(to)+amount)     // credit
	return nil
}

func snapshot(s *Store) string {
	return fmt.Sprintf("A=%d B=%d", s.balances["A"], s.balances["B"])
}

func main() {
	store := NewStore()
	store.balances["A"] = 100
	store.balances["B"] = 0
	fmt.Println("== Transaction Pattern demo ==")
	fmt.Println("Initial:", snapshot(store))

	// ----- CASE 1: successful transfer -> COMMIT -----
	tx := store.Begin()
	if err := transfer(tx, "A", "B", 70); err != nil {
		tx.Rollback()
		fmt.Println("transfer failed, rolled back:", err)
	} else {
		tx.Commit()
		fmt.Println("Committed transfer of 70 ->", snapshot(store))
	}

	// ----- CASE 2: failing transfer -> ROLLBACK leaves store untouched -----
	// A asks to send 1000 but only has 30. The debit/credit never become real.
	tx2 := store.Begin()
	if err := transfer(tx2, "A", "B", 1000); err != nil {
		tx2.Rollback()
		fmt.Println("Rolled back overdraw:", err, "->", snapshot(store))
	}

	// ----- CASE 3: PROVING atomicity — a multi-step tx that aborts midway -----
	// We stage a valid debit, then discover a problem and roll back. KEY POINT:
	// because the debit was only STAGED, rolling back leaves NO partial state.
	// COMMON MISTAKE: writing each step directly to the store and trying to
	// "undo" by hand on error — undo logic is fragile and crashes lose it.
	// CORRECT: never touch the real store until Commit; rollback is then free.
	tx3 := store.Begin()
	tx3.write("A", tx3.read("A")-25) // staged debit only
	fmt.Println("Inside tx3, A sees:", tx3.read("A"), "(staged) | real store still:", snapshot(store))
	tx3.Rollback()
	fmt.Println("After rollback, store unchanged ->", snapshot(store))

	fmt.Println("Done.")
}
