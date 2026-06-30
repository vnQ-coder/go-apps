package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/bcrypt"
)

// Service implements the auth use-cases. It's a plain struct holding its
// injected dependencies (the ports). Everything it needs to do its job is
// passed in via NewService — no globals, no hidden state. That's what makes it
// unit-testable with fakes.
//
// JS: think of an AuthService class whose constructor receives { repo, issuer,
// idgen, clock, accessTTL, refreshTTL } — explicit dependency injection.
type Service struct {
	repo       Repository
	issuer     TokenIssuer
	idgen      IDGenerator
	clock      Clock
	accessTTL  time.Duration
	refreshTTL time.Duration
	bcryptCost int
}

// NewService wires the Service. accessTTL/refreshTTL come from config. We pin
// the bcrypt cost here (default if zero) so it's explicit and tunable.
func NewService(
	repo Repository,
	issuer TokenIssuer,
	idgen IDGenerator,
	clock Clock,
	accessTTL, refreshTTL time.Duration,
) *Service {
	return &Service{
		repo:       repo,
		issuer:     issuer,
		idgen:      idgen,
		clock:      clock,
		accessTTL:  accessTTL,
		refreshTTL: refreshTTL,
		bcryptCost: bcrypt.DefaultCost, // currently 10; a sane prod default.
	}
}

// TokenPair is what Login/Refresh return to the caller. AccessToken is a JWT;
// RefreshToken is the opaque plaintext (shown to the client exactly once).
type TokenPair struct {
	AccessToken  string
	RefreshToken string
	ExpiresIn    int // access token lifetime in seconds, for client convenience
}

// Register creates a new account. Steps: validate email + password strength,
// bcrypt-hash the password, persist. Returns the created User (without the
// hash being meaningful to callers) or ErrEmailTaken / validation errors.
//
// ctx is first by convention so the whole operation is cancelable.
func (s *Service) Register(ctx context.Context, email, password string) (User, error) {
	email = normalizeEmail(email)
	if err := validateEmail(email); err != nil {
		return User{}, err // already a sentinel (ErrInvalidEmail)
	}
	if err := validatePassword(password); err != nil {
		return User{}, err // ErrWeakPassword
	}

	// bcrypt automatically generates a per-password salt and embeds it in the
	// output, plus the cost factor. It's deliberately SLOW to thwart brute
	// force. We NEVER store the plaintext password.
	//
	// JS: bcrypt.hash(password, 10).
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.bcryptCost)
	if err != nil {
		return User{}, fmt.Errorf("auth: hashing password: %w", err)
	}

	u := User{
		ID:           s.idgen.NewID(),
		Email:        email,
		PasswordHash: string(hash),
		CreatedAt:    s.clock.Now().UTC(),
	}
	if err := s.repo.CreateUser(ctx, u); err != nil {
		// The adapter maps a unique-violation to ErrEmailTaken; pass it
		// through. errors.Is lets us check despite wrapping.
		if errors.Is(err, ErrEmailTaken) {
			return User{}, ErrEmailTaken
		}
		return User{}, fmt.Errorf("auth: creating user: %w", err)
	}
	return u, nil
}

// Login verifies credentials and issues a fresh token pair.
//
// SECURITY: on any failure (unknown email OR wrong password) we return the
// SAME ErrInvalidCredentials. Leaking "email not found" vs "wrong password"
// would let an attacker enumerate which emails are registered.
func (s *Service) Login(ctx context.Context, email, password string) (TokenPair, error) {
	email = normalizeEmail(email)

	u, err := s.repo.FindUserByEmail(ctx, email)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			// Note: we still pay the cost of a bcrypt comparison below in the
			// happy path; for the not-found path we simply return. (A fully
			// constant-time login would hash against a dummy here to equalize
			// timing — omitted for clarity in this learning service.)
			return TokenPair{}, ErrInvalidCredentials
		}
		return TokenPair{}, fmt.Errorf("auth: finding user: %w", err)
	}

	// bcrypt.CompareHashAndPassword is itself constant-time w.r.t. the hash.
	// JS: bcrypt.compare(password, user.passwordHash).
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return TokenPair{}, ErrInvalidCredentials
	}

	return s.issueTokenPair(ctx, u.ID)
}

// Refresh implements single-use, ROTATING refresh tokens. On each use we:
//  1. look up the presented token by its hash,
//  2. ensure it's active (not revoked, not expired),
//  3. REVOKE the old token,
//  4. issue a brand-new access+refresh pair.
//
// This rotation is a key security property: a leaked refresh token is usable at
// most once, and reuse of an already-rotated token fails (it's revoked). It
// also enables "refresh token reuse detection" patterns in more advanced
// systems.
func (s *Service) Refresh(ctx context.Context, refreshPlaintext string) (TokenPair, error) {
	now := s.clock.Now()
	hash := hashToken(refreshPlaintext)

	rt, err := s.repo.FindRefreshTokenByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrTokenInvalid) {
			return TokenPair{}, ErrTokenInvalid
		}
		return TokenPair{}, fmt.Errorf("auth: finding refresh token: %w", err)
	}

	// Defense in depth: constant-time confirm the stored hash matches what we
	// computed (it will, since we queried by it, but this keeps the habit).
	if !constantTimeEqual(rt.TokenHash, hash) {
		return TokenPair{}, ErrTokenInvalid
	}

	// Distinguish revoked vs expired for precise client feedback.
	if rt.RevokedAt != nil {
		return TokenPair{}, ErrTokenRevoked
	}
	if !now.Before(rt.ExpiresAt) {
		return TokenPair{}, ErrTokenExpired
	}

	// Rotate: revoke the old token first. If issuing the new pair fails after
	// this, the worst case is the user must log in again — safe (fail closed).
	if err := s.repo.RevokeRefreshToken(ctx, rt.ID, now); err != nil {
		return TokenPair{}, fmt.Errorf("auth: revoking old refresh token: %w", err)
	}

	return s.issueTokenPair(ctx, rt.UserID)
}

// Logout revokes the presented refresh token. Idempotent: logging out with an
// unknown/already-revoked token is treated as success (no information leak, and
// the desired end state — "token unusable" — already holds).
func (s *Service) Logout(ctx context.Context, refreshPlaintext string) error {
	hash := hashToken(refreshPlaintext)
	rt, err := s.repo.FindRefreshTokenByHash(ctx, hash)
	if err != nil {
		if errors.Is(err, ErrTokenInvalid) {
			return nil // nothing to revoke; the goal is already met
		}
		return fmt.Errorf("auth: finding refresh token: %w", err)
	}
	if err := s.repo.RevokeRefreshToken(ctx, rt.ID, s.clock.Now()); err != nil {
		return fmt.Errorf("auth: revoking refresh token: %w", err)
	}
	return nil
}

// Me returns the authenticated user's profile, given their ID (extracted from a
// verified access token by the HTTP auth middleware).
func (s *Service) Me(ctx context.Context, userID string) (User, error) {
	u, err := s.repo.FindUserByID(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return User{}, ErrUserNotFound
		}
		return User{}, fmt.Errorf("auth: finding user by id: %w", err)
	}
	return u, nil
}

// VerifyAccessToken is used by the HTTP auth middleware to validate a bearer
// token and extract the user ID. Kept on the Service so the middleware depends
// only on the auth package, not on the jwt library directly.
func (s *Service) VerifyAccessToken(token string) (string, error) {
	return s.issuer.Verify(token, s.clock.Now())
}

// issueTokenPair is the shared helper used by Login and Refresh. It mints the
// access JWT and a fresh rotating refresh token, and persists the refresh
// token's hash.
func (s *Service) issueTokenPair(ctx context.Context, userID string) (TokenPair, error) {
	now := s.clock.Now()

	access, err := s.issuer.Issue(userID, now, s.accessTTL)
	if err != nil {
		return TokenPair{}, fmt.Errorf("auth: issuing access token: %w", err)
	}

	plaintext, hash, err := generateRefreshToken()
	if err != nil {
		return TokenPair{}, err
	}

	rt := RefreshToken{
		ID:        s.idgen.NewID(),
		UserID:    userID,
		TokenHash: hash,
		ExpiresAt: now.Add(s.refreshTTL),
		CreatedAt: now.UTC(),
	}
	if err := s.repo.CreateRefreshToken(ctx, rt); err != nil {
		return TokenPair{}, fmt.Errorf("auth: storing refresh token: %w", err)
	}

	return TokenPair{
		AccessToken:  access,
		RefreshToken: plaintext,
		ExpiresIn:    int(s.accessTTL.Seconds()),
	}, nil
}
