package main

// ============================================================================
// TOPIC: The Repository Pattern
// ----------------------------------------------------------------------------
// WHAT: A "repository" is an object that hides HOW data is stored behind a
//       small set of methods like Get / Save / Delete. The rest of your app
//       talks to the interface and never sees SQL, HTTP, or a map.
//
// WHY:  - Swappable storage: in-memory for tests, Postgres in production.
//       - Decoupling: business logic (the service) does not know about drivers.
//       - Testability: you can run the whole service against a fake store with
//         zero infrastructure (exactly what we do below — no real DB needed).
//
// ANALOGY: A repository is like a librarian. You ask "give me book #42" and you
//          don't care whether the book is on a shelf, in a basement, or scanned
//          into a computer. The librarian knows; you just ask.
//
// KEY IDEA — "interface owned by the CONSUMER":
//   In Go the IDIOM is that the package that USES the repository declares the
//   interface, listing only the methods IT needs. The storage package returns a
//   concrete struct. This is the opposite of Java, where the storage layer
//   usually "owns" and exports the interface.
//
// JS: This is like dependency injection in NestJS/TypeScript where a service
//     depends on an `interface UserRepo` and you bind either a real TypeORM
//     repo or an in-memory mock in the DI container. Same idea, less ceremony.
// ============================================================================

import (
	"errors"
	"fmt"
)

// User is our domain entity (a plain data struct, no storage concerns).
type User struct {
	ID    int
	Name  string
	Email string
}

// ErrNotFound is a sentinel error the consumer can check for.
// JS: like throwing a custom `NotFoundError` class you can `instanceof`-check.
var ErrNotFound = errors.New("user not found")

// ---------------------------------------------------------------------------
// THE INTERFACE — declared next to the CONSUMER (the service below).
// It lists ONLY the methods the service actually calls. Keep it small.
// ---------------------------------------------------------------------------
type UserRepository interface {
	GetByID(id int) (User, error)
	Save(u User) error
	Delete(id int) error
}

// ---------------------------------------------------------------------------
// IN-MEMORY IMPLEMENTATION (map-backed). This stands in for a real database.
//
// REAL POSTGRES EQUIVALENT (in comments):
//   - the map `data` would be a table `users`.
//   - GetByID  -> SELECT * FROM users WHERE id = $1
//   - Save     -> INSERT ... ON CONFLICT (id) DO UPDATE  (an "upsert")
//   - Delete   -> DELETE FROM users WHERE id = $1
//     The method SIGNATURES stay identical, so the service never changes.
//
// ---------------------------------------------------------------------------
type InMemoryUserRepo struct {
	data map[int]User
}

func NewInMemoryUserRepo() *InMemoryUserRepo {
	return &InMemoryUserRepo{data: make(map[int]User)}
}

func (r *InMemoryUserRepo) GetByID(id int) (User, error) {
	u, ok := r.data[id]
	if !ok {
		// SQL: a "no rows" result maps to ErrNotFound for the caller.
		return User{}, ErrNotFound
	}
	return u, nil
}

func (r *InMemoryUserRepo) Save(u User) error {
	// SQL: INSERT ... ON CONFLICT DO UPDATE. The map naturally upserts.
	r.data[u.ID] = u
	return nil
}

func (r *InMemoryUserRepo) Delete(id int) error {
	if _, ok := r.data[id]; !ok {
		return ErrNotFound
	}
	delete(r.data, id)
	return nil
}

// ---------------------------------------------------------------------------
// THE CONSUMER — business logic depends on the INTERFACE, never the concrete.
// Notice: UserService has no idea it's talking to a map. Swap in a SQL repo and
// this code does not change one character. That is the whole payoff.
// ---------------------------------------------------------------------------
type UserService struct {
	repo UserRepository // <- the interface, injected from outside
}

func NewUserService(repo UserRepository) *UserService {
	return &UserService{repo: repo}
}

// Register applies a tiny business rule then persists via the repo.
func (s *UserService) Register(id int, name, email string) error {
	if name == "" {
		return errors.New("name is required") // business rule lives here, not in storage
	}
	return s.repo.Save(User{ID: id, Name: name, Email: email})
}

func (s *UserService) DisplayName(id int) (string, error) {
	u, err := s.repo.GetByID(id)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s <%s>", u.Name, u.Email), nil
}

func main() {
	// Wire the concrete repo into the service. In production you'd pass a
	// SqlUserRepo here instead — that is the ONLY line that would change.
	repo := NewInMemoryUserRepo()
	svc := NewUserService(repo)

	fmt.Println("== Repository Pattern demo ==")

	if err := svc.Register(1, "Ada", "ada@compute.io"); err != nil {
		fmt.Println("register failed:", err)
	}
	name, _ := svc.DisplayName(1)
	fmt.Println("Stored user 1 ->", name)

	// COMMON MISTAKE: leaking storage details into the service, e.g. having the
	// service build SQL strings or check `if err == sql.ErrNoRows`. CORRECT: the
	// repo translates storage errors into domain errors (ErrNotFound) so the
	// service stays storage-agnostic.
	if _, err := svc.DisplayName(99); errors.Is(err, ErrNotFound) {
		fmt.Println("Lookup of user 99 -> not found (handled cleanly)")
	}

	// Business rule enforced before touching storage:
	if err := svc.Register(2, "", "noname@x.io"); err != nil {
		fmt.Println("Register with empty name ->", err)
	}

	fmt.Println("Done.")
}
