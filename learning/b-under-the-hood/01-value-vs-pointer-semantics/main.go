// Topic 01: Value vs Pointer Semantics
//
// WHAT: In Go, when you pass something to a function or assign it, you either
//
//	copy the VALUE or share access to it via a POINTER (its memory address).
//
// WHY:  Understanding this is the single biggest source of "why didn't my change
//
//	stick?" bugs in Go. Whether a method mutates the caller's data depends
//	entirely on value vs pointer receivers.
//
// ANALOGY: A value is a photocopy of a document. Edit the photocopy and the
//
//	original is untouched. A pointer is the room number where the
//	original lives. Hand someone the room number and they can walk in
//	and change the real thing.
//
// JS: JS objects/arrays are always passed "by reference-ish" (the reference is
//
//	copied). Primitives (number, string, boolean) are copied. Go is stricter:
//	EVERYTHING is copied by default, including structs — unless you explicitly
//	use a pointer (&x / *T).
package main

import "fmt"

type Wallet struct {
	Balance int
}

// VALUE receiver: operates on a COPY of the Wallet. Mutations vanish.
// JS: like `function(walletCopy) { walletCopy.balance += n }` where walletCopy
//
//	is a shallow clone — but in Go the copy is automatic and total.
func (w Wallet) DepositByValue(amount int) {
	w.Balance += amount // changes the copy only
}

// POINTER receiver: operates on the ORIGINAL via its address. Mutations persist.
func (w *Wallet) DepositByPointer(amount int) {
	w.Balance += amount // Go auto-derefs: same as (*w).Balance += amount
}

// Passing a struct as a plain argument also copies it.
func growSlicelessCopy(w Wallet) {
	w.Balance = 9999 // local copy; caller never sees this
}

func main() {
	fmt.Println("=== Value vs Pointer Semantics ===")

	// --- 1. Value receiver does NOT mutate the original ---
	w := Wallet{Balance: 100}
	w.DepositByValue(50)
	fmt.Printf("After DepositByValue(50): %d  (still 100 — mutation lost)\n", w.Balance)

	// --- 2. Pointer receiver DOES mutate the original ---
	w.DepositByPointer(50)
	fmt.Printf("After DepositByPointer(50): %d  (now 150 — mutation stuck)\n", w.Balance)

	// Subtlety: you can call a pointer method on an addressable value `w`.
	// Go silently rewrites `w.DepositByPointer(x)` to `(&w).DepositByPointer(x)`.
	// This ONLY works because `w` is a variable (addressable). A map element or
	// a function return value is NOT addressable, so that auto-& would fail.

	// --- 3. Plain argument passing copies too ---
	growSlicelessCopy(w)
	fmt.Printf("After growSlicelessCopy: %d  (unchanged — argument was a copy)\n", w.Balance)

	// --- 4. Proving the copy with a pointer ---
	original := Wallet{Balance: 1}
	alias := &original // alias points at the SAME wallet
	clone := original  // clone is a separate copy

	alias.Balance = 42 // mutate through the pointer -> affects original
	clone.Balance = 77 // mutate the copy -> does NOT affect original

	fmt.Printf("original=%d  alias->%d  clone=%d\n",
		original.Balance, alias.Balance, clone.Balance)
	fmt.Println("alias shares memory with original; clone is independent.")

	// --- WHEN TO USE POINTER RECEIVERS (rules of thumb) ---
	// 1. The method must MUTATE the receiver (like DepositByPointer).
	// 2. The struct is LARGE and copying every call would be wasteful.
	// 3. CONSISTENCY: if any method needs a pointer receiver, give them ALL
	//    pointer receivers so the method set is uniform.
	// Use VALUE receivers for small, immutable-by-design types (e.g. time.Time-
	// like value objects) where copying is cheap and you want call-site safety.
	fmt.Println("\nRule: mutate or large -> pointer receiver; small & read-only -> value.")
}
