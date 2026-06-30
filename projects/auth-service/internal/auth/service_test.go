package auth

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

// --- test doubles (fakes) ------------------------------------------------
//
// These satisfy the ports the Service depends on. Because the interfaces are
// defined in THIS package (consumer-owned), a tiny in-memory fake lets us test
// all the security logic — rotation, revocation, expiry — with no database and
// no real clock.

type fakeRepo struct {
	usersByEmail map[string]User
	usersByID    map[string]User
	tokens       map[string]RefreshToken // keyed by TokenHash
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		usersByEmail: map[string]User{},
		usersByID:    map[string]User{},
		tokens:       map[string]RefreshToken{},
	}
}

func (f *fakeRepo) CreateUser(_ context.Context, u User) error {
	if _, ok := f.usersByEmail[u.Email]; ok {
		return ErrEmailTaken
	}
	f.usersByEmail[u.Email] = u
	f.usersByID[u.ID] = u
	return nil
}
func (f *fakeRepo) FindUserByEmail(_ context.Context, email string) (User, error) {
	u, ok := f.usersByEmail[email]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return u, nil
}
func (f *fakeRepo) FindUserByID(_ context.Context, id string) (User, error) {
	u, ok := f.usersByID[id]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return u, nil
}
func (f *fakeRepo) CreateRefreshToken(_ context.Context, t RefreshToken) error {
	f.tokens[t.TokenHash] = t
	return nil
}
func (f *fakeRepo) FindRefreshTokenByHash(_ context.Context, hash string) (RefreshToken, error) {
	t, ok := f.tokens[hash]
	if !ok {
		return RefreshToken{}, ErrTokenInvalid
	}
	return t, nil
}
func (f *fakeRepo) RevokeRefreshToken(_ context.Context, id string, now time.Time) error {
	for k, t := range f.tokens {
		if t.ID == id {
			t.RevokedAt = &now
			f.tokens[k] = t
		}
	}
	return nil
}
func (f *fakeRepo) Ping(context.Context) error { return nil }

// fakeIssuer mints predictable tokens so tests don't depend on JWT internals.
type fakeIssuer struct{}

func (fakeIssuer) Issue(userID string, _ time.Time, _ time.Duration) (string, error) {
	return "access-for-" + userID, nil
}
func (fakeIssuer) Verify(token string, _ time.Time) (string, error) {
	const p = "access-for-"
	if len(token) > len(p) && token[:len(p)] == p {
		return token[len(p):], nil
	}
	return "", ErrTokenInvalid
}

type seqIDGen struct{ n int }

func (g *seqIDGen) NewID() string { g.n++; return fmt.Sprintf("id-%d", g.n) }

// fakeClock is a movable clock — the key to testing expiry without sleeping.
type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestService() (*Service, *fakeRepo, *fakeClock) {
	repo := newFakeRepo()
	clk := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	svc := NewService(repo, fakeIssuer{}, &seqIDGen{}, clk, 15*time.Minute, 24*time.Hour)
	return svc, repo, clk
}

const goodPassword = "Hunter2Pass" // upper + lower + digit, length ok

// --- tests ----------------------------------------------------------------

func TestRegister(t *testing.T) {
	svc, _, _ := newTestService()
	ctx := context.Background()

	u, err := svc.Register(ctx, "Alice@Example.com", goodPassword)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	if u.Email != "alice@example.com" {
		t.Errorf("email should be normalized to lowercase, got %q", u.Email)
	}
	if u.PasswordHash == "" || u.PasswordHash == goodPassword {
		t.Error("password must be hashed, never stored as plaintext")
	}

	if _, err := svc.Register(ctx, "alice@example.com", goodPassword); !errors.Is(err, ErrEmailTaken) {
		t.Errorf("duplicate email: got %v, want ErrEmailTaken", err)
	}
	if _, err := svc.Register(ctx, "bob@example.com", "weak"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("weak password: got %v, want ErrWeakPassword", err)
	}
	if _, err := svc.Register(ctx, "not-an-email", goodPassword); !errors.Is(err, ErrInvalidEmail) {
		t.Errorf("bad email: got %v, want ErrInvalidEmail", err)
	}
}

func TestLogin(t *testing.T) {
	svc, _, _ := newTestService()
	ctx := context.Background()
	_, _ = svc.Register(ctx, "alice@example.com", goodPassword)

	pair, err := svc.Login(ctx, "alice@example.com", goodPassword)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if pair.AccessToken == "" || pair.RefreshToken == "" {
		t.Error("login must return both tokens")
	}

	if _, err := svc.Login(ctx, "alice@example.com", "WrongPass9"); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("wrong password: got %v, want ErrInvalidCredentials", err)
	}
	// Unknown email must NOT leak that the account is missing — same generic error.
	if _, err := svc.Login(ctx, "nobody@example.com", goodPassword); !errors.Is(err, ErrInvalidCredentials) {
		t.Errorf("unknown email: got %v, want ErrInvalidCredentials", err)
	}
}

func TestRefreshRotation(t *testing.T) {
	svc, _, _ := newTestService()
	ctx := context.Background()
	_, _ = svc.Register(ctx, "alice@example.com", goodPassword)
	pair, _ := svc.Login(ctx, "alice@example.com", goodPassword)

	// Refreshing returns a NEW pair...
	next, err := svc.Refresh(ctx, pair.RefreshToken)
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if next.RefreshToken == pair.RefreshToken {
		t.Error("rotation: a new refresh token must be issued")
	}
	// ...and the OLD refresh token is now revoked (single-use). Reuse must fail.
	if _, err := svc.Refresh(ctx, pair.RefreshToken); err == nil {
		t.Error("reusing a rotated refresh token must fail (replay protection)")
	}
}

func TestLogoutRevokes(t *testing.T) {
	svc, _, _ := newTestService()
	ctx := context.Background()
	_, _ = svc.Register(ctx, "alice@example.com", goodPassword)
	pair, _ := svc.Login(ctx, "alice@example.com", goodPassword)

	if err := svc.Logout(ctx, pair.RefreshToken); err != nil {
		t.Fatalf("logout: %v", err)
	}
	if _, err := svc.Refresh(ctx, pair.RefreshToken); err == nil {
		t.Error("a refresh token must not work after logout")
	}
}

func TestRefreshExpired(t *testing.T) {
	svc, _, clk := newTestService()
	ctx := context.Background()
	_, _ = svc.Register(ctx, "alice@example.com", goodPassword)
	pair, _ := svc.Login(ctx, "alice@example.com", goodPassword)

	// Jump past the 24h refresh TTL — the fake clock makes this instant.
	clk.advance(25 * time.Hour)
	if _, err := svc.Refresh(ctx, pair.RefreshToken); err == nil {
		t.Error("an expired refresh token must be rejected")
	}
}
