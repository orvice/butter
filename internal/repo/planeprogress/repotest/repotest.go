// Package repotest is a conformance suite for planeprogress.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/repo/planeprogress"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

// Run executes the conformance suite; factory returns a fresh, empty repository.
func Run(t *testing.T, factory func(t *testing.T) planeprogress.Repository) {
	event := &plane.Event{WorkspaceID: "ws", AppID: "app", InstallationID: "inst", AgentRunID: "run", ActivityID: "act"}
	emit := func(t *testing.T, r planeprogress.Repository, e *plane.Event, p plane.ProgressEvent) {
		t.Helper()
		if err := r.EmitProgress(t.Context(), e, p); err != nil {
			t.Fatalf("EmitProgress %+v: %v", p, err)
		}
	}
	list := func(t *testing.T, r planeprogress.Repository, q planeprogress.Query) []planeprogress.Record {
		t.Helper()
		rows, err := r.List(t.Context(), q)
		if err != nil {
			t.Fatalf("List %+v: %v", q, err)
		}
		return rows
	}

	t.Run("OnlyLaterEventsCount", func(t *testing.T) {
		r := factory(t)
		before := time.Now().Add(-time.Second)
		emit(t, r, event, plane.ProgressEvent{Key: "k", Sequence: 2, State: plane.RunStateRunning, WorkflowID: "wf", DeliveryID: "d", Error: "出错"})
		emit(t, r, event, plane.ProgressEvent{Key: "k", Sequence: 1, State: plane.RunStateFailed})
		emit(t, r, event, plane.ProgressEvent{Key: "k", Sequence: 2, State: plane.RunStateFailed})
		want := planeprogress.Record{
			Key: "k", WorkspaceID: "ws", AppID: "app", InstallationID: "inst", RunID: "run", ActivityID: "act",
			WorkflowID: "wf", DeliveryID: "d", State: "running", Error: "出错", Sequence: 2,
		}
		check := func() {
			t.Helper()
			rows := list(t, r, planeprogress.Query{WorkspaceID: "ws"})
			if len(rows) != 1 {
				t.Fatalf("List = %+v, want one record", rows)
			}
			if at := rows[0].UpdatedAt; at.Before(before) || at.After(time.Now().Add(time.Second)) {
				t.Errorf("UpdatedAt = %v", at)
			}
			rows[0].UpdatedAt = time.Time{}
			if rows[0] != want {
				t.Errorf("List = %+v, want %+v", rows[0], want)
			}
		}
		check()
		emit(t, r, event, plane.ProgressEvent{Key: "k", Sequence: 3, State: plane.RunStateSucceeded, WorkflowID: "wf-2"})
		want.WorkflowID, want.DeliveryID, want.State, want.Error, want.Sequence = "wf-2", "", "succeeded", "", 3
		check()
		if err := r.EmitProgress(t.Context(), nil, plane.ProgressEvent{Key: "k"}); !errors.Is(err, planeprogress.ErrNoEvent) {
			t.Errorf("EmitProgress without an event: %v, want ErrNoEvent", err)
		}
	})

	t.Run("TheLatestOfManyAtOnceStays", func(t *testing.T) {
		r := factory(t)
		var wg sync.WaitGroup
		for seq := range int64(12) {
			wg.Go(func() {
				if err := r.EmitProgress(t.Context(), event, plane.ProgressEvent{Key: "k", Sequence: seq + 1}); err != nil {
					t.Errorf("EmitProgress: %v", err)
				}
			})
		}
		wg.Wait()
		if rows := list(t, r, planeprogress.Query{WorkspaceID: "ws"}); len(rows) != 1 || rows[0].Sequence != 12 {
			t.Errorf("List = %+v, want only sequence 12", rows)
		}
	})

	t.Run("ListFiltersAndSorts", func(t *testing.T) {
		r := factory(t)
		for _, e := range []struct{ key, ws, app, inst, run, act string }{
			{"1", "ws", "app", "inst", "run", "act"},
			{"2", "ws", "app-2", "inst", "run", "act"},
			{"3", "ws", "app", "inst-2", "run", "act"},
			{"4", "ws", "app", "inst", "run-2", "act"},
			{"5", "ws", "app", "inst", "run", "act-2"},
			{"1", "ws-2", "app", "inst", "run", "act"},
		} {
			emit(t, r, &plane.Event{WorkspaceID: e.ws, AppID: e.app, InstallationID: e.inst, AgentRunID: e.run, ActivityID: e.act}, plane.ProgressEvent{Key: e.key, Sequence: 1})
			time.Sleep(2 * time.Millisecond) // a time of its own
		}
		for name, tc := range map[string]struct {
			query planeprogress.Query
			want  []string
		}{
			"workspace":         {planeprogress.Query{WorkspaceID: "ws"}, []string{"5", "4", "3", "2", "1"}},
			"another workspace": {planeprogress.Query{WorkspaceID: "ws-2"}, []string{"1"}},
			"no workspace":      {planeprogress.Query{}, []string{}},
			"app":               {planeprogress.Query{WorkspaceID: "ws", AppID: "app-2"}, []string{"2"}},
			"installation":      {planeprogress.Query{WorkspaceID: "ws", InstallationID: "inst-2"}, []string{"3"}},
			"run":               {planeprogress.Query{WorkspaceID: "ws", RunID: "run-2"}, []string{"4"}},
			"activity":          {planeprogress.Query{WorkspaceID: "ws", ActivityID: "act-2"}, []string{"5"}},
			"limit":             {planeprogress.Query{WorkspaceID: "ws", AppID: "app", Limit: 2}, []string{"5", "4"}},
		} {
			keys := []string{}
			for _, row := range list(t, r, tc.query) {
				keys = append(keys, row.Key)
			}
			if !slices.Equal(keys, tc.want) {
				t.Errorf("%s: List = %q, want %q", name, keys, tc.want)
			}
		}
	})
}
