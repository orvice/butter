package planeprogress_test

import (
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	memory "go.orx.me/apps/butter/internal/repo/planeprogress/memory"
	progresspostgres "go.orx.me/apps/butter/internal/repo/planeprogress/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprogress/repotest"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

func TestConformance(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		repotest.Run(t, func(*testing.T) planeprogress.Repository { return memory.New() })
	})
	t.Run("postgres", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) planeprogress.Repository {
			client, _ := pgtest.New(t)
			return progresspostgres.New(client)
		})
	})
}

func TestPostgresRetention(t *testing.T) {
	client, db := pgtest.New(t)
	store := progresspostgres.New(client)
	for _, key := range []string{"old", "new"} {
		if err := store.EmitProgress(t.Context(), &plane.Event{WorkspaceID: "ws"}, plane.ProgressEvent{Key: key, Sequence: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE plane_progress SET updated_at = now() - interval '91 days' WHERE key = 'old'`); err != nil {
		t.Fatal(err)
	}
	if len(progresspostgres.CleanupTasks(0)) != 0 {
		t.Error("zero retention must keep everything")
	}
	if ran, err := postgres.NewJanitor(db, progresspostgres.CleanupTasks(90*24*time.Hour)...).RunOnce(t.Context()); err != nil || !ran {
		t.Fatalf("RunOnce = %v, %v", ran, err)
	}
	if rows, err := store.List(t.Context(), planeprogress.Query{WorkspaceID: "ws"}); err != nil || len(rows) != 1 || rows[0].Key != "new" {
		t.Errorf("List = %+v, %v, want only the new one", rows, err)
	}
}
