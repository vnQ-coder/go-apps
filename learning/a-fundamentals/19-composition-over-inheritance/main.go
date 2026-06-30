// Topic 19: Composition over Inheritance
//
// WHAT: Go has NO class inheritance. Instead you build types by EMBEDDING
// other types (struct embedding) and satisfying interfaces. Behavior is reused
// by composing pieces, not by subclassing.
//
// WHY IT EXISTS: Inheritance hierarchies get rigid and tangled ("fragile base
// class"). Composition keeps types small and flexible: assemble capabilities
// like Lego instead of inheriting a whole family tree.
//
// ANALOGY: Inheritance says "a Manager IS-A Employee" (a fixed bloodline).
// Composition says "a Manager HAS-A Employee part and a Scheduler part" — snap
// in whatever capabilities you need.
//
// JS: roughly like mixins / object composition over `class X extends Y`.
// Go promotes embedded fields' methods automatically, similar to mixins.
package main

import "fmt"

// Small, focused building blocks.
type Engine struct{ Horsepower int }

func (e Engine) Start() string {
	return fmt.Sprintf("engine started (%d hp)", e.Horsepower)
}

type GPS struct{ Provider string }

func (g GPS) Locate() string { return "located via " + g.Provider }

// Car COMPOSES Engine and GPS by EMBEDDING them (no field name).
// Their methods are PROMOTED: car.Start() works as if Car defined it.
type Car struct {
	Engine // embedded: promotes Start()
	GPS    // embedded: promotes Locate()
	Brand  string
}

// An interface describing the behavior we depend on (not a concrete type).
type Vehicle interface {
	Start() string
}

func main() {
	car := Car{
		Engine: Engine{Horsepower: 200},
		GPS:    GPS{Provider: "Satellites"},
		Brand:  "Tesla",
	}

	// Promoted methods: called directly on Car though defined on Engine/GPS.
	fmt.Println(car.Brand, "->", car.Start())  // from embedded Engine
	fmt.Println(car.Brand, "->", car.Locate()) // from embedded GPS

	// You can still reach the embedded value explicitly.
	fmt.Println("direct engine hp:", car.Engine.Horsepower)

	// Because Car has Start(), it satisfies Vehicle implicitly (topic 10).
	var v Vehicle = car
	fmt.Println("as Vehicle:", v.Start())

	// OVERRIDE by SHADOWING: define Start on the outer type to replace the
	// promoted one. The embedded method is still reachable via the field.
	sport := SportsCar{Car: car}
	fmt.Println("override ->", sport.Start()) // SportsCar's version
	fmt.Println("base still there ->", sport.Engine.Start())

	// KEY IDEA: prefer depending on small interfaces (Vehicle) and composing
	// concrete capabilities (Engine, GPS). No `extends`, no deep hierarchies.
}

// SportsCar embeds Car and SHADOWS Start to customize behavior — composition
// achieving what inheritance "override" would, without a class tree.
type SportsCar struct {
	Car
}

func (s SportsCar) Start() string {
	return "SPORT MODE: " + s.Car.Start() // delegate to the embedded method
}
