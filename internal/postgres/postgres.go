// Package postgres is the plumbing under storage_backend "postgres": the
// connection pool, schema migrations, error and transaction helpers, and the
// janitor that deletes expired rows. The tables are declared in
// internal/ent/schema; the repositories live in internal/repo/*/postgres.
package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"butterfly.orx.me/core/store/sqldb"
	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/ent"
)

// pingTimeout bounds the startup reachability check.
const pingTimeout = 10 * time.Second

// Open returns a client over the butterfly database named by cfg.Store, with
// every migration applied. Butterfly only logs an unreachable database and
// leaves its pool unbounded, so Open checks the connection and sets the limits.
func Open(ctx context.Context, cfg config.PostgresConfig) (*ent.Client, *sql.DB, error) {
	name := cfg.EffectiveStore()
	db := sqldb.GetDB(name)
	if db == nil {
		return nil, nil, fmt.Errorf("postgres: no database configured under store.db.%s", name)
	}
	db.SetMaxOpenConns(cfg.EffectiveMaxOpenConns())
	db.SetMaxIdleConns(cfg.EffectiveMaxIdleConns())
	db.SetConnMaxLifetime(cfg.EffectiveConnMaxLifetime())

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		return nil, nil, fmt.Errorf("postgres: connect to store.db.%s: %w", name, err)
	}
	if err := Migrate(ctx, db); err != nil {
		return nil, nil, err
	}
	return NewClient(db), db, nil
}

// NewClient wraps db without touching its limits or schema.
func NewClient(db *sql.DB) *ent.Client {
	return ent.NewClient(ent.Driver(entsql.OpenDB(dialect.Postgres, db)))
}
