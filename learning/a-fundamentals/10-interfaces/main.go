// Topic 10: Interfaces (implicit satisfaction)
//
// WHAT: An interface is a set of method signatures. ANY type that has those
// methods automatically satisfies the interface — no `implements` keyword.
//
// WHY IT EXISTS: Interfaces decouple WHAT you need (behavior) from WHICH
// concrete type provides it, enabling polymorphism and easy testing/mocking.
//
// ANALOGY: An interface is a job description ("must be able to Speak()").
// Anyone who can do the job qualifies — they didn't have to sign up in advance.
//
// JS/TS: TypeScript interfaces are STRUCTURAL too, but they're erased at
// runtime and you often still annotate. Go's satisfaction is implicit AND
// enforced by the compiler — if it has the methods, it fits.
package main

import "fmt"

// Define an interface: any type with a Speak() string method satisfies it.
type Speaker interface {
	Speak() string
}

type Dog struct{ Name string }
type Cat struct{ Name string }
type Robot struct{ ID int }

// Dog and Cat each implement Speak — note: NO "implements Speaker" anywhere.
func (d Dog) Speak() string   { return d.Name + " says Woof" }
func (c Cat) Speak() string   { return c.Name + " says Meow" }
func (r Robot) Speak() string { return fmt.Sprintf("Unit-%d says Beep", r.ID) }

// A function that accepts the interface works with ANY Speaker.
func announce(s Speaker) {
	fmt.Println("->", s.Speak())
}

func main() {
	// All three fit Speaker just by having Speak().
	announce(Dog{Name: "Rex"})
	announce(Cat{Name: "Mimi"})
	announce(Robot{ID: 7})

	// A slice of the interface type holds different concrete types together.
	zoo := []Speaker{Dog{"Fido"}, Cat{"Tom"}, Robot{42}}
	for _, s := range zoo {
		fmt.Println(s.Speak())
	}

	// The empty interface `any` (alias for interface{}) holds ANY value —
	// it has zero required methods. JS: like `unknown`/`any`.
	var anything any
	anything = 42
	fmt.Println("any holds:", anything)
	anything = "now a string"
	fmt.Println("any holds:", anything)

	// COMMON MISTAKE: a nil interface vs an interface holding a nil pointer.
	var s Speaker                                  // truly nil interface
	fmt.Println("nil interface == nil?", s == nil) // true
	// Calling s.Speak() now would panic (nil interface). Guard before use.

	// fmt.Stringer is a built-in interface — implement String() and fmt uses it.
	fmt.Println(Temperature(25)) // prints "25°C" via String() below
}

type Temperature int

// Satisfying fmt.Stringer customizes how fmt prints the value.
func (t Temperature) String() string { return fmt.Sprintf("%d°C", int(t)) }
