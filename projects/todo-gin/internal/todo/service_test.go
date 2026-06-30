package todo

import (
	"context"
	"errors"
	"testing"
	"time"
)

var testNow = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// fakeRepo is an in-memory Repository for unit tests. Because Repository is an
// interface defined in THIS package, a tiny map-backed fake satisfies it — no
// database, no mocking framework. This is "prefer a real fake over a mock": the
// fake behaves like storage, so tests exercise real logic.
type fakeRepo struct {
	items map[string]*Todo
}

func newFakeRepo() *fakeRepo { return &fakeRepo{items: map[string]*Todo{}} }

func (f *fakeRepo) Create(_ context.Context, t *Todo) error {
	cp := *t
	f.items[t.ID] = &cp
	return nil
}
func (f *fakeRepo) GetByID(_ context.Context, id string) (*Todo, error) {
	t, ok := f.items[id]
	if !ok {
		return nil, ErrNotFound
	}
	cp := *t
	return &cp, nil
}
func (f *fakeRepo) List(_ context.Context, p ListParams) ([]*Todo, error) {
	var out []*Todo
	for _, t := range f.items {
		if p.Status != "" && t.Status != p.Status {
			continue
		}
		if p.Priority != "" && t.Priority != p.Priority {
			continue
		}
		cp := *t
		out = append(out, &cp)
	}
	return out, nil
}
func (f *fakeRepo) Update(_ context.Context, t *Todo) error {
	if _, ok := f.items[t.ID]; !ok {
		return ErrNotFound
	}
	cp := *t
	f.items[t.ID] = &cp
	return nil
}
func (f *fakeRepo) Delete(_ context.Context, id string) error {
	if _, ok := f.items[id]; !ok {
		return ErrNotFound
	}
	delete(f.items, id)
	return nil
}

func newTestService() (*Service, *fakeRepo) {
	repo := newFakeRepo()
	n := 0
	idgen := func() string { n++; return "todo-" + string(rune('0'+n)) }
	// nil publisher -> service uses the no-op publisher, so these unit tests stay
	// focused on business logic without any event/websocket coupling.
	return NewService(repo, idgen, func() time.Time { return testNow }, nil), repo
}

func TestCreate(t *testing.T) {
	svc, repo := newTestService()
	got, err := svc.Create(context.Background(), CreateInput{Title: "  Buy milk  ", Priority: PriorityHigh})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if got.Title != "Buy milk" { // trimmed
		t.Errorf("title not trimmed: %q", got.Title)
	}
	if got.Status != StatusPending || got.Priority != PriorityHigh {
		t.Errorf("unexpected: %+v", got)
	}
	if _, ok := repo.items[got.ID]; !ok {
		t.Error("not persisted")
	}
}

func TestCreateValidationStopsBeforeDB(t *testing.T) {
	svc, repo := newTestService()
	_, err := svc.Create(context.Background(), CreateInput{Title: "   "})
	if !errors.Is(err, ErrEmptyTitle) {
		t.Fatalf("got %v, want ErrEmptyTitle", err)
	}
	if len(repo.items) != 0 {
		t.Error("nothing should persist on validation failure")
	}
}

func TestCreateDefaultsPriority(t *testing.T) {
	svc, _ := newTestService()
	got, _ := svc.Create(context.Background(), CreateInput{Title: "x"})
	if got.Priority != PriorityMedium {
		t.Errorf("priority default: got %s, want medium", got.Priority)
	}
}

func TestUpdatePartial(t *testing.T) {
	svc, _ := newTestService()
	created, _ := svc.Create(context.Background(), CreateInput{Title: "old", Priority: PriorityLow})

	newTitle := "new title"
	updated, err := svc.Update(context.Background(), created.ID, UpdateInput{Title: &newTitle})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != "new title" {
		t.Errorf("title: got %q", updated.Title)
	}
	if updated.Priority != PriorityLow { // untouched fields preserved
		t.Errorf("priority should be unchanged, got %s", updated.Priority)
	}
}

func TestComplete(t *testing.T) {
	svc, _ := newTestService()
	created, _ := svc.Create(context.Background(), CreateInput{Title: "x"})
	done, err := svc.Complete(context.Background(), created.ID)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	if done.Status != StatusDone {
		t.Errorf("status: got %s, want done", done.Status)
	}
	// completing again is idempotent (already done -> done)
	if _, err := svc.Complete(context.Background(), created.ID); err != nil {
		t.Errorf("re-complete should be idempotent: %v", err)
	}
}

func TestListFilters(t *testing.T) {
	svc, _ := newTestService()
	a, _ := svc.Create(context.Background(), CreateInput{Title: "a", Priority: PriorityHigh})
	_, _ = svc.Create(context.Background(), CreateInput{Title: "b", Priority: PriorityLow})
	_, _ = svc.Complete(context.Background(), a.ID)

	done, _ := svc.List(context.Background(), ListParams{Status: StatusDone})
	if len(done) != 1 {
		t.Errorf("filter by done: got %d, want 1", len(done))
	}
	high, _ := svc.List(context.Background(), ListParams{Priority: PriorityHigh})
	if len(high) != 1 {
		t.Errorf("filter by high: got %d, want 1", len(high))
	}
}

func TestGetAndDeleteNotFound(t *testing.T) {
	svc, _ := newTestService()
	if _, err := svc.Get(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("get missing: got %v", err)
	}
	if err := svc.Delete(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete missing: got %v", err)
	}
}

// spyPublisher records every event the service emits, so we can assert the
// event-publishing contract the WebSocket hub relies on.
type spyPublisher struct{ events []Event }

func (s *spyPublisher) Publish(e Event) { s.events = append(s.events, e) }

// TestServiceEmitsEvents proves the create/complete/delete operations publish
// the right domain events. This is the unit-level guarantee behind the live
// WebSocket feed: if these fire, the hub has something to broadcast.
func TestServiceEmitsEvents(t *testing.T) {
	repo := newFakeRepo()
	n := 0
	idgen := func() string { n++; return "todo-" + string(rune('0'+n)) }
	spy := &spyPublisher{}
	svc := NewService(repo, idgen, func() time.Time { return testNow }, spy)

	created, err := svc.Create(context.Background(), CreateInput{Title: "ship it"})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.Complete(context.Background(), created.ID); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if err := svc.Delete(context.Background(), created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	wantTypes := []EventType{EventCreated, EventCompleted, EventDeleted}
	if len(spy.events) != len(wantTypes) {
		t.Fatalf("got %d events, want %d (%v)", len(spy.events), len(wantTypes), spy.events)
	}
	for i, want := range wantTypes {
		if spy.events[i].Type != want {
			t.Errorf("event[%d].Type = %q, want %q", i, spy.events[i].Type, want)
		}
	}
	if spy.events[2].ID != created.ID {
		t.Errorf("delete event ID = %q, want %q", spy.events[2].ID, created.ID)
	}
}
