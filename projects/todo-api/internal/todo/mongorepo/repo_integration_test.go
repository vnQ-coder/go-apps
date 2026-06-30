//go:build integration

// This file only compiles/runs under `go test -tags=integration`, keeping the
// default `go test ./...` fast and DB-free. It exercises the REAL Mongo driver
// against a real server, proving the BSON mapping and queries actually work.
package mongorepo

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/muhammadjamil/todo-api/internal/todo"
)

func testURI() string {
	if v := os.Getenv("TEST_MONGO_URI"); v != "" {
		return v
	}
	return "mongodb://localhost:27017"
}

// setup connects, drops the test collection for isolation, ensures indexes, and
// returns a clean Repo. t.Cleanup disconnects afterward.
func setup(t *testing.T) *Repo {
	t.Helper()
	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI(testURI()))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatalf("ping: %v", err)
	}
	db := client.Database("todo-db-test")
	if err := db.Collection("todos").Drop(ctx); err != nil {
		t.Fatalf("drop: %v", err)
	}
	t.Cleanup(func() {
		_ = client.Disconnect(context.Background())
	})
	r := New(db)
	if err := r.EnsureIndexes(ctx); err != nil {
		t.Fatalf("indexes: %v", err)
	}
	return r
}

func mkTodo(t *testing.T, id, title string) *todo.Todo {
	t.Helper()
	td, err := todo.New(id, title, "desc", todo.PriorityHigh, []string{"home"}, nil, time.Now().UTC())
	if err != nil {
		t.Fatalf("new todo: %v", err)
	}
	return td
}

func TestCreateGetUpdateDelete(t *testing.T) {
	r := setup(t)
	ctx := context.Background()

	want := mkTodo(t, "it-1", "Buy milk")
	if err := r.Create(ctx, want); err != nil {
		t.Fatalf("create: %v", err)
	}

	got, err := r.GetByID(ctx, "it-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Title != "Buy milk" || got.Priority != todo.PriorityHigh || len(got.Tags) != 1 {
		t.Errorf("round-trip mismatch: %+v", got)
	}

	got.Title = "Buy oat milk"
	if err := r.Update(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	reloaded, _ := r.GetByID(ctx, "it-1")
	if reloaded.Title != "Buy oat milk" {
		t.Errorf("update not persisted: %q", reloaded.Title)
	}

	if err := r.Delete(ctx, "it-1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := r.GetByID(ctx, "it-1"); !errors.Is(err, todo.ErrNotFound) {
		t.Errorf("after delete: got %v, want ErrNotFound", err)
	}
}

func TestGetNotFound(t *testing.T) {
	r := setup(t)
	if _, err := r.GetByID(context.Background(), "nope"); !errors.Is(err, todo.ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}

func TestListFilterAndPaging(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		td := mkTodo(t, "list-"+string(rune('a'+i)), "task")
		if err := r.Create(ctx, td); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	got, err := r.List(ctx, todo.ListParams{Priority: todo.PriorityHigh, Limit: 2, Offset: 0})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("paging: got %d, want 2", len(got))
	}
}
