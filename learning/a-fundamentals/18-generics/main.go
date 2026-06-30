// Topic 18: Generics
//
// WHAT: Generics let you write functions and types parameterized by TYPE,
// using `[T any]` or `[T Constraint]`, so one implementation works for many
// types with full compile-time type safety.
//
// WHY IT EXISTS: Before generics (Go 1.18) you either duplicated code per type
// or used `any` + runtime assertions. Generics give reuse WITHOUT losing type
// checking or paying for boxing.
//
// ANALOGY: A generic function is a cookie cutter with an adjustable shape: the
// same machine stamps out int-cookies, string-cookies, or User-cookies — but
// each batch is type-checked, no mystery dough.
//
// JS/TS: exactly like TypeScript generics `function f<T>(x: T): T`. Difference:
// Go's are enforced at compile AND run time (TS types vanish at runtime).
package main

import (
	"cmp"
	"fmt"
)

// A generic function: T can be ANY type. Works for []int, []string, etc.
func First[T any](items []T) (T, bool) {
	var zero T // the zero value of whatever T is
	if len(items) == 0 {
		return zero, false
	}
	return items[0], true
}

// Map transforms []T -> []U using fn. Two type parameters.
// JS: Array.prototype.map, but type-safe across the element-type change.
func Map[T, U any](items []T, fn func(T) U) []U {
	out := make([]U, len(items))
	for i, v := range items {
		out[i] = fn(v)
	}
	return out
}

// CONSTRAINT: cmp.Ordered limits T to types that support < <= > >=.
// You can only do `>` because the constraint guarantees ordering.
func Max[T cmp.Ordered](a, b T) T {
	if a > b {
		return a
	}
	return b
}

// A custom constraint: any type whose underlying type is one of these.
type Number interface {
	~int | ~int64 | ~float64
}

func Sum[T Number](nums []T) T {
	var total T
	for _, n := range nums {
		total += n
	}
	return total
}

// A generic TYPE: a type-safe stack of any element type.
type Stack[T any] struct{ items []T }

func (s *Stack[T]) Push(v T) { s.items = append(s.items, v) }
func (s *Stack[T]) Pop() (T, bool) {
	var zero T
	if len(s.items) == 0 {
		return zero, false
	}
	last := s.items[len(s.items)-1]
	s.items = s.items[:len(s.items)-1]
	return last, true
}

func main() {
	// Type inference: Go figures out T from the argument.
	n, ok := First([]int{10, 20, 30})
	fmt.Println("First int:", n, ok)
	s, _ := First([]string{"a", "b"})
	fmt.Println("First string:", s)

	// Map int -> string.
	labels := Map([]int{1, 2, 3}, func(i int) string {
		return fmt.Sprintf("#%d", i)
	})
	fmt.Println("mapped:", labels)

	// Max works for any ordered type — same code, different types.
	fmt.Println("Max ints:", Max(3, 9))
	fmt.Println("Max strings:", Max("apple", "banana"))

	fmt.Println("Sum ints:", Sum([]int{1, 2, 3, 4}))
	fmt.Println("Sum floats:", Sum([]float64{1.5, 2.5}))

	// Generic stack — element type fixed to string at use site.
	var st Stack[string]
	st.Push("first")
	st.Push("second")
	top, _ := st.Pop()
	fmt.Println("popped:", top)

	// COMMON MISTAKE: over-using generics. If a plain interface or a single
	// concrete type does the job clearly, prefer that. Reach for generics when
	// you'd otherwise copy-paste the same logic across types.
}
