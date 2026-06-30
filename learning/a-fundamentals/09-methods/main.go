// Topic 09: Methods (value vs pointer receivers)
//
// WHAT: A method is a function with a special "receiver" argument written
// before the name: `func (r Type) Name()`. The receiver can be a VALUE
// (a copy) or a POINTER (the original).
//
// WHY IT EXISTS: Methods attach behavior to types. Choosing pointer vs value
// receiver decides whether the method can MUTATE the original and avoids
// copying big structs.
//
// ANALOGY: A value receiver is handed a photocopy of the form — scribbling on
// it doesn't change the original. A pointer receiver is handed the original
// form itself.
//
// JS: methods on a class. JS `this` is always the live object (like a pointer
// receiver). Go lets you CHOOSE copy vs original.
package main

import "fmt"

type Counter struct {
	count int
}

// VALUE receiver: operates on a COPY. Good for read-only methods.
func (c Counter) Value() int {
	return c.count
}

// VALUE receiver that tries to mutate -> changes the copy, lost on return.
func (c Counter) IncrementBroken() {
	c.count++ // modifies the local copy only; caller sees nothing
}

// POINTER receiver: operates on the ORIGINAL. Use when you must mutate,
// or to avoid copying a large struct.
func (c *Counter) Increment() {
	c.count++
}

type Rectangle struct{ W, H float64 }

// Value receiver is fine here: read-only and the struct is tiny.
func (r Rectangle) Area() float64 { return r.W * r.H }

func main() {
	c := Counter{}

	c.IncrementBroken()
	fmt.Println("after IncrementBroken:", c.Value()) // 0 — mutation was lost

	c.Increment() // Go auto-takes &c because Increment needs a pointer
	c.Increment()
	fmt.Println("after two Increment():", c.Value()) // 2

	// Auto-addressing: `c.Increment()` is sugar for `(&c).Increment()`.
	// This only works when c is ADDRESSABLE (a variable). A literal isn't:
	// Counter{}.Increment() // would NOT compile — not addressable.

	r := Rectangle{W: 3, H: 4}
	fmt.Println("Rectangle area:", r.Area()) // 12

	// RULE OF THUMB: be consistent per type — if ANY method needs a pointer
	// receiver (to mutate or because the struct is large), give ALL its
	// methods pointer receivers, so the method set stays uniform.

	// Methods are also just functions with the receiver as first arg:
	get := Counter.Value // "method value" -> func(Counter) int
	fmt.Println("via method expression:", get(c))
}
