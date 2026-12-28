package postgres_test

import (
	"errors"
	"testing"
	"time"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/planediagnostic/postgres"
	"go.orx.me/apps/butter/internal/repo/planediagnostic/repotest"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

func TestPostgresStoreConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) plane.DiagnosticStore {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

func TestExpiredDiagnosticsAreHiddenThenDeleted(t *testing.T) {
	ctx := t.Context()
	client, db := pgtest.New(t)
	s := postgres.New(client)
	for key, expires := range map[string]time.Time{"expired": time.Now().Add(-time.Second), "valid": time.Now().Add(time.Hour), "kept": {}} {
		if err := s.Put(ctx, &plane.DiagnosticRecord{Key: key, WorkspaceID: "ws", ExpiresAt: expires}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Get(ctx, "ws", "expired"); !errors.Is(err, plane.ErrDiagnosticNotFound) {
		t.Errorf("Get of an expired record: err = %v", err)
	}
	if got, err := s.List(ctx, "ws", ""); err != nil || len(got) != 2 {
		t.Errorf("List = %d records, %v, want 2", len(got), err)
	}
	if _, err := pgplumbing.NewJanitor(db, postgres.CleanupTasks()...).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := db.QueryRow("SELECT count(*) FROM plane_diagnostics").Scan(&left); err != nil || left != 2 {
		t.Errorf("%d rows after the cleanup, %v, want 2", left, err)
	}
}
