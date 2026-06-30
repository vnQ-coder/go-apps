// Package mongorepo is the MongoDB implementation of todo.Repository.
//
// It lives in its OWN package so the domain (package todo) stays free of any
// Mongo import. It imports the domain; the domain never imports it. The
// todo.Repository interface is satisfied STRUCTURALLY — this type doesn't even
// reference the interface name.
//
// JS: this is your Mongoose/`mongodb` data-access layer, isolated behind the
// repository interface so the rest of the app never sees a BSON filter.
package mongorepo

import (
	"context"
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/muhammadjamil/todo-api/internal/todo"
)

// Repo wraps a Mongo collection. Stateless and safe for concurrent use — the
// driver's *mongo.Collection is goroutine-safe, so one Repo is shared by all
// HTTP requests.
type Repo struct {
	coll *mongo.Collection
}

// New builds a Repo over the "todos" collection of the given database.
func New(db *mongo.Database) *Repo {
	return &Repo{coll: db.Collection("todos")}
}

// EnsureIndexes creates the indexes the query patterns need. Calling this at
// startup is idempotent (Mongo skips an index that already exists). Without the
// index, a filtered+sorted list query would do a full collection scan.
func (r *Repo) EnsureIndexes(ctx context.Context) error {
	_, err := r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "status", Value: 1}, {Key: "created_at", Value: -1}},
	})
	if err != nil {
		return fmt.Errorf("create index: %w", err)
	}
	return nil
}

// Create inserts a new todo. ctx is first so a cancelled request aborts the
// write instead of wasting DB work.
func (r *Repo) Create(ctx context.Context, t *todo.Todo) error {
	if _, err := r.coll.InsertOne(ctx, t); err != nil {
		return fmt.Errorf("insert todo: %w", err)
	}
	return nil
}

// GetByID loads one todo. mongo.ErrNoDocuments is mapped to the DOMAIN's
// ErrNotFound so callers depend only on the todo package, never on the driver.
func (r *Repo) GetByID(ctx context.Context, id string) (*todo.Todo, error) {
	var t todo.Todo
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&t)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, todo.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find todo: %w", err)
	}
	return &t, nil
}

// List returns a filtered, paginated, newest-first page of todos.
func (r *Repo) List(ctx context.Context, p todo.ListParams) ([]*todo.Todo, error) {
	filter := bson.M{}
	if p.Status != "" {
		filter["status"] = string(p.Status)
	}
	if p.Priority != "" {
		filter["priority"] = string(p.Priority)
	}

	opts := options.Find().
		SetSort(bson.D{{Key: "created_at", Value: -1}}).
		SetSkip(int64(p.Offset)).
		SetLimit(int64(p.Limit))

	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("query todos: %w", err)
	}
	defer cur.Close(ctx)

	var todos []*todo.Todo
	if err := cur.All(ctx, &todos); err != nil {
		return nil, fmt.Errorf("decode todos: %w", err)
	}
	return todos, nil
}

// Update replaces the whole document for this id. MatchedCount == 0 means the
// id didn't exist -> ErrNotFound.
func (r *Repo) Update(ctx context.Context, t *todo.Todo) error {
	res, err := r.coll.ReplaceOne(ctx, bson.M{"_id": t.ID}, t)
	if err != nil {
		return fmt.Errorf("replace todo: %w", err)
	}
	if res.MatchedCount == 0 {
		return todo.ErrNotFound
	}
	return nil
}

// Delete removes a todo. DeletedCount == 0 means it wasn't there.
func (r *Repo) Delete(ctx context.Context, id string) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return fmt.Errorf("delete todo: %w", err)
	}
	if res.DeletedCount == 0 {
		return todo.ErrNotFound
	}
	return nil
}
