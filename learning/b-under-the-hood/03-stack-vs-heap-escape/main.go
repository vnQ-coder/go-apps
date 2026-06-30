// Topic 03: Stack vs Heap & Escape Analysis
//
// WHAT: Go decides AT COMPILE TIME whether each value lives on the stack (cheap,
//
//	auto-freed when the function returns) or escapes to the heap (managed by
//	the garbage collector). This decision is called "escape analysis".
//
// WHY:  Stack allocation is nearly free. Heap allocation costs CPU now and GC
//
//	work later. Knowing what escapes helps you write fast, low-allocation
//	code — without ever calling malloc/free yourself.
//
// ANALOGY: The stack is a scratch notepad on your desk — you tear off the whole
//
//	page when the function returns, instantly reclaiming everything. The
//	heap is the company warehouse: anything that must OUTLIVE your desk
//	session gets shipped there, and a janitor (the GC) eventually collects
//	what nobody references anymore.
//
// JS: In V8 you don't think about this — almost everything is heap-allocated and
//
//	the engine optimizes invisibly. Go exposes the decision and lets you SEE
//	it with: `go build -gcflags=-m ./b-under-the-hood/03-stack-vs-heap-escape`
//	(look for "escapes to heap" / "moved to heap" lines).
package main

import "fmt"

// stackBound: `n` is used and discarded inside the function. It can live on the
// stack. Compiler note under -gcflags=-m: usually NO escape line for n.
func stackBound() int {
	n := 42  // does not outlive the call -> stack
	return n // we return the VALUE (a copy), not its address
}

// escapesViaPointer: we return the ADDRESS of a local. That local must outlive
// the function, so the compiler is forced to put it on the heap.
// -gcflags=-m prints: "moved to heap: x".
func escapesViaPointer() *int {
	x := 7
	return &x // address leaks out -> x escapes to the heap
}

// escapesViaInterface: storing a concrete value into an interface{} often forces
// a heap allocation, because the interface must hold a pointer to the boxed value
// and the compiler can't prove its lifetime. fmt.Println(...) does this a lot.
func escapesViaInterface() any {
	y := 99
	var boxed any = y // boxing into interface -> commonly escapes
	return boxed
}

type Big struct{ data [1024]int }

// returnsLargeByValue copies 8KB on return — no heap alloc, but a big stack copy.
// Compare with returning *Big, which escapes but copies only a pointer.
func returnsLargeByValue() Big {
	var b Big
	b.data[0] = 1
	return b
}

func main() {
	fmt.Println("=== Stack vs Heap & Escape Analysis ===")

	v := stackBound()
	fmt.Printf("stackBound returned %d (value copied off the stack)\n", v)

	p := escapesViaPointer()
	fmt.Printf("escapesViaPointer returned *%d — the int it points at lives on the heap\n", *p)

	boxed := escapesViaInterface()
	fmt.Printf("escapesViaInterface returned %v (boxing into any escaped it)\n", boxed)

	big := returnsLargeByValue()
	fmt.Printf("returnsLargeByValue: big.data[0]=%d (no heap alloc, but 8KB copied)\n", big.data[0])

	// HOW TO SEE IT YOURSELF — run from the learning module root:
	//   go build -gcflags=-m ./b-under-the-hood/03-stack-vs-heap-escape
	// Expected highlights in the output:
	//   ./main.go:.. moved to heap: x        <- from escapesViaPointer
	//   ./main.go:.. y escapes to heap        <- from escapesViaInterface
	//
	// TAKEAWAYS:
	// - Returning a *pointer to a local* makes that local escape to the heap.
	//   This is FINE and idiomatic — Go has no dangling-pointer bug like C; the
	//   GC keeps it alive. It just costs an allocation.
	// - Putting values into interface{}/any, channels, or closures captured by
	//   reference can also cause escapes.
	// - "Escapes" is not automatically "bad". It's a tool for understanding cost,
	//   not a rule to obey blindly. Profile before micro-optimizing.
	fmt.Println("\nRun `go build -gcflags=-m ./b-under-the-hood/03-stack-vs-heap-escape` to see the proof.")
}
