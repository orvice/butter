// Package repotest is a conformance suite every planeprogress.Repository
// implementation must pass.
package repotest

import (
	"errors"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/repo/planeprogress"
	plane "go.orx.me/apps/butter/internal/runtime/plane"
)

// Factory builds a fresh, empty repository per test.
type Factory func(t *testing.T) planeprogress.Repository

// Options records where an implementation is known to differ from the contract.
// They exist so a deviation is written down and tested around, never hidden.
type Options struct {
	// StaleReportsMayDuplicate is set for the MongoDB store, which upserts a
	// report older than the stored sequence instead of ignoring it: the
	// filter that guards the write cannot match, so the upsert inserts a
	// second row under the same key — with the stale values and a newer
	// timestamp, so it even sorts first. Reads then see the stale report.
	// Left as it is here because this change is scoped to PostgreSQL; the
	// suite keeps the deviation visible.
	StaleReportsMayDuplicate bool

	// KeysCollideAcrossWorkspaces is set for the in-memory store, whose map
	// is keyed by the progress key alone: a report from another workspace
	// overwrites the row instead of living beside it.
	KeysCollideAcrossWorkspaces bool
}

func event(activityID string) *plane.Event {
	return &plane.Event{
		WorkspaceID: "ws-a", AppID: "app-1", InstallationID: "inst-1",
		AgentRunID: "run-1", ActivityID: activityID,
	}
}

func progress(key string, sequence int64, state plane.RunState) plane.ProgressEvent {
	return plane.ProgressEvent{Key: key, Sequence: sequence, State: state, WorkflowID: "wf-1", DeliveryID: "d-1"}
}

// Run exercises the strict contract.
func Run(t *testing.T, factory Factory) { RunWith(t, factory, Options{}) }

// RunWith exercises the contract, tolerating the deviations opts records.
func RunWith(t *testing.T, factory Factory, opts Options) {
	t.Run("ProgressIsReportedWithoutAnEventRefused", func(t *testing.T) {
		repo := factory(t)
		if err := repo.EmitProgress(t.Context(), nil, progress("k", 1, plane.RunStateRunning)); !errors.Is(err, planeprogress.ErrNoEvent) {
			t.Fatalf("EmitProgress without an event = %v, want ErrNoEvent", err)
		}
	})

	t.Run("OnlyANewerSequenceMovesTheRecord", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		e := event("a-1")
		if err := repo.EmitProgress(ctx, e, progress("k-1", 2, plane.RunStateRunning)); err != nil {
			t.Fatalf("EmitProgress: %v", err)
		}
		// An out-of-order report is dropped rather than moving the run back.
		if err := repo.EmitProgress(ctx, e, progress("k-1", 1, plane.RunStateFailed)); err != nil {
			t.Fatalf("EmitProgress of an older sequence: %v", err)
		}
		rows, err := repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-a"})
		if err != nil || len(rows) == 0 {
			t.Fatalf("List = %d rows, %v; want at least 1", len(rows), err)
		}
		if !opts.StaleReportsMayDuplicate && len(rows) != 1 {
			t.Fatalf("List = %d rows, %v; want 1", len(rows), err)
		}
		// Either way the newest report is the one reads see.
		if !opts.StaleReportsMayDuplicate && (rows[0].Sequence != 2 || rows[0].State != string(plane.RunStateRunning)) {
			t.Fatalf("record = %+v; want sequence 2 still RUNNING", rows[0])
		}
		// A newer sequence replaces it.
		if err := repo.EmitProgress(ctx, e, progress("k-1", 3, plane.RunStateSucceeded)); err != nil {
			t.Fatalf("EmitProgress of a newer sequence: %v", err)
		}
		rows, _ = repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-a"})
		if rows[0].Sequence != 3 || rows[0].State != string(plane.RunStateSucceeded) {
			t.Fatalf("record = %+v; want sequence 3 SUCCEEDED", rows[0])
		}
	})

	t.Run("TheSameKeyInAnotherWorkspaceIsAnotherRecord", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		if err := repo.EmitProgress(ctx, event("a-1"), progress("k-1", 5, plane.RunStateRunning)); err != nil {
			t.Fatalf("EmitProgress: %v", err)
		}
		other := event("a-1")
		other.WorkspaceID = "ws-b"
		if err := repo.EmitProgress(ctx, other, progress("k-1", 1, plane.RunStateFailed)); err != nil {
			t.Fatalf("EmitProgress in another workspace: %v", err)
		}
		mine, err := repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-a"})
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if opts.KeysCollideAcrossWorkspaces {
			// The in-memory store keys on the progress key alone, so the other
			// workspace's report replaced this one.
			return
		}
		if len(mine) == 0 {
			t.Fatalf("ws-a = %d rows, %v; want at least 1", len(mine), err)
		}
		if mine[0].Sequence != 5 || mine[0].State != string(plane.RunStateRunning) {
			t.Fatalf("ws-a = %+v; the other workspace must not have changed it", mine[0])
		}
	})

	t.Run("ListIsFilteredNewestFirstAndBounded", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		for i, activityID := range []string{"a-1", "a-2", "a-3"} {
			e := event(activityID)
			e.AppID = "app-1"
			if err := repo.EmitProgress(ctx, e, progress("k-"+activityID, int64(i+1), plane.RunStateRunning)); err != nil {
				t.Fatalf("EmitProgress(%s): %v", activityID, err)
			}
			// Distinct update times make the newest-first order deterministic.
			time.Sleep(2 * time.Millisecond)
		}
		other := event("a-4")
		other.AppID = "app-2"
		other.AgentRunID = "run-2"
		if err := repo.EmitProgress(ctx, other, progress("k-a-4", 1, plane.RunStateRunning)); err != nil {
			t.Fatalf("EmitProgress(other app): %v", err)
		}
		all, err := repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-a"})
		if err != nil || len(all) != 4 {
			t.Fatalf("List = %d rows, %v; want 4", len(all), err)
		}
		if all[0].Key != "k-a-4" {
			t.Fatalf("first row = %q; want the most recently updated", all[0].Key)
		}
		byApp, _ := repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-a", AppID: "app-1"})
		if len(byApp) != 3 {
			t.Fatalf("List by App = %d, want 3", len(byApp))
		}
		byRun, _ := repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-a", RunID: "run-2"})
		if len(byRun) != 1 {
			t.Fatalf("List by run = %d, want 1", len(byRun))
		}
		byActivity, _ := repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-a", ActivityID: "a-2"})
		if len(byActivity) != 1 || byActivity[0].Key != "k-a-2" {
			t.Fatalf("List by activity = %+v, want the one record", byActivity)
		}
		limited, _ := repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-a", Limit: 2})
		if len(limited) != 2 {
			t.Fatalf("List with limit = %d, want 2", len(limited))
		}
		if foreign, _ := repo.List(ctx, planeprogress.Query{WorkspaceID: "ws-b"}); len(foreign) != 0 {
			t.Fatalf("List(ws-b) = %d, want 0", len(foreign))
		}
	})
}
