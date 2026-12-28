package planeprogress_test

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	memory "go.orx.me/apps/butter/internal/repo/planeprogress/memory"
	mongo "go.orx.me/apps/butter/internal/repo/planeprogress/mongo"
	progresspostgres "go.orx.me/apps/butter/internal/repo/planeprogress/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprogress/repotest"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

func TestConformance(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		repotest.Run(t, func(*testing.T) planeprogress.Repository { return memory.New() })
	})
	t.Run("mongo", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) planeprogress.Repository {
			store := mongo.New(mongotest.New(t))
			if err := store.EnsureIndexes(t.Context()); err != nil {
				t.Fatalf("EnsureIndexes: %v", err)
			}
			return store
		})
	})
	t.Run("postgres", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) planeprogress.Repository {
			client, _ := pgtest.New(t)
			return progresspostgres.New(client)
		})
	})
}

// Rows from before the unique index must neither keep it from being created nor
// win over a later one.
func TestMongoDeletesOldDuplicates(t *testing.T) {
	db := mongotest.New(t)
	now := time.Now().UTC()
	for _, row := range []bson.M{
		{"key": "k", "workspace_id": "ws", "sequence": 2, "state": "running", "updated_at": now},
		{"key": "k", "workspace_id": "ws", "sequence": 3, "state": "succeeded", "updated_at": now},
		{"key": "k", "workspace_id": "ws", "sequence": 1, "state": "failed", "updated_at": now.Add(time.Hour)},
		{"key": "k", "workspace_id": "ws-2", "sequence": 1, "state": "running", "updated_at": now},
	} {
		if _, err := db.Collection("plane_progress").InsertOne(t.Context(), row); err != nil {
			t.Fatal(err)
		}
	}
	store := mongo.New(db)
	for range 2 {
		if err := store.EnsureIndexes(t.Context()); err != nil {
			t.Fatalf("EnsureIndexes: %v", err)
		}
	}
	for ws, state := range map[string]string{"ws": "succeeded", "ws-2": "running"} {
		if rows, err := store.List(t.Context(), planeprogress.Query{WorkspaceID: ws}); err != nil || len(rows) != 1 || rows[0].State != state {
			t.Errorf("List %s = %+v, %v, want only the one that %s", ws, rows, err, state)
		}
	}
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
