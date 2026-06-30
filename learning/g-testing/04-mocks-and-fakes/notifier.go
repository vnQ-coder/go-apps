// Package notify demonstrates test doubles: FAKES and MOCKS, and the Go
// philosophy of "define the interface at the CONSUMER, prefer fakes over mocks."
//
// KEY GO IDIOM — "accept interfaces, return structs", and define the interface
// where it's USED, not where it's implemented. The consumer (SignupService)
// declares the tiny interface it needs. Production code passes a real emailer;
// tests pass a double. The real emailer doesn't even know this interface exists.
//
// JS: in Jest you'd often jest.mock('./emailer') the whole module. Go has no
//
//	module-level monkey-patching by default; instead you inject a dependency
//	that satisfies an interface. Cleaner, more explicit, compiler-checked.
package notify

import (
	"errors"
	"fmt"
)

// Notifier is the SMALL interface the consumer needs. "Interface segregation":
// SignupService only needs to send one welcome message, so the interface has
// exactly one method. Small interfaces are trivial to fake.
type Notifier interface {
	Send(to, body string) error
}

// SignupService is the code under test. It depends on a Notifier — any value
// that can Send. It has no idea whether that's a real SMTP client, an in-memory
// fake, or a recording mock.
type SignupService struct {
	notifier Notifier
}

func NewSignupService(n Notifier) *SignupService {
	return &SignupService{notifier: n}
}

// Register validates the email then sends a welcome note. We want to test:
//   - it rejects empty emails (and does NOT send)
//   - on success it sends the right body to the right address
//   - it surfaces a notifier error
func (s *SignupService) Register(email string) error {
	if email == "" {
		return errors.New("email is required")
	}
	body := fmt.Sprintf("Welcome aboard, %s!", email)
	if err := s.notifier.Send(email, body); err != nil {
		return fmt.Errorf("sending welcome: %w", err)
	}
	return nil
}
