// Package repotest is a conformance suite for plane.DiagnosticStore
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/runtime/plane"
)

// Run executes the conformance suite; factory returns a fresh, empty store.
func Run(t *testing.T, factory func(t *testing.T) plane.DiagnosticStore) {
	// Whole milliseconds, the coarsest precision a backend keeps.
	now := time.Now().UTC().Truncate(time.Millisecond)
	put := func(t *testing.T, s plane.DiagnosticStore, r plane.DiagnosticRecord) {
		t.Helper()
		if err := s.Put(t.Context(), &r); err != nil {
			t.Fatalf("Put %s: %v", r.Key, err)
		}
	}
	same := func(got *plane.DiagnosticRecord, want plane.DiagnosticRecord) bool {
		if got == nil || !got.CreatedAt.Equal(want.CreatedAt) || !got.ExpiresAt.Equal(want.ExpiresAt) {
			return false
		}
		copied := *got
		copied.CreatedAt, copied.ExpiresAt = want.CreatedAt, want.ExpiresAt // zones may differ
		return reflect.DeepEqual(copied, want)
	}

	t.Run("RecordsRoundTripAndAreReplaced", func(t *testing.T) {
		s := factory(t)
		want := plane.DiagnosticRecord{
			Key: "k", WorkspaceID: "ws", AppID: "app", InstallationID: "inst", RunID: "run", ActivityID: "act", WorkflowID: "wf",
			Class: plane.FailureRetryable, Summary: "超时", Recoverable: true, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
		}
		put(t, s, want)
		if got, err := s.Get(t.Context(), "ws", "k"); err != nil || !same(got, want) {
			t.Errorf("Get = %+v, %v, want %+v", got, err, want)
		}
		want = plane.DiagnosticRecord{Key: "k", WorkspaceID: "ws", Class: plane.FailurePermanent, Summary: "later", CreatedAt: now.Add(time.Minute)}
		put(t, s, want)
		if got, err := s.List(t.Context(), "ws", ""); err != nil || len(got) != 1 || !same(got[0], want) {
			t.Errorf("after replacing it, List = %+v, %v, want only %+v", got, err, want)
		}
	})

	t.Run("WorkspacesAreApart", func(t *testing.T) {
		s := factory(t)
		put(t, s, plane.DiagnosticRecord{Key: "k", WorkspaceID: "ws-1", Summary: "one", CreatedAt: now})
		put(t, s, plane.DiagnosticRecord{Key: "k", WorkspaceID: "ws-2", Summary: "two", CreatedAt: now})
		for ws, want := range map[string]string{"ws-1": "one", "ws-2": "two"} {
			if got, err := s.Get(t.Context(), ws, "k"); err != nil || got.Summary != want {
				t.Errorf("%s: Get = %+v, %v, want %q", ws, got, err, want)
			}
		}
		if _, err := s.Get(t.Context(), "ws-3", "k"); !errors.Is(err, plane.ErrDiagnosticNotFound) {
			t.Errorf("another workspace: err = %v, want ErrDiagnosticNotFound", err)
		}
	})

	t.Run("ListIsNewestFirstAndBounded", func(t *testing.T) {
		s := factory(t)
		for i := range plane.DiagnosticHistoryLimit + 2 {
			put(t, s, plane.DiagnosticRecord{Key: fmt.Sprint("k", i), WorkspaceID: "ws", AppID: "app", CreatedAt: now.Add(time.Duration(i) * time.Second)})
		}
		put(t, s, plane.DiagnosticRecord{Key: "other", WorkspaceID: "ws", AppID: "app-2", CreatedAt: now.Add(time.Hour)})
		put(t, s, plane.DiagnosticRecord{Key: "tie", WorkspaceID: "ws", AppID: "app-2", CreatedAt: now.Add(time.Hour)})
		got, err := s.List(t.Context(), "ws", "app")
		if err != nil || len(got) != plane.DiagnosticHistoryLimit || got[0].Key != "k201" || got[len(got)-1].Key != "k2" {
			t.Errorf("List of an App returned %d records, %v", len(got), err)
		}
		if got, err := s.List(t.Context(), "ws", ""); err != nil || len(got) != plane.DiagnosticHistoryLimit || got[0].Key != "other" || got[1].Key != "tie" {
			t.Errorf("List of the workspace returned %d records, %v", len(got), err)
		}
	})
}
