// Package pgtest gives tests a migrated PostgreSQL schema of their own.
package pgtest

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/postgres"
)

// EnvURI names the server tests run against, as a postgres:// URL.
const EnvURI = "BUTTER_TEST_PG_URI"

// NewDB returns a pool whose connections use a fresh, empty schema, dropped
// when the test ends. Without BUTTER_TEST_PG_URI the test is skipped, so the
// default test run needs no infrastructure.
func NewDB(t *testing.T) *sql.DB {
	t.Helper()
	uri := os.Getenv(EnvURI)
	if uri == "" {
		t.Skip(EnvURI + " not set; skipping postgres integration test")
	}
	admin := open(t, uri)
	schema := "butter_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(context.Background(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.ExecContext(context.Background(), fmt.Sprintf("DROP SCHEMA %s CASCADE", schema)); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})
	return OpenSchema(t, schema)
}

// OpenSchema returns a pool whose connections use a schema that exists, such as
// one that another process made with NewDB.
func OpenSchema(t *testing.T, schema string) *sql.DB {
	t.Helper()
	parsed, err := url.Parse(os.Getenv(EnvURI))
	if err != nil {
		t.Fatalf("%s is not a URL: %v", EnvURI, err)
	}
	q := parsed.Query()
	q.Set("search_path", schema)
	parsed.RawQuery = q.Encode()
	return open(t, parsed.String())
}

// New returns a client over a fresh schema with every migration applied.
func New(t *testing.T) (*ent.Client, *sql.DB) {
	t.Helper()
	db := NewDB(t)
	if err := postgres.Migrate(context.Background(), db); err != nil {
		t.Fatalf("migrate test schema: %v", err)
	}
	return postgres.NewClient(db), db
}

func open(t *testing.T, uri string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", uri)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}
