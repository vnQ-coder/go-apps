// Package rediscache is a CACHING DECORATOR around a todo.Repository.
//
// This is the decorator pattern in its purest Go form: CachingRepo implements
// the SAME todo.Repository interface, wraps another repository ("next"), and
// adds a Redis read-through cache around it. Because it satisfies the interface,
// the service is wired with it instead of the raw Mongo repo and never knows a
// cache exists. Swap it out and nothing else changes.
//
// Strategy: cache-aside (read-through on GetByID; invalidate on write).
// The cache is an OPTIMIZATION, not a dependency — every Redis error FAILS OPEN
// (logs + falls through to Mongo), so a Redis outage degrades performance, never
// correctness.
//
// JS: like wrapping a repo with an ioredis read-through layer.
package rediscache

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/muhammadjamil/todo-api/internal/todo"
)

// CachingRepo wraps any todo.Repository with a Redis cache.
type CachingRepo struct {
	next todo.Repository // the real store (Mongo)
	rdb  *redis.Client
	ttl  time.Duration
	log  *slog.Logger
}

// New builds the decorator. next is the underlying repository to cache.
func New(next todo.Repository, rdb *redis.Client, ttl time.Duration, log *slog.Logger) *CachingRepo {
	if log == nil {
		log = slog.Default()
	}
	return &CachingRepo{next: next, rdb: rdb, ttl: ttl, log: log}
}

func cacheKey(id string) string { return "todo:" + id }

// GetByID is the read-through path: try Redis first; on a miss, load from the
// underlying store and populate the cache. Any Redis error falls through to the
// store (fail open).
func (c *CachingRepo) GetByID(ctx context.Context, id string) (*todo.Todo, error) {
	if data, err := c.rdb.Get(ctx, cacheKey(id)).Bytes(); err == nil {
		var t todo.Todo
		if jsonErr := json.Unmarshal(data, &t); jsonErr == nil {
			return &t, nil // CACHE HIT
		}
		// Corrupt cache entry — ignore it and reload from the source of truth.
	} else if !errors.Is(err, redis.Nil) {
		c.log.WarnContext(ctx, "cache get failed; falling through to store", "err", err)
	}

	t, err := c.next.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if data, err := json.Marshal(t); err == nil {
		if setErr := c.rdb.Set(ctx, cacheKey(id), data, c.ttl).Err(); setErr != nil {
			c.log.WarnContext(ctx, "cache set failed", "err", setErr)
		}
	}
	return t, nil
}

// Create just delegates — a brand-new todo isn't cached until it's first read.
func (c *CachingRepo) Create(ctx context.Context, t *todo.Todo) error {
	return c.next.Create(ctx, t)
}

// Update writes through to the store, then INVALIDATES the cache entry so the
// next read repopulates it with fresh data.
func (c *CachingRepo) Update(ctx context.Context, t *todo.Todo) error {
	if err := c.next.Update(ctx, t); err != nil {
		return err
	}
	c.invalidate(ctx, t.ID)
	return nil
}

// Delete removes from the store and evicts the cache entry.
func (c *CachingRepo) Delete(ctx context.Context, id string) error {
	if err := c.next.Delete(ctx, id); err != nil {
		return err
	}
	c.invalidate(ctx, id)
	return nil
}

// List is NOT cached: caching paginated/filtered list results correctly is hard
// (every write would have to invalidate many list keys). We delegate straight
// through — a deliberate, documented choice.
func (c *CachingRepo) List(ctx context.Context, p todo.ListParams) ([]*todo.Todo, error) {
	return c.next.List(ctx, p)
}

func (c *CachingRepo) invalidate(ctx context.Context, id string) {
	if err := c.rdb.Del(ctx, cacheKey(id)).Err(); err != nil {
		c.log.WarnContext(ctx, "cache invalidation failed", "id", id, "err", err)
	}
}
