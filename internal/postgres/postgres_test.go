package postgres_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
)

func TestMigrateConcurrently(t *testing.T) {
	db := pgtest.NewDB(t)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := postgres.Migrate(context.Background(), db); err != nil {
				t.Errorf("Migrate: %v", err)
			}
		})
	}
	wg.Wait()
	var dup int
	if err := db.QueryRow(`SELECT count(*) - count(DISTINCT version_id) FROM goose_db_version`).Scan(&dup); err != nil {
		t.Fatal(err)
	}
	if dup != 0 {
		t.Fatalf("%d migrations were applied twice", dup)
	}
}

// A schema change without `make migration` would otherwise show up only as a
// failing query.
func TestMigrationsMatchSchema(t *testing.T) {
	client, _ := pgtest.New(t)
	var pending bytes.Buffer
	if err := client.Schema.WriteTo(context.Background(), &pending); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(pending.String(), "\n") {
		if line = strings.TrimSpace(line); line != "" && line != "BEGIN;" && line != "COMMIT;" {
			t.Fatalf("internal/ent/schema differs from the migrations; run `make migration NAME=...`:\n%s", &pending)
		}
	}
}

func createHost(ctx context.Context, c *ent.GitHostClient, id string) error {
	return c.Create().SetID(id).SetName(id).SetSpec([]byte(`{}`)).Exec(ctx)
}

func TestUniqueViolation(t *testing.T) {
	ctx := context.Background()
	client, _ := pgtest.New(t)
	if err := createHost(ctx, client.GitHost, "a"); err != nil {
		t.Fatal(err)
	}
	constraint, ok := postgres.UniqueViolation(createHost(ctx, client.GitHost, "a"))
	if !ok || constraint != "git_hosts_pkey" {
		t.Fatalf("UniqueViolation = %q, %v", constraint, ok)
	}
	if _, ok := postgres.UniqueViolation(sql.ErrNoRows); ok {
		t.Fatal("ErrNoRows reported as a unique violation")
	}
}

func TestWithTx(t *testing.T) {
	ctx := context.Background()
	client, _ := pgtest.New(t)
	boom := errors.New("boom")

	err := postgres.WithTx(ctx, client, func(tx *ent.Tx) error {
		if err := createHost(ctx, tx.GitHost, "failed"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	func() {
		defer func() { _ = recover() }()
		_ = postgres.WithTx(ctx, client, func(tx *ent.Tx) error {
			if err := createHost(ctx, tx.GitHost, "panicked"); err != nil {
				return err
			}
			panic("boom")
		})
	}()
	if err := postgres.WithTx(ctx, client, func(tx *ent.Tx) error {
		return createHost(ctx, tx.GitHost, "kept")
	}); err != nil {
		t.Fatal(err)
	}

	ids, err := client.GitHost.Query().IDs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "kept" {
		t.Fatalf("ids = %v, want [kept]", ids)
	}
}

func TestJanitor(t *testing.T) {
	ctx := context.Background()
	db := pgtest.NewDB(t)
	mustExec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`CREATE TABLE things (id int, expires_at timestamptz)`)
	// More expired rows than one batch holds, plus one live and one unbounded.
	mustExec(`INSERT INTO things SELECT g, now() - interval '1 hour' FROM generate_series(1, 2500) g`)
	mustExec(`INSERT INTO things VALUES (9001, now() + interval '1 hour'), (9002, NULL)`)

	boom := errors.New("boom")
	entered, release := make(chan struct{}), make(chan struct{})
	first := postgres.NewJanitor(db,
		postgres.CleanupTask{Name: "broken", Run: func(context.Context, *sql.Conn) (int64, error) {
			close(entered)
			<-release
			return 0, boom
		}},
		postgres.DeleteWhere("things", "things", "expires_at <= now()"),
	)
	second := postgres.NewJanitor(db)

	type result struct {
		ran bool
		err error
	}
	done := make(chan result, 1)
	go func() {
		ran, err := first.RunOnce(ctx)
		done <- result{ran, err}
	}()
	<-entered
	if ran, err := second.RunOnce(ctx); ran || err != nil {
		t.Errorf("RunOnce during another pass = %v, %v; want false, nil", ran, err)
	}
	close(release)
	if got := <-done; !got.ran || !errors.Is(got.err, boom) {
		t.Fatalf("RunOnce = %v, %v; want true, boom", got.ran, got.err)
	}

	var left int
	if err := db.QueryRow(`SELECT count(*) FROM things`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 2 {
		t.Fatalf("%d rows left, want 2", left)
	}
	if ran, err := second.RunOnce(ctx); !ran || err != nil {
		t.Fatalf("RunOnce after the pass ended = %v, %v; want true, nil", ran, err)
	}
}
