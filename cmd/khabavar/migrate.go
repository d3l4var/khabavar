// migrate.go is the deployment entry point for the schema and the baseline seed.
//
// Why a subcommand rather than a separate tool: migrations and the seed are embedded in this
// binary (migrations/embed.go, seed/embed.go), so the image that runs the API is the image that
// knows the schema it expects. A separate migrate binary could drift from the code it prepares
// the database for — the exact failure the single-binary rule (ADR-DB-002) exists to prevent.
//
// It reads KH_DB_URL directly instead of the full config: a migration needs a database and
// nothing else, and requiring the token signing key here made the step fail in a fresh
// environment for a secret it never uses.
//
// The baseline creates roles, permissions, topics and categories, and deliberately creates NO
// staff accounts: a production install provisions them out-of-band. Both steps are idempotent,
// so `khabavar migrate` is safe to run on every deploy.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/khabavar/khabavar/internal/platform/db"
	"github.com/khabavar/khabavar/migrations"
	"github.com/khabavar/khabavar/seed"
)

// runMigrate applies every pending migration, then the baseline seed.
func runMigrate(logger *slog.Logger) error {
	dsn := os.Getenv("KH_DB_URL")
	if dsn == "" {
		return fmt.Errorf("KH_DB_URL is not set")
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, dsn, 4)
	if err != nil {
		return fmt.Errorf("open db: %w", err)
	}
	defer pool.Close()

	if err := migrations.ApplyAll(ctx, pool.Pool, logger); err != nil {
		return fmt.Errorf("apply migrations: %w", err)
	}
	baseline, err := seed.BaselineSQL()
	if err != nil {
		return fmt.Errorf("read baseline seed: %w", err)
	}
	if _, err := pool.Pool.Exec(ctx, baseline); err != nil {
		return fmt.Errorf("apply baseline seed: %w", err)
	}
	return nil
}
