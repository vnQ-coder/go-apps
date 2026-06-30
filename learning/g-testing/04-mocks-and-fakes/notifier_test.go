package notify

import (
	"errors"
	"testing"
)

// ===========================================================================
// A FAKE: a real, working, lightweight implementation.
//
// WHAT: fakeNotifier actually "delivers" — it stores messages in a slice. It
// behaves like the real thing, just in memory. You assert on the RESULTING
// STATE ("did the inbox end up with the right message?").
//
// WHY PREFER FAKES: tests written against a fake assert on OUTCOMES, not on the
// exact sequence of internal calls. That makes them robust — you can refactor
// SignupService (call Send twice, batch, retry) and the test still passes as
// long as the observable result is right. Fakes read like the real world.
//
// ANALOGY: a fake is a toy cash register that really adds up the items. You
// check the total, not "did you press the buttons in this exact order."
//
// JS: closest to an in-memory test implementation you write by hand, e.g. a
//
//	fake repository class, rather than jest.fn().
//
// ===========================================================================
type fakeNotifier struct {
	sent []struct{ to, body string } // the "inbox" — observable end state
}

func (f *fakeNotifier) Send(to, body string) error {
	f.sent = append(f.sent, struct{ to, body string }{to, body})
	return nil
}

func TestRegister_WithFake(t *testing.T) {
	fake := &fakeNotifier{}
	svc := NewSignupService(fake)

	if err := svc.Register("ada@example.com"); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	// Assert on STATE: exactly one message landed, to the right person.
	if len(fake.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(fake.sent))
	}
	got := fake.sent[0]
	if got.to != "ada@example.com" {
		t.Errorf("recipient = %q, want %q", got.to, "ada@example.com")
	}
	if got.body != "Welcome aboard, ada@example.com!" {
		t.Errorf("body = %q, unexpected", got.body)
	}
}

func TestRegister_EmptyEmail_DoesNotSend(t *testing.T) {
	fake := &fakeNotifier{}
	svc := NewSignupService(fake)

	if err := svc.Register(""); err == nil {
		t.Fatal("expected error for empty email, got nil")
	}
	// The fake proves the side effect did NOT happen — nothing was sent.
	if len(fake.sent) != 0 {
		t.Errorf("expected no messages sent, got %d", len(fake.sent))
	}
}

// ===========================================================================
// A MOCK: records HOW it was called and lets you script behaviour, so you can
// assert on the INTERACTION ("was Send called once, with these args?").
//
// WHAT: mockNotifier counts calls, captures the last args, and can be told to
// return an error. You verify the conversation between objects.
//
// WHEN MOCKS EARN THEIR KEEP: when the interaction itself IS the behaviour you
// care about and there's no observable state to check — e.g. "we must call the
// payment gateway exactly once" (never twice = double charge), or forcing an
// error path that a fake can't easily produce.
//
// THE DOWNSIDE: mocks couple the test to the implementation's call pattern.
// Refactor the internals and the mock test breaks even though behaviour is
// unchanged. Hence: prefer fakes; reach for mocks for interaction-critical or
// error-injection cases.
//
// JS: this is the jest.fn() / vi.fn() world — toHaveBeenCalledTimes(1),
//
//	toHaveBeenCalledWith(...), mockRejectedValue(...).
//
// ===========================================================================
type mockNotifier struct {
	calls     int
	lastTo    string
	lastBody  string
	returnErr error // scripted result — inject failures the real thing rarely does
}

func (m *mockNotifier) Send(to, body string) error {
	m.calls++
	m.lastTo, m.lastBody = to, body
	return m.returnErr
}

func TestRegister_WithMock_VerifiesInteraction(t *testing.T) {
	mock := &mockNotifier{}
	svc := NewSignupService(mock)

	if err := svc.Register("grace@example.com"); err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	// Assert on the INTERACTION: called exactly once, with expected args.
	if mock.calls != 1 {
		t.Errorf("Send called %d times, want exactly 1", mock.calls)
	}
	if mock.lastTo != "grace@example.com" {
		t.Errorf("Send to = %q, want %q", mock.lastTo, "grace@example.com")
	}
}

func TestRegister_WithMock_PropagatesError(t *testing.T) {
	// Error injection — a key reason to use a mock: make Send fail on demand.
	mock := &mockNotifier{returnErr: errors.New("smtp down")}
	svc := NewSignupService(mock)

	err := svc.Register("grace@example.com")
	if err == nil {
		t.Fatal("expected Register to propagate the notifier error, got nil")
	}
	// The service wraps with %w, so the original error stays in the chain.
	if !errors.Is(err, mock.returnErr) {
		t.Errorf("error chain = %v, want it to wrap the notifier error", err)
	}
}
