// Package inventory is the DOMAIN for stock reservation. Like package order, it
// is the dependency-free heart: no pgx, no SQL, no HTTP. It defines the concepts
// (a reservation Line) and the failure modes (sentinel errors) that the rest of
// the system speaks in. Keeping it import-light means the service can be unit
// tested with an in-memory fake and the domain can never accidentally take a
// dependency on infrastructure.
package inventory

import "errors"

// Line is one item in a reservation request: "hold Quantity units of SKU".
//
// It is intentionally separate from order.Item. Inventory only cares about
// "what SKU, how many" — it has no concept of price. Coupling to order.Item
// would drag pricing/money rules into a package that shouldn't know about them.
// Decoupling here keeps each domain focused (and lets inventory be reused by
// non-order flows later, e.g. manual stock holds).
type Line struct {
	SKU      string
	Quantity int
}

// Stock is a read-only snapshot of one SKU's inventory, for views like the ops
// dashboard. It's separate from the reservation Line because reading stock
// levels and requesting a hold are different concerns.
type Stock struct {
	SKU       string `json:"sku"`
	Available int    `json:"available"`
	Reserved  int    `json:"reserved"`
}

// Domain sentinel errors. Exporting them lets callers branch on a SPECIFIC
// failure via errors.Is, instead of fragile string matching. The service and
// the postgres repo both return these so HTTP handlers depend only on this
// domain package, never on pgx's error types.
var (
	// ErrInsufficientStock means at least one SKU did not have enough available
	// units to satisfy the request. Because Reserve is all-or-nothing, this
	// means the WHOLE reservation was rolled back — nothing changed.
	ErrInsufficientStock = errors.New("insufficient stock")

	// ErrSKUNotFound means a requested SKU has no inventory row at all. This is
	// distinct from "out of stock": an unknown SKU is a caller/data error, while
	// zero stock is a normal, expected business outcome.
	ErrSKUNotFound = errors.New("sku not found")

	// ErrInvalidQuantity guards the input: a reservation line must request a
	// positive number of units. Zero or negative is a programming/caller bug, so
	// we reject it before ever touching the database.
	ErrInvalidQuantity = errors.New("reservation quantity must be positive")
)
