package planeprocessing_test

import (
	"slices"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/planeprocessing"
	"go.orx.me/apps/butter/internal/repo/planeprocessing/memory"
	"go.orx.me/apps/butter/internal/repo/planeprocessing/mongo"
	processingpostgres "go.orx.me/apps/butter/internal/repo/planeprocessing/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprocessing/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestConformance(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		repotest.Run(t, func(*testing.T) planeprocessing.RuntimeRepository { return memory.New() })
	})
	t.Run("mongo", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) planeprocessing.RuntimeRepository {
			store := mongo.New(mongotest.New(t))
			if err := store.EnsureIndexes(t.Context()); err != nil {
				t.Fatalf("EnsureIndexes: %v", err)
			}
			return store
		})
	})
	t.Run("postgres", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) planeprocessing.RuntimeRepository {
			client, _ := pgtest.New(t)
			return processingpostgres.New(client)
		})
	})
}

func TestPostgresRetention(t *testing.T) {
	client, db := pgtest.New(t)
	store := processingpostgres.New(client)
	var want []string
	for number := range agentsv1.PlaneProcessingStatus_name {
		status := agentsv1.PlaneProcessingStatus(number)
		for _, age := range []string{"old", "new"} {
			id := age + " " + status.String()
			if _, err := store.Create(t.Context(), &agentsv1.PlaneProcessingRecord{Id: id, ActivityId: id, Status: status}); err != nil {
				t.Fatal(err)
			}
			if age == "new" || !planeprocessing.Terminal(status) {
				want = append(want, id)
			}
		}
	}
	claim := func(run string, expiry time.Time) planeprocessing.Claim {
		t.Helper()
		c, err := store.Claim(t.Context(), "ws", "app", "inst", run, "owner", expiry)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	claim("old held", time.Now().Add(time.Hour))
	claim("old lapsed", time.Now().Add(-time.Hour))
	claim("new lapsed", time.Now().Add(-time.Hour))
	if _, err := db.ExecContext(t.Context(), `UPDATE plane_processing_records SET updated_at = now() - interval '91 days' WHERE id LIKE 'old %'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE plane_run_claims SET updated_at = now() - interval '91 days' WHERE id LIKE '%:old %'`); err != nil {
		t.Fatal(err)
	}
	if len(processingpostgres.CleanupTasks(0)) != 0 {
		t.Error("zero retention must keep everything")
	}
	if ran, err := postgres.NewJanitor(db, processingpostgres.CleanupTasks(90*24*time.Hour)...).RunOnce(t.Context()); err != nil || !ran {
		t.Fatalf("RunOnce = %v, %v", ran, err)
	}
	rows, err := store.List(t.Context(), planeprocessing.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var left []string
	for _, row := range rows {
		left = append(left, row.GetId())
	}
	slices.Sort(left)
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("left are %q, want %q", left, want)
	}
	// A claim that was deleted starts over; one that was kept goes on.
	if c := claim("old lapsed", time.Now()); c.Fence != 1 {
		t.Errorf("the old lapsed claim was kept, at fence %d", c.Fence)
	}
	if c := claim("new lapsed", time.Now()); c.Fence != 2 {
		t.Errorf("the new lapsed claim was deleted: fence %d", c.Fence)
	}
	if _, err := store.Claim(t.Context(), "ws", "app", "inst", "old held", "other", time.Now().Add(time.Hour)); err == nil {
		t.Error("the claim somebody holds was deleted")
	}
}
