// Package helpers demonstrates the testing lifecycle tools that keep tests DRY
// and clean: t.Helper(), t.Cleanup(), and t.Setenv().
//
// These are about SETUP and TEARDOWN — the plumbing around the actual assertion.
package helpers

import (
	"errors"
	"os"
)

// LoadTimeoutSeconds reads a config value from an environment variable.
//
// This is our code under test. It depends on the environment, which is exactly
// the kind of GLOBAL STATE that makes tests tricky — if one test sets the env
// var and forgets to unset it, a later test sees the leftover value. t.Setenv
// (used in the test) solves that automatically.
func LoadTimeoutSeconds() (int, error) {
	v := os.Getenv("APP_TIMEOUT")
	if v == "" {
		return 0, errors.New("APP_TIMEOUT not set")
	}
	n := 0
	for _, r := range v {
		if r < '0' || r > '9' {
			return 0, errors.New("APP_TIMEOUT must be a positive integer")
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}
