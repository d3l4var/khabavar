package migrations

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

// applyLockID serialises concurrent ApplyAll calls. Integration tests in different
// packages share one database and each applies the full migration set; without the
// lock two of them can race on the global objects (roles in 000010) and fail with
// "role already exists".
const applyLockID int64 = 0x6b68616261766172 // "khabavar"

// ApplyAll runs every pending up migration in order against the pool, recording each one in
// schema_migrations so a re-run skips what is already applied.
//
// Why the ledger: this comment used to claim every migration was written IF NOT EXISTS, so a
// re-run was safe. That was false — fifteen bare CREATE TRIGGER statements made the second run
// fail on the first file (SQLSTATE 42710), which is how `khabavar migrate` was caught: the
// deploy step that runs it would have worked exactly once per database. The triggers are now
// idempotent too, so the first run against a database that predates the ledger still succeeds
// and then records itself.
//
// Migrations run on a single connection under a session advisory lock, so the whole
// set executes in one session (search_path and temp state stay consistent) and
// concurrent test packages queue instead of colliding.
func ApplyAll(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) error {
	if log == nil {
		log = slog.Default()
	}
	ms, err := UpMigrations()
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire conn: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", applyLockID); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", applyLockID)
	}()

	if _, err := conn.Exec(ctx, ledgerDDL); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	for _, m := range ms {
		var applied bool
		if err := conn.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE seq = $1)`, m.Seq).Scan(&applied); err != nil {
			return fmt.Errorf("check %s: %w", m.Seq, err)
		}
		if applied {
			continue
		}
		if _, err := conn.Exec(ctx, m.SQL); err != nil {
			return fmt.Errorf("apply %s_%s: %w", m.Seq, m.Name, err)
		}
		if _, err := conn.Exec(ctx,
			`INSERT INTO schema_migrations (seq, name) VALUES ($1,$2) ON CONFLICT (seq) DO NOTHING`,
			m.Seq, m.Name); err != nil {
			return fmt.Errorf("record %s_%s: %w", m.Seq, m.Name, err)
		}
		log.Info("migrations: applied", "seq", m.Seq, "name", m.Name)
	}
	return nil
}

// ledgerDDL is the applied-state table. It lives in the same schema as the objects it
// describes, so testpg's per-test schema isolation keeps working unchanged.
const ledgerDDL = `
CREATE TABLE IF NOT EXISTS schema_migrations (
    seq        TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
)`
