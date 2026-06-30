package auth

import (
	"errors"
	"testing"
)

func TestNewVerifierParsing(t *testing.T) {
	cases := []struct {
		name    string
		spec    string
		wantErr bool
		keys    int
	}{
		{"empty is valid (no keys, dev)", "", false, 0},
		{"single key read+write", "ops:s3cret:read|write", false, 1},
		{"two keys", "ops:a:read|write,dash:b:read", false, 2},
		{"whitespace tolerated", " ops : a : read | write ", false, 1},
		{"missing scopes field", "ops:a", true, 0},
		{"empty secret rejected", "ops::read", true, 0},
		{"empty id rejected", ":a:read", true, 0},
		{"unknown scope rejected", "ops:a:admin", true, 0},
		{"duplicate id rejected", "ops:a:read,ops:b:read", true, 0},
		{"duplicate secret rejected", "ops:samesecret:read,dash:samesecret:read", true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, err := NewVerifier(tc.spec)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for %q, got nil", tc.spec)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := len(v.byHash); got != tc.keys {
				t.Errorf("keys: got %d, want %d", got, tc.keys)
			}
		})
	}
}

func TestVerify(t *testing.T) {
	v, err := NewVerifier("ops:s3cret:read|write,dash:readonly-key:read")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	t.Run("valid ops key has both scopes", func(t *testing.T) {
		p, err := v.Verify("s3cret")
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		if p.KeyID != "ops" || !p.Has(ScopeRead) || !p.Has(ScopeWrite) {
			t.Errorf("unexpected principal: %+v", p)
		}
	})

	t.Run("readonly key lacks write", func(t *testing.T) {
		p, err := v.Verify("readonly-key")
		if err != nil {
			t.Fatalf("verify: %v", err)
		}
		if !p.Has(ScopeRead) || p.Has(ScopeWrite) {
			t.Errorf("readonly principal should not have write: %+v", p)
		}
	})

	t.Run("empty token rejected", func(t *testing.T) {
		if _, err := v.Verify(""); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("got %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("wrong token rejected", func(t *testing.T) {
		if _, err := v.Verify("not-a-key"); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("got %v, want ErrUnauthenticated", err)
		}
	})

	t.Run("token matching a prefix is rejected (no partial match)", func(t *testing.T) {
		if _, err := v.Verify("s3cre"); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("partial token must not authenticate")
		}
	})
}
