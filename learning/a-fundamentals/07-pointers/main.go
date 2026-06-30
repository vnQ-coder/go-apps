// Topic 07: Pointers
//
// WHAT: A pointer holds the memory ADDRESS of a value rather than the value
// itself. `&x` takes the address of x; `*p` dereferences (reads/writes the
// value at) the pointer p.
//
// WHY IT EXISTS: Pointers let a function modify a caller's variable, and let
// you avoid copying large structs. They make "shared, mutable" explicit.
//
// ANALOGY: A value is a house; a pointer is the street ADDRESS written on a
// slip of paper. Copy the slip and everyone still points at the same house —
// repaint via any slip and all see the change.
//
// JS: objects/arrays are already passed by reference automatically. Go makes
// you OPT IN with `*` and `&`. Go has no pointer arithmetic (safer than C).
package main

import "fmt"

func main() {
	x := 10
	p := &x // p is a *int holding the address of x
	fmt.Printf("x=%d  p=%v (an address)  *p=%d\n", x, p, *p)

	*p = 20                              // write THROUGH the pointer to the same memory
	fmt.Println("after *p = 20, x =", x) // x is now 20

	// Pass by value vs pass by pointer.
	v := 5
	tryToDoubleByValue(v)
	fmt.Println("after tryToDoubleByValue, v =", v) // still 5 (got a copy)

	doubleByPointer(&v)
	fmt.Println("after doubleByPointer, v =", v) // 10 (modified original)

	// The zero value of a pointer is nil. Dereferencing nil panics.
	var np *int
	fmt.Println("nil pointer:", np)
	if np == nil {
		fmt.Println("np is nil — not dereferencing it (that would panic)")
	}
	// fmt.Println(*np) // COMMON MISTAKE: panic: nil pointer dereference

	// `new(T)` allocates a zeroed T and returns a *T.
	counter := new(int) // *int pointing at a fresh 0
	*counter++
	fmt.Println("new(int) after ++:", *counter) // 1
}

// Receives a COPY of the int — changes don't escape.
func tryToDoubleByValue(n int) { n *= 2 }

// Receives the ADDRESS — writes affect the caller's variable.
func doubleByPointer(n *int) { *n *= 2 }
