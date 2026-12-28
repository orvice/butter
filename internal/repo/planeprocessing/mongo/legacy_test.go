package mongo

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"

	"go.orx.me/apps/butter/internal/mongotest"
	planeprocessing "go.orx.me/apps/butter/internal/repo/planeprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestProjectionReadsAndUpgradesLegacyStatusOverlay(t *testing.T) {
	store := New(mongotest.New(t))
	record := &agentsv1.PlaneProcessingRecord{Id: "legacy", WorkspaceId: "ws", AppId: "app", InstallationId: "inst", RunId: "run", ActivityId: "a",
		Status: agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_RECEIVED}
	d, err := encode(record)
	if err != nil {
		t.Fatal(err)
	}
	d.Key = planeprocessing.LegacyKey(record)
	status := agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED
	d.Status, d.Failure, d.UpdatedAt = &status, "legacy failure", time.Now()
	if _, err := store.col.InsertOne(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	got, err := store.Get(t.Context(), "ws", "legacy")
	if err != nil || got.GetStatus() != status || got.GetFailureReason() != "legacy failure" || got.GetUpdatedAt() == nil {
		t.Fatalf("legacy overlay=%v err=%v", got, err)
	}
	record.Status = agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_QUEUED
	if err := store.Project(t.Context(), record); err != nil {
		t.Fatal(err)
	}
	var upgraded doc
	if err := store.col.FindOne(t.Context(), bson.M{"_id": "legacy"}).Decode(&upgraded); err != nil {
		t.Fatal(err)
	}
	if upgraded.Key != planeprocessing.BusinessKey(record) || upgraded.ProjectionRevision != 1 {
		t.Fatalf("legacy record not upgraded in place: %+v", upgraded)
	}
	got, _ = decode(upgraded)
	if got.GetStatus() != status || got.GetFailureReason() != "legacy failure" {
		t.Fatalf("late queue projection rewrote a terminal legacy record: %v", got)
	}
}
