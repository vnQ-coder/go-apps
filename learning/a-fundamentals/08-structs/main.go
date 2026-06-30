// Topic 08: Structs
//
// WHAT: A struct is a typed collection of named fields grouped under one type.
// It's Go's main way to model a "thing with attributes."
//
// WHY IT EXISTS: Structs give you composite data with compile-time-checked
// field names and types — the building block for domain models.
//
// ANALOGY: A struct is a labeled form: each blank (field) has a name and
// expects a specific kind of answer (type).
//
// JS: like a class's instance data or a plain object `{}` — but the SHAPE is
// fixed and type-checked. You can't add fields that weren't declared.
package main

import "fmt"

// Define a struct type. Capitalized fields are exported.
type Point struct {
	X, Y int
}

type User struct {
	Name  string
	Age   int
	Admin bool
	Home  Point // structs can nest other structs
}

func main() {
	// 1) Struct literal with field names (preferred — order-independent, clear).
	u := User{
		Name:  "Ada",
		Age:   36,
		Admin: true,
		Home:  Point{X: 1, Y: 2},
	}
	fmt.Printf("%+v\n", u) // %+v prints field names: {Name:Ada Age:36 ...}

	// 2) Zero-value struct: every field gets ITS zero value. No nulls.
	var empty User
	fmt.Printf("zero User: %+v\n", empty) // {Name: Age:0 Admin:false Home:{0 0}}

	// Access and mutate fields with dot notation.
	u.Age++
	fmt.Println("after birthday, Age =", u.Age)
	fmt.Println("nested field u.Home.X =", u.Home.X)

	// Structs are VALUE types: assigning copies all fields.
	// JS: assigning an object copies a REFERENCE; Go copies the whole struct.
	clone := u
	clone.Name = "Grace"
	fmt.Println("u.Name:", u.Name, "| clone.Name:", clone.Name) // Ada | Grace

	// To share/mutate one struct across calls, use a pointer.
	promote(&u)
	fmt.Println("after promote, u.Admin =", u.Admin)

	// Pointer to struct: Go auto-dereferences field access, so write p.X
	// not (*p).X. Both are valid; p.X is idiomatic.
	p := &Point{X: 3, Y: 4}
	p.X = 30 // sugar for (*p).X = 30
	fmt.Printf("pointer struct: %+v\n", *p)

	// Anonymous struct: a one-off shape with no named type.
	config := struct {
		Debug bool
		Port  int
	}{Debug: true, Port: 8080}
	fmt.Printf("anon struct: %+v\n", config)
}

func promote(u *User) { u.Admin = true } // mutates the caller's struct
