//go:build integration

package postgres

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/muhammadjamil/oms/migrations"
)

func testDSN() string {
	if v := os.Getenv("TEST_DATABASE_URL"); v != "" {
		return v
	}
	return "postgres://copilot:copilot@localhost:5433/oms?sslmode=disable"
}

// TestMigrateConcurrent is the M2 acceptance test: several migrators racing on
// one database must all succeed (the advisory lock serializes them) and each
// migration must be recorded exactly once (the version table makes it
// idempotent). This proves rolling deploys / multi-replica startup are safe.
func TestMigrateConcurrent(t *testing.T) {
	ctx := context.Background()
	pool, err := Connect(ctx, testDSN(), PoolConfig{})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()

	const racers = 4
	var wg sync.WaitGroup
	errs := make([]error, racers)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = Migrate(ctx, pool, migrations.FS)
		}(i)
	}
	wg.Wait()

	for i, e := range errs {
		if e != nil {
			t.Errorf("concurrent migrator %d failed: %v", i, e)
		}
	}

	files, err := sortedSQLFiles(migrations.FS)
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("count schema_migrations: %v", err)
	}
	if n != len(files) {
		t.Errorf("schema_migrations has %d rows, want %d (each migration recorded exactly once)", n, len(files))
	}
}
