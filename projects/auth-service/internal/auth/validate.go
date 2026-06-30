package auth

import (
	"net/mail"
	"strings"
	"unicode"
)

// This file holds pure validation helpers — no I/O, trivially unit-testable.

// normalizeEmail lowercases and trims an email so "Foo@Bar.com " and
// "foo@bar.com" are treated as the same account. We store the normalized form,
// which makes the unique constraint behave the way users expect.
func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// validateEmail checks the address parses as a single valid mailbox. We use the
// stdlib net/mail parser rather than a hand-rolled regex — email grammar is
// notoriously hairy and regexes get it wrong. Returns ErrInvalidEmail on
// failure so the handler can map it to 400.
//
// JS: comparable to using a vetted validator (validator.isEmail) instead of a
// home-grown regex.
func validateEmail(email string) error {
	if email == "" {
		return ErrInvalidEmail
	}
	addr, err := mail.ParseAddress(email)
	if err != nil {
		return ErrInvalidEmail
	}
	// ParseAddress accepts "Name <a@b.com>"; we want the bare address only.
	if addr.Address != email {
		return ErrInvalidEmail
	}
	return nil
}

// Password policy constants. Kept conservative and explicit. A real product
// would also screen against breached-password lists (e.g. HaveIBeenPwned k-
// anonymity API), but that's out of scope for this learning service.
const (
	minPasswordLen = 10
	maxPasswordLen = 128 // bcrypt only hashes the first 72 BYTES; we also cap
	// overall length to avoid DoS via huge inputs and to stay well-defined.
)

// validatePassword enforces a basic strength policy: length plus character
// diversity (upper, lower, digit). Returns ErrWeakPassword on failure.
//
// WHY length first: length is the single biggest factor in password strength.
// The character-class rules are a pragmatic nudge, not a panacea.
func validatePassword(pw string) error {
	if len(pw) < minPasswordLen || len(pw) > maxPasswordLen {
		return ErrWeakPassword
	}
	var hasUpper, hasLower, hasDigit bool
	for _, r := range pw {
		switch {
		case unicode.IsUpper(r):
			hasUpper = true
		case unicode.IsLower(r):
			hasLower = true
		case unicode.IsDigit(r):
			hasDigit = true
		}
	}
	if !hasUpper || !hasLower || !hasDigit {
		return ErrWeakPassword
	}
	return nil
}
