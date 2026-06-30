// Topic 14: Strings, Runes & Bytes
//
// WHAT: A Go string is an immutable sequence of BYTES (usually UTF-8 text).
// A `byte` is one 8-bit value; a `rune` is one Unicode code point (int32).
//
// WHY IT EXISTS: Distinguishing bytes from runes lets Go handle any UTF-8 text
// correctly while staying explicit about the difference between "storage size"
// and "character count."
//
// ANALOGY: A string is a ribbon of bytes. Some characters (é, 世, emoji) take
// several bytes. A rune is "one printed character"; a byte is "one millimeter
// of ribbon." len() measures ribbon, not characters.
//
// JS: JS strings are UTF-16 code units; `str.length` can also mislead for
// emoji. Go's len() counts BYTES; range over a string yields RUNES.
package main

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

func main() {
	s := "Héllo, 世界" // contains multi-byte characters

	// len() returns the number of BYTES, not characters.
	fmt.Println("len (bytes):", len(s)) // > number of visible characters

	// Correct character (rune) count:
	fmt.Println("rune count:", utf8.RuneCountInString(s))

	// Indexing a string gives a BYTE (uint8), not a character.
	fmt.Printf("s[0] = %d (%c)\n", s[0], s[0]) // 72 H

	// COMMON MISTAKE: indexing into multi-byte text expecting a character.
	// s[7] would be a single byte in the middle of '世' — garbage as a char.

	// range over a string decodes UTF-8 and yields (byteIndex, rune).
	fmt.Println("ranging runes:")
	for i, r := range s {
		fmt.Printf("  byte %d -> %c (U+%04X)\n", i, r, r)
	}
	// Notice the byte index JUMPS by more than 1 across multi-byte runes.

	// Convert between string and []rune / []byte explicitly.
	runes := []rune(s)
	fmt.Println("as []rune length:", len(runes)) // == character count
	fmt.Println("3rd character:", string(runes[2]))

	bytes := []byte("abc")
	bytes[0] = 'A' // []byte IS mutable, unlike a string
	fmt.Println("mutated []byte ->", string(bytes))

	// Strings are immutable: you cannot do s[0] = 'h'. Build new ones instead.
	// Efficient assembly with strings.Builder (avoids repeated allocations).
	var b strings.Builder
	for i := 0; i < 3; i++ {
		b.WriteString("ab")
	}
	fmt.Println("built:", b.String()) // ababab

	// Handy strings helpers (JS: includes/toUpperCase/split/trim).
	fmt.Println(strings.Contains(s, "llo"))        // true
	fmt.Println(strings.ToUpper("go"))             // GO
	fmt.Println(strings.Split("a,b,c", ","))       // [a b c]
	fmt.Println(strings.TrimSpace("  hi  ") + "|") // hi|
}
