// Package planedelivery_test runs one suite on every store of Plane deliveries.
package planedelivery_test

import (
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/planedelivery/mongo"
	deliverypostgres "go.orx.me/apps/butter/internal/repo/planedelivery/postgres"
	"go.orx.me/apps/butter/internal/repo/planedelivery/repotest"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

func TestConformance(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		repotest.Run(t, func(*testing.T) plane.DeliveryStore { return plane.NewMemoryDeliveryStore() })
	})
	t.Run("mongo", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) plane.DeliveryStore {
			store := mongo.New(mongotest.New(t))
			if err := store.EnsureIndexes(t.Context()); err != nil {
				t.Fatalf("EnsureIndexes: %v", err)
			}
			return store
		})
	})
	t.Run("postgres", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) plane.DeliveryStore {
			client, _ := pgtest.New(t)
			return deliverypostgres.New(client)
		})
	})
}

func TestPostgresRetentionKeepsUnfinishedDeliveries(t *testing.T) {
	client, db := pgtest.New(t)
	store := deliverypostgres.New(client)
	statuses := []plane.DeliveryStatus{plane.DeliveryPending, plane.DeliveryRetryable, plane.DeliveryDelivered, plane.DeliveryPermanentFailure, plane.DeliveryUnknown}
	for _, status := range statuses {
		for _, age := range []string{"old", "new"} {
			if err := store.Create(t.Context(), &plane.DeliveryAttempt{Key: age + " " + string(status), Status: status}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE plane_deliveries SET updated_at = now() - interval '91 days' WHERE id LIKE 'old %'`); err != nil {
		t.Fatal(err)
	}
	if len(deliverypostgres.CleanupTasks(0)) != 0 {
		t.Error("zero retention must keep everything")
	}
	if ran, err := postgres.NewJanitor(db, deliverypostgres.CleanupTasks(90*24*time.Hour)...).RunOnce(t.Context()); err != nil || !ran {
		t.Fatalf("RunOnce = %v, %v", ran, err)
	}
	left := map[string]bool{}
	rows, err := store.ListByWorkspace(t.Context(), "", 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		left[r.Key] = true
	}
	for _, status := range statuses {
		unfinished := status == plane.DeliveryPending || status == plane.DeliveryRetryable
		if !left["new "+string(status)] || left["old "+string(status)] != unfinished {
			t.Errorf("%s: the new one is left = %v, the old one = %v", status, left["new "+string(status)], left["old "+string(status)])
		}
	}
}
