// Topic 03: Functions
//
// WHAT: Reusable blocks of code that take typed parameters and return typed
// results. Functions are first-class values in Go (can be passed around).
//
// WHY IT EXISTS: Functions are the primary unit of behavior and abstraction.
// Static types on params/returns let the compiler catch wrong-argument bugs.
//
// ANALOGY: A function is a vending machine: you put in specific inputs
// (coins of the right type) and it returns a specific output.
//
// JS: Same idea, but Go writes the type AFTER the name (`x int`) and the
// return type AFTER the parameter list. No default params, no overloading.
package main

import (
	"fmt"
	"strings"
)

// Basic function: two int params, one int return.
// JS: function add(a, b) { return a + b }
func add(a int, b int) int {
	return a + b
}

// When consecutive params share a type, you can write the type once.
func mul(a, b int) int { return a * b }

// Variadic function: `...int` accepts any number of ints, received as a slice.
// JS: function sum(...nums) {}
func sum(nums ...int) int {
	total := 0
	for _, n := range nums {
		total += n
	}
	return total
}

// Functions are VALUES: you can accept a function as a parameter (higher-order).
// JS: passing a callback. The type here is `func(string) string`.
func transform(s string, fn func(string) string) string {
	return fn(s)
}

func main() {
	fmt.Println("add(2,3) =", add(2, 3))
	fmt.Println("mul(4,5) =", mul(4, 5))

	// Variadic call.
	fmt.Println("sum(1,2,3,4) =", sum(1, 2, 3, 4))
	// Spread an existing slice into a variadic param with `...`.
	nums := []int{10, 20, 30}
	fmt.Println("sum(nums...) =", sum(nums...)) // JS: sum(...nums)

	// Pass a named function as a value.
	fmt.Println(transform("go", strings.ToUpper)) // -> GO

	// Anonymous function (closure) — captures variables from its scope.
	// JS: arrow function `(s) => s + "!"`
	bang := func(s string) string { return s + "!" }
	fmt.Println(transform("wow", bang)) // -> wow!

	// Closures remember state across calls.
	counter := makeCounter()
	fmt.Println(counter(), counter(), counter()) // 1 2 3
}

// makeCounter returns a closure that increments captured `n` each call.
func makeCounter() func() int {
	n := 0
	return func() int {
		n++
		return n
	}
}
