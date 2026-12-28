package postgres_test

import (
	"testing"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	"go.orx.me/apps/butter/internal/repo/planeprogress/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprogress/repotest"
	plane "go.orx.me/apps/butter/internal/runtime/plane"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) planeprogress.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

// Progress that stopped being updated ages out; the janitor is what deletes it.
func TestStaleProgressIsDeleted(t *testing.T) {
	ctx := t.Context()
	client, db := pgtest.New(t)
	store := postgres.New(client)
	e := &plane.Event{WorkspaceID: "ws-a", AppID: "app-1", InstallationID: "inst-1", AgentRunID: "run-1", ActivityID: "a-1"}
	for _, key := range []string{"fresh", "stale"} {
		if err := store.EmitProgress(ctx, e, plane.ProgressEvent{Key: key, Sequence: 1, State: plane.RunStateRunning}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`UPDATE plane_progress SET updated_at = now() - interval '31 days' WHERE key = 'stale'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pgplumbing.NewJanitor(db, postgres.CleanupTasks()...).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	rows, err := store.List(ctx, planeprogress.Query{WorkspaceID: "ws-a"})
	if err != nil || len(rows) != 1 || rows[0].Key != "fresh" {
		t.Fatalf("rows after the cleanup = %+v, %v; want only the fresh one", rows, err)
	}
}

// Two Pods reporting one run at once never step on each other: the record keeps
// the highest sequence it was shown.
func TestConcurrentReportsKeepTheHighestSequence(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	stores := []*postgres.Store{postgres.New(client), postgres.New(client)}
	e := &plane.Event{WorkspaceID: "ws-a", AppID: "app-1", InstallationID: "inst-1", AgentRunID: "run-1", ActivityID: "a-1"}

	done := make(chan error, 1)
	go func() {
		var firstErr error
		for seq := int64(1); seq <= 20; seq++ {
			if err := stores[0].EmitProgress(ctx, e, plane.ProgressEvent{Key: "k", Sequence: seq, State: plane.RunStateRunning}); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		done <- firstErr
	}()
	for seq := int64(1); seq <= 20; seq++ {
		if err := stores[1].EmitProgress(ctx, e, plane.ProgressEvent{Key: "k", Sequence: seq, State: plane.RunStateRunning}); err != nil {
			t.Fatalf("EmitProgress %d: %v", seq, err)
		}
	}
	if err := <-done; err != nil {
		t.Fatalf("concurrent EmitProgress: %v", err)
	}
	rows, err := stores[0].List(ctx, planeprogress.Query{WorkspaceID: "ws-a"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %d, %v; want one record", len(rows), err)
	}
	if rows[0].Sequence != 20 {
		t.Fatalf("sequence = %d, want 20", rows[0].Sequence)
	}
}
