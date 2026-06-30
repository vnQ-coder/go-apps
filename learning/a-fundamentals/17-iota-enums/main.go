// Topic 17: iota & Enums
//
// WHAT: Go has no `enum` keyword. The idiom is a named type plus a `const`
// block using `iota`, a counter that auto-increments per line.
//
// WHY IT EXISTS: iota generates sequential constant values without you typing
// 0,1,2,3..., giving you type-safe enumerations and clean bit flags.
//
// ANALOGY: iota is an auto-incrementing ticket dispenser inside each const
// block: the first const that uses it gets 0, the next 1, and so on, resetting
// to 0 in the next const block.
//
// JS/TS: like a TS `enum` or a frozen object of constants — but Go's version
// is a real named type, so the compiler tracks it as distinct from a raw int.
package main

import "fmt"

// A named type for our enum gives type safety and lets us attach methods.
type Weekday int

// iota starts at 0 on the first line of the block and increments each line.
const (
	Sunday    Weekday = iota // 0
	Monday                   // 1  (expression "Weekday = iota" carries down)
	Tuesday                  // 2
	Wednesday                // 3
	Thursday                 // 4
	Friday                   // 5
	Saturday                 // 6
)

// Give the enum a String() method so it prints names, not numbers.
func (d Weekday) String() string {
	names := [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	if d < Sunday || d > Saturday {
		return fmt.Sprintf("Weekday(%d)", int(d))
	}
	return names[d]
}

// iota with expressions: bit FLAGS via shifting (1 << iota).
type Permission uint8

const (
	Read    Permission = 1 << iota // 1  (0b001)
	Write                          // 2  (0b010)
	Execute                        // 4  (0b100)
)

// iota with `_` to SKIP a value, and multipliers for sizes.
type ByteSize float64

const (
	_           = iota             // skip 0
	KB ByteSize = 1 << (10 * iota) // 1<<10
	MB                             // 1<<20
	GB                             // 1<<30
)

func main() {
	// Enum prints via String().
	today := Wednesday
	fmt.Printf("today = %v (underlying int %d)\n", today, today)

	// Iterate the enum range.
	for d := Sunday; d <= Saturday; d++ {
		fmt.Printf("%d=%s ", int(d), d)
	}
	fmt.Println()

	// Bit flags: combine with OR, test with AND.
	perms := Read | Write // 0b011
	fmt.Printf("perms bits: %03b\n", perms)
	fmt.Println("can read?   ", perms&Read != 0)    // true
	fmt.Println("can write?  ", perms&Write != 0)   // true
	fmt.Println("can execute?", perms&Execute != 0) // false

	// Sizes from the shifted iota.
	fmt.Printf("KB=%.0f MB=%.0f GB=%.0f\n", KB, MB, GB)

	// COMMON MISTAKE: relying on the zero value being a "valid" enum member.
	// Since Sunday==0, a zero-value Weekday silently means Sunday. If 0 should
	// mean "unset", reserve it: `Unknown Weekday = iota` as the first entry.
}
