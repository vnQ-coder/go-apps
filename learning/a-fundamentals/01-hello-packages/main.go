// Topic 01: Hello & Packages
//
// WHAT: Every Go program is organized into "packages". The special package
// named `main` with a function named `main()` is the entry point that the
// Go runtime calls when you run the program.
//
// WHY IT EXISTS: Packages are Go's unit of code organization and reuse. They
// give every identifier a namespace and let the compiler know what is the
// runnable program (`package main`) versus a reusable library (`package foo`).
//
// ANALOGY: A package is like a labeled drawer in a toolbox. The `main` package
// is the special drawer that holds the power switch — flip it and the machine
// starts.
//
// JS: In Node/TS there is no `main` package; the file you point `node` at is
// the entry point. Go instead REQUIRES `package main` + `func main()`.
package main

// `import` pulls in other packages. "fmt" is the standard library's
// formatting/printing package.
// JS: like `import { ... } from "fmt"` — but Go imports whole packages, not
// named bindings, and you must actually USE every import or it won't compile.
import (
	"fmt"
	"os"
)

// Package-level identifiers that start with a Capital letter are EXPORTED
// (public, visible to other packages). lowercase ones are unexported (private).
// JS: there is no `export` keyword in Go — capitalization IS the access control.
const Greeting = "Hello" // exported constant (visible outside the package)
const language = "Go"    // unexported constant (package-private)

func main() {
	// Println prints its arguments separated by spaces and adds a newline.
	fmt.Println(Greeting+",", language+"!") // -> Hello, Go!

	// Printf uses format "verbs": %s string, %d integer, %v default value.
	// JS: similar to template literals / util.format, but with explicit verbs.
	fmt.Printf("This program lives in package %q\n", "main")

	// You can write to standard error explicitly via the os package.
	// JS: like console.error vs console.log.
	fmt.Fprintln(os.Stdout, "(stdout) normal output goes here")

	// COMMON MISTAKE (commented out): importing something you don't use.
	// Go refuses to compile with an unused import, e.g. adding "strings"
	// above without referencing it -> "imported and not used: strings".
	// In JS an unused import is at most a lint warning; in Go it's a hard error.

	fmt.Println("Run me with: go run ./a-fundamentals/01-hello-packages")
}
