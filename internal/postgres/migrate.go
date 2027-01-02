package postgres

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrate applies the pending migrations. Pods starting together take turns:
// goose runs under a session advisory lock, and a Pod waits up to five minutes
// for the one migrating.
func Migrate(ctx context.Context, db *sql.DB) error {
	files, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		return fmt.Errorf("postgres: open migrations: %w", err)
	}
	// The lock is per schema, so tests that migrate their own schemas side by
	// side do not wait for each other.
	var lockID int64
	if err := db.QueryRowContext(ctx,
		`SELECT hashtextextended('butter:migrate:' || current_schema(), 0)`).Scan(&lockID); err != nil {
		return fmt.Errorf("postgres: derive migration lock: %w", err)
	}
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockID(lockID), lock.WithLockTimeout(1, 300))
	if err != nil {
		return fmt.Errorf("postgres: migration lock: %w", err)
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files,
		goose.WithGoMigrations(gitContentMigration),
		goose.WithSessionLocker(locker), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return fmt.Errorf("postgres: load migrations: %w", err)
	}
	// The provider is not closed: Close would close db, which the caller owns.
	if _, err := provider.Up(ctx); err != nil {
		return fmt.Errorf("postgres: migrate: %w", err)
	}
	return nil
}
