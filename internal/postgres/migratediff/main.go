// Command migratediff writes the goose migration that takes the existing
// migrations to the current ent schema. Run it through
// `make migration NAME=add_things`.
//
// BUTTER_DEV_PG_URI must name an empty scratch database: the existing
// migrations are replayed there to compute the difference.
package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"regexp"

	"ariga.io/atlas/sql/sqltool"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/sql/schema"
	"github.com/jackc/pgx/v5/stdlib"

	"go.orx.me/apps/butter/internal/ent/migrate"
)

const dir = "internal/postgres/migrations"

var validName = regexp.MustCompile(`^[a-z0-9_]+$`)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "migratediff:", err)
		os.Exit(1)
	}
}

func run() error {
	uri := os.Getenv("BUTTER_DEV_PG_URI")
	if uri == "" {
		return fmt.Errorf("BUTTER_DEV_PG_URI is required")
	}
	if len(os.Args) != 2 || !validName.MatchString(os.Args[1]) {
		return fmt.Errorf("usage: migratediff <name>, using only a-z, 0-9 and _")
	}
	// Atlas opens postgres:// URLs with a driver of that name.
	sql.Register("postgres", stdlib.GetDefaultDriver())

	migrations, err := sqltool.NewGooseDir(dir)
	if err != nil {
		return err
	}
	return migrate.NamedDiff(context.Background(), uri, os.Args[1],
		schema.WithDir(migrations),
		schema.WithMigrationMode(schema.ModeReplay),
		schema.WithDialect(dialect.Postgres),
		schema.WithFormatter(sqltool.GooseFormatter),
		schema.WithDropColumn(true),
		schema.WithDropIndex(true),
	)
}
