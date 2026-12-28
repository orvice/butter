// Package repotest is a conformance suite for agentcontent.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"reflect"
	"testing"

	"go.orx.me/apps/butter/internal/agentcontent"
	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
)

// Run executes the conformance suite; factory returns a fresh, empty repository.
func Run(t *testing.T, factory func(t *testing.T) agentcontentrepo.Repository) {
	snapshot := func(sha string, contents ...agentcontent.AgentContent) agentcontent.Snapshot {
		s := agentcontent.Snapshot{CommitSHA: sha, Entries: map[string]agentcontent.AgentContent{}}
		for _, c := range contents {
			s.Entries[c.AgentID] = c
		}
		return s
	}
	put := func(t *testing.T, r agentcontentrepo.Repository, ws string, s agentcontent.Snapshot) {
		t.Helper()
		if err := r.PutSnapshot(t.Context(), ws, s); err != nil {
			t.Fatalf("PutSnapshot %s/%s: %v", ws, s.CommitSHA, err)
		}
	}
	want := func(t *testing.T, r agentcontentrepo.Repository, ws string, s agentcontent.Snapshot) {
		t.Helper()
		if got, err := r.GetSnapshot(t.Context(), ws, s.CommitSHA); err != nil || !reflect.DeepEqual(got, s) {
			t.Errorf("GetSnapshot %s/%s = %+v, %v, want %+v", ws, s.CommitSHA, got, err, s)
		}
	}
	missing := func(t *testing.T, r agentcontentrepo.Repository, ws, sha string) {
		t.Helper()
		if _, err := r.GetSnapshot(t.Context(), ws, sha); !errors.Is(err, agentcontentrepo.ErrNotFound) {
			t.Errorf("GetSnapshot %s/%s: %v, want ErrNotFound", ws, sha, err)
		}
	}
	one := agentcontent.AgentContent{AgentID: "a-1", Description: "描述", Instruction: "do <this> & \x00 that", GlobalInstruction: "global"}
	two := agentcontent.AgentContent{AgentID: "a-2", Instruction: "two"}

	t.Run("SnapshotsRoundTrip", func(t *testing.T) {
		r := factory(t)
		missing(t, r, "ws", "v1")
		put(t, r, "ws", snapshot("v1", one, two))
		put(t, r, "ws", snapshot("empty"))
		want(t, r, "ws", snapshot("v1", one, two))
		want(t, r, "ws", snapshot("empty"))
		missing(t, r, "ws", "")
	})

	t.Run("StoringACommitAgainReplacesIt", func(t *testing.T) {
		r := factory(t)
		put(t, r, "ws", snapshot("v1", one, two))
		changed := one
		changed.Instruction = "changed"
		put(t, r, "ws", snapshot("v1", changed)) // a-2 was deleted meanwhile
		want(t, r, "ws", snapshot("v1", changed))
		put(t, r, "ws", snapshot("v1"))
		want(t, r, "ws", snapshot("v1"))
	})

	t.Run("PruneKeepsOneCommitOfOneWorkspace", func(t *testing.T) {
		r := factory(t)
		for _, sha := range []string{"v1", "v2", "v3"} {
			put(t, r, "ws", snapshot(sha, one))
			put(t, r, "ws-2", snapshot(sha, two))
		}
		if err := r.PruneSnapshots(t.Context(), "ws", "v2"); err != nil {
			t.Fatalf("PruneSnapshots: %v", err)
		}
		missing(t, r, "ws", "v1")
		want(t, r, "ws", snapshot("v2", one))
		missing(t, r, "ws", "v3")
		want(t, r, "ws-2", snapshot("v1", two))
	})

	t.Run("DeleteRemovesTheWorkspacesSnapshots", func(t *testing.T) {
		r := factory(t)
		put(t, r, "ws", snapshot("v1", one))
		put(t, r, "ws", snapshot("v2", one))
		put(t, r, "ws-2", snapshot("v1", two))
		for range 2 { // the second time there is nothing to delete
			if err := r.Delete(t.Context(), "ws"); err != nil {
				t.Fatalf("Delete: %v", err)
			}
		}
		missing(t, r, "ws", "v1")
		missing(t, r, "ws", "v2")
		want(t, r, "ws-2", snapshot("v1", two))
	})

	t.Run("KeysAreRequired", func(t *testing.T) {
		r := factory(t)
		if err := r.PutSnapshot(t.Context(), "", snapshot("v1", one)); err == nil {
			t.Error("a snapshot without a workspace was stored")
		}
		if err := r.PutSnapshot(t.Context(), "ws", snapshot("", one)); err == nil {
			t.Error("a snapshot without a commit was stored")
		}
	})

	t.Run("ResultsAreCopies", func(t *testing.T) {
		r := factory(t)
		s := snapshot("v1", one)
		put(t, r, "ws", s)
		s.Entries["a-1"] = two
		got, err := r.GetSnapshot(t.Context(), "ws", "v1")
		if err != nil {
			t.Fatalf("GetSnapshot: %v", err)
		}
		delete(got.Entries, "a-1")
		want(t, r, "ws", snapshot("v1", one))
	})
}
