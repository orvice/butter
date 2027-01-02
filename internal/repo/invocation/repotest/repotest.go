// Package repotest is a conformance suite every invocation.Repository
// implementation must pass.
package repotest

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/invocation"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Open opens one store as the process with the given instance ID, the way
// several processes share one database. The empty owner opens it the way
// records were written before owner stamps existed.
type Open func(owner string) invocation.Repository

// Factory builds a fresh, empty store per test.
type Factory func(t *testing.T) Open

const (
	running = agentsv1.InvocationStatus_INVOCATION_STATUS_RUNNING
	queued  = agentsv1.InvocationStatus_INVOCATION_STATUS_QUEUED
	failed  = agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED
	done    = agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED
)

func record(id string, status agentsv1.InvocationStatus, started time.Time) *agentsv1.Invocation {
	inv := &agentsv1.Invocation{
		Id:          id,
		WorkspaceId: "ws-1",
		SessionId:   "session-" + id,
		AgentName:   "agent",
		Status:      status,
		Input:       "input of " + id,
	}
	if !started.IsZero() {
		inv.StartedAt = timestamppb.New(started)
	}
	return inv
}

func save(t *testing.T, repo invocation.Repository, inv *agentsv1.Invocation) {
	t.Helper()
	if err := repo.Save(t.Context(), inv); err != nil {
		t.Fatalf("Save(%s): %v", inv.GetId(), err)
	}
}

func get(t *testing.T, repo invocation.Repository, id string) *agentsv1.Invocation {
	t.Helper()
	inv, err := repo.GetAcrossWorkspaces(t.Context(), id)
	if err != nil {
		t.Fatalf("Get(%s): %v", id, err)
	}
	return inv
}

func owners(t *testing.T, repo invocation.Repository) []string {
	t.Helper()
	got, err := repo.ActiveOwners(t.Context())
	if err != nil {
		t.Fatalf("ActiveOwners: %v", err)
	}
	return got
}

func mark(t *testing.T, repo invocation.Repository, sel invocation.StaleSelection) int64 {
	t.Helper()
	if sel.Reason == nil {
		sel.Reason = func(owner string) string { return "stale, owner=" + owner }
	}
	n, err := repo.MarkStaleRunning(t.Context(), sel)
	if err != nil {
		t.Fatalf("MarkStaleRunning: %v", err)
	}
	return n
}

func wantStatus(t *testing.T, repo invocation.Repository, id string, want agentsv1.InvocationStatus) *agentsv1.Invocation {
	t.Helper()
	inv := get(t, repo, id)
	if inv.GetStatus() != want {
		t.Fatalf("%s status = %v, want %v", id, inv.GetStatus(), want)
	}
	return inv
}

// Run exercises the conformance suite against the factory's store.
func Run(t *testing.T, factory Factory) {
	runLookups(t, factory)
	now := time.Now().UTC()

	t.Run("PlaneRecoveryFailsOnlyTheScopedActiveInvocation", func(t *testing.T) {
		repo := factory(t)("live-pod")
		for _, item := range []struct {
			id, app string
			status  agentsv1.InvocationStatus
		}{
			{"lost", "plane", running},
			{"completed", "plane", done},
			{"other-entrypoint", "linear", running},
		} {
			inv := record(item.id, item.status, now)
			inv.AppName = item.app
			save(t, repo, inv)
		}
		for _, item := range []struct{ ws, id, app string }{
			{"other-workspace", "lost", "plane"},
			{"ws-1", "lost", "linear"},
			{"ws-1", "completed", "plane"},
			{"ws-1", "other-entrypoint", "plane"},
			{"ws-1", "missing", "plane"},
		} {
			if err := repo.FailActive(t.Context(), item.ws, item.id, item.app, "lease lost"); err != nil {
				t.Fatal(err)
			}
		}
		wantStatus(t, repo, "missing", failed)
		delayedStart := record("missing", running, now)
		delayedStart.AppName = "plane"
		save(t, repo, delayedStart)
		wantStatus(t, repo, "missing", failed)
		wantStatus(t, repo, "lost", running)
		wantStatus(t, repo, "completed", done)
		wantStatus(t, repo, "other-entrypoint", running)
		if err := repo.FailActive(t.Context(), "ws-1", "lost", "plane", "execution uncertain; never rerun"); err != nil {
			t.Fatal(err)
		}
		failed := wantStatus(t, repo, "lost", agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED)
		if failed.GetFinishedAt() == nil || failed.GetError() != "execution uncertain; never rerun" {
			t.Fatalf("recovered invocation=%v", failed)
		}
		// A former holder may have taken this snapshot while its lease was
		// valid, then have its terminal Save delayed past crash recovery.
		late := record("lost", done, now)
		late.AppName, late.Output = "plane", "late result from expired holder"
		save(t, repo, late)
		wantStatus(t, repo, "lost", agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED)
		if err := repo.RedactContent(t.Context(), "ws-1", "lost"); err != nil {
			t.Fatal(err)
		}
		save(t, repo, late)
		redacted := get(t, repo, "lost")
		if redacted.GetInput() != "" || redacted.GetOutput() != "" || redacted.GetError() != "" {
			t.Fatalf("expired holder restored recovered/redacted content: %v", redacted)
		}
	})

	t.Run("ARecordCarriesTheOwnerOfTheProcessThatCreatedIt", func(t *testing.T) {
		open := factory(t)
		save(t, open("pod-a"), record("a1", running, now))
		save(t, open("pod-b"), record("b1", queued, now))
		save(t, open(""), record("legacy", running, now))
		if got := owners(t, open("")); !slices.Equal(got, []string{"pod-a", "pod-b"}) {
			t.Fatalf("ActiveOwners = %v, want [pod-a pod-b]: one entry per owner, none for a record without a stamp", got)
		}
	})

	t.Run("LaterSavesFromAnyProcessKeepTheStamp", func(t *testing.T) {
		open := factory(t)
		a, b := open("pod-a"), open("pod-b")
		save(t, a, record("a1", running, now))
		// Another process updates the record and redacts it, as a session
		// delete does; the record still belongs to the process running it.
		update := record("a1", running, now)
		update.Output = "partial"
		save(t, b, update)
		if err := b.RedactContent(t.Context(), "ws-1", "a1"); err != nil {
			t.Fatalf("RedactContent: %v", err)
		}
		if got := owners(t, b); !slices.Equal(got, []string{"pod-a"}) {
			t.Fatalf("ActiveOwners = %v, want [pod-a]", got)
		}
		if n := mark(t, b, invocation.StaleSelection{LostOwners: []string{"pod-b"}}); n != 0 {
			t.Fatalf("failing pod-b's records failed %d of pod-a's", n)
		}
		if n := mark(t, b, invocation.StaleSelection{LostOwners: []string{"pod-a"}}); n != 1 {
			t.Fatalf("failing pod-a's records failed %d, want 1", n)
		}
		if inv := wantStatus(t, b, "a1", failed); inv.GetInput() != "" {
			t.Fatalf("failing the record restored redacted input %q", inv.GetInput())
		}
	})

	t.Run("OnlyQueuedAndRunningRecordsReportAnOwner", func(t *testing.T) {
		open := factory(t)
		a := open("pod-a")
		save(t, a, record("a1", running, now))
		save(t, a, record("a1", done, now))
		save(t, open("pod-b"), record("b1", failed, now))
		if got := owners(t, a); len(got) != 0 {
			t.Fatalf("ActiveOwners = %v, want none once every record is terminal", got)
		}
	})

	// A process starting fails nothing by itself: only a lost owner, or an
	// owner-less record past the cutoff, is selected.
	t.Run("AnEmptySelectionFailsNothing", func(t *testing.T) {
		open := factory(t)
		save(t, open("pod-a"), record("a1", running, now))
		save(t, open(""), record("legacy", queued, now.Add(-48*time.Hour)))
		if n := mark(t, open("pod-b"), invocation.StaleSelection{}); n != 0 {
			t.Fatalf("an empty selection failed %d records", n)
		}
		wantStatus(t, open(""), "a1", running)
		wantStatus(t, open(""), "legacy", queued)
	})

	t.Run("OnlyTheLostOwnersQueuedAndRunningRecordsAreFailed", func(t *testing.T) {
		open := factory(t)
		a, b := open("pod-a"), open("pod-b")
		save(t, a, record("a-running", running, now))
		save(t, a, record("a-queued", queued, now))
		save(t, a, record("a-done", done, now))
		other := record("a-other-workspace", running, now)
		other.WorkspaceId = "ws-2"
		save(t, a, other)
		save(t, b, record("b-running", running, now))

		n := mark(t, b, invocation.StaleSelection{LostOwners: []string{"pod-a"}})
		if n != 3 {
			t.Fatalf("MarkStaleRunning failed %d records, want pod-a's 3 active ones", n)
		}
		for _, id := range []string{"a-running", "a-queued", "a-other-workspace"} {
			inv := wantStatus(t, b, id, failed)
			if inv.GetError() != "stale, owner=pod-a" {
				t.Fatalf("%s error = %q, want the reason for pod-a", id, inv.GetError())
			}
			if inv.GetFinishedAt() == nil {
				t.Fatalf("%s has no finished_at", id)
			}
		}
		wantStatus(t, b, "a-done", done)
		wantStatus(t, b, "b-running", running)
		if active, err := b.FindActiveBySession(t.Context(), "ws-1", "session-b-running"); err != nil || active.GetId() != "b-running" {
			t.Fatalf("FindActiveBySession = %v, %v; want pod-b's run still active", active, err)
		}
		if got := owners(t, b); !slices.Equal(got, []string{"pod-b"}) {
			t.Fatalf("ActiveOwners after the sweep = %v, want [pod-b]", got)
		}
		if n := mark(t, b, invocation.StaleSelection{LostOwners: []string{"pod-a"}}); n != 0 {
			t.Fatalf("a second sweep failed %d records again", n)
		}
	})

	t.Run("OwnerlessRecordsAreFailedOnlyPastTheCutoff", func(t *testing.T) {
		open := factory(t)
		legacy := open("")
		save(t, legacy, record("old", running, now.Add(-48*time.Hour)))
		save(t, legacy, record("young", running, now.Add(-time.Hour)))
		save(t, legacy, record("no-start", queued, time.Time{}))
		// An owned record is never judged by age, however old.
		save(t, open("pod-a"), record("owned-old", running, now.Add(-48*time.Hour)))

		n := mark(t, legacy, invocation.StaleSelection{LegacyBefore: now.Add(-24 * time.Hour)})
		if n != 2 {
			t.Fatalf("MarkStaleRunning failed %d records, want the old one and the one with no start time", n)
		}
		for _, id := range []string{"old", "no-start"} {
			if inv := wantStatus(t, legacy, id, failed); inv.GetError() != "stale, owner=" {
				t.Fatalf("%s error = %q, want the reason for a record without an owner", id, inv.GetError())
			}
		}
		wantStatus(t, legacy, "young", running)
		wantStatus(t, legacy, "owned-old", running)
	})

	t.Run("BothRulesApplyInOneSweep", func(t *testing.T) {
		open := factory(t)
		save(t, open("pod-a"), record("lost", running, now))
		save(t, open("pod-b"), record("alive", running, now))
		save(t, open(""), record("legacy", running, now.Add(-48*time.Hour)))
		n := mark(t, open("pod-b"), invocation.StaleSelection{
			LostOwners:   []string{"pod-a"},
			LegacyBefore: now.Add(-24 * time.Hour),
		})
		if n != 2 {
			t.Fatalf("MarkStaleRunning failed %d records, want 2", n)
		}
		wantStatus(t, open(""), "lost", failed)
		wantStatus(t, open(""), "legacy", failed)
		wantStatus(t, open(""), "alive", running)
	})

	t.Run("ListNarrowsToAUsersRecordsAndAppPrefixes", func(t *testing.T) {
		open := factory(t)
		repo := open("pod-a")
		for i, r := range []struct{ id, user, app, ws string }{
			{"alice", "alice", "agui", "ws-1"},
			{"bob", "bob", "agui", "ws-1"},
			{"cron", "cron:nightly", "cron:nightly", "ws-1"},
			{"auto", "automation:daily", "automation:daily", "ws-1"},
			{"other-ws", "alice", "agui", "ws-2"},
		} {
			inv := record(r.id, done, now.Add(-time.Duration(i)*time.Minute))
			inv.UserId, inv.AppName, inv.WorkspaceId = r.user, r.app, r.ws
			save(t, repo, inv)
		}
		list := func(f invocation.ListFilter) []string {
			t.Helper()
			f.WorkspaceID = "ws-1"
			// Two a page, so the total and the paging answer for the
			// narrowed set, not the workspace.
			var ids []string
			token := ""
			for {
				page, next, total, err := repo.List(t.Context(), f, 2, token)
				if err != nil {
					t.Fatalf("List(%+v): %v", f, err)
				}
				for _, inv := range page {
					ids = append(ids, inv.GetId())
				}
				if total != int32(len(ids))+countAfter(t, repo, f, next) {
					t.Fatalf("List(%+v) total = %d after %v", f, total, ids)
				}
				if token = next; token == "" {
					break
				}
			}
			slices.Sort(ids)
			return ids
		}
		if got := list(invocation.ListFilter{}); !slices.Equal(got, []string{"alice", "auto", "bob", "cron"}) {
			t.Fatalf("an unnarrowed List = %v, want the workspace's four", got)
		}
		if got := list(invocation.ListFilter{UserID: "alice"}); !slices.Equal(got, []string{"alice"}) {
			t.Fatalf("List by user = %v, want [alice]", got)
		}
		if got := list(invocation.ListFilter{UserID: "alice", OrAppPrefixes: []string{"cron:", "automation:"}}); !slices.Equal(got, []string{"alice", "auto", "cron"}) {
			t.Fatalf("List by user or app prefix = %v, want [alice auto cron]", got)
		}
		if got := list(invocation.ListFilter{OrAppPrefixes: []string{"cron:"}}); !slices.Equal(got, []string{"cron"}) {
			t.Fatalf("List by app prefix alone = %v, want [cron]", got)
		}
	})
}

func ids(invs []*agentsv1.Invocation) []string {
	out := []string{}
	for _, inv := range invs {
		out = append(out, inv.GetId())
	}
	return out
}

func runLookups(t *testing.T, factory Factory) {
	// Whole milliseconds, the coarsest precision a backend keeps.
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("RecordsRoundTripAndAreScoped", func(t *testing.T) {
		repo := factory(t)("pod-a")
		want := record("a", running, now)
		want.RequestId, want.AgentId, want.UserId, want.AppName = "req", "agent-id", "ann", "agui"
		want.Output, want.LatencyMs = "a\x00b 你好", 42
		save(t, repo, want)
		if got, err := repo.Get(t.Context(), "ws-1", "a"); err != nil || !proto.Equal(got, want) {
			t.Errorf("Get = %v, %v, want %v", got, err, want)
		}
		if got, err := repo.FindByRequestID(t.Context(), "ws-1", "req"); err != nil || !proto.Equal(got, want) {
			t.Errorf("FindByRequestID = %v, %v, want %v", got, err, want)
		}
		want.Status, want.Output = done, "final"
		save(t, repo, want)
		if got := get(t, repo, "a"); !proto.Equal(got, want) {
			t.Errorf("after a second save = %v, want %v", got, want)
		}
		_, byID := repo.Get(t.Context(), "ws-2", "a")
		_, missing := repo.GetAcrossWorkspaces(t.Context(), "nope")
		_, byRequest := repo.FindByRequestID(t.Context(), "ws-2", "req")
		_, blank := repo.FindByRequestID(t.Context(), "ws-1", "")
		_, latest := repo.FindLatestBySession(t.Context(), "ws-2", "session-a")
		_, ended := repo.FindActiveBySession(t.Context(), "ws-1", "session-a")
		for name, err := range map[string]error{
			"another workspace": byID, "missing": missing, "another workspace's request": byRequest, "no request ID": blank,
			"another workspace's session": latest, "a session without an active run": ended,
			"redacting in another workspace": repo.RedactContent(t.Context(), "ws-2", "a"),
		} {
			if !errors.Is(err, invocation.ErrNotFound) {
				t.Errorf("%s: err = %v, want ErrNotFound", name, err)
			}
		}
	})

	// A repeated runId must not start a second run.
	t.Run("ARequestIDNamesOneRecordOfAWorkspace", func(t *testing.T) {
		repo := factory(t)("pod-a")
		of := func(id, ws, request string) *agentsv1.Invocation {
			inv := record(id, queued, now)
			inv.WorkspaceId, inv.RequestId = ws, request
			return inv
		}
		save(t, repo, of("first", "ws-1", "req"))
		save(t, repo, of("elsewhere", "ws-2", "req"))
		save(t, repo, of("none-1", "ws-1", ""))
		save(t, repo, of("none-2", "ws-1", ""))
		if err := repo.Save(t.Context(), of("second", "ws-1", "req")); err == nil {
			t.Error("a second record took the same request ID")
		}
		if got, err := repo.FindByRequestID(t.Context(), "ws-1", "req"); err != nil || got.GetId() != "first" {
			t.Errorf("FindByRequestID = %v, %v, want the first", got, err)
		}
	})

	t.Run("ListsAreNewestFirst", func(t *testing.T) {
		repo := factory(t)("pod-a")
		for _, r := range []struct {
			id  string
			ago time.Duration
		}{{"old", 3 * time.Minute}, {"tie-b", time.Minute}, {"new", 0}, {"tie-a", time.Minute}} {
			inv := record(r.id, done, now.Add(-r.ago))
			inv.SessionId = "s"
			save(t, repo, inv)
		}
		unstarted := record("unstarted", queued, time.Time{})
		unstarted.SessionId = "s"
		save(t, repo, unstarted)
		want := []string{"new", "tie-b", "tie-a", "old", "unstarted"}

		var paged, recent []string
		for token := ""; ; {
			page, next, total, err := repo.List(t.Context(), invocation.ListFilter{WorkspaceID: "ws-1"}, 2, token)
			if err != nil || total != 5 {
				t.Fatalf("List total = %d, %v", total, err)
			}
			paged = append(paged, ids(page)...)
			if token = next; token == "" {
				break
			}
		}
		for token := ""; ; {
			page, next, err := repo.ListRecent(t.Context(), 2, token)
			if err != nil {
				t.Fatal(err)
			}
			recent = append(recent, ids(page)...)
			if token = next; token == "" {
				break
			}
		}
		bySession, err := repo.ListBySession(t.Context(), "ws-1", "s")
		if err != nil {
			t.Fatal(err)
		}
		for name, got := range map[string][]string{"List": paged, "ListRecent": recent, "ListBySession": ids(bySession)} {
			if !slices.Equal(got, want) {
				t.Errorf("%s = %v, want %v", name, got, want)
			}
		}
		if got, err := repo.FindLatestBySession(t.Context(), "ws-1", "s"); err != nil || got.GetId() != "new" {
			t.Errorf("FindLatestBySession = %v, %v", got.GetId(), err)
		}
		if got, err := repo.FindActiveBySession(t.Context(), "ws-1", "s"); err != nil || got.GetId() != "unstarted" {
			t.Errorf("FindActiveBySession = %v, %v", got.GetId(), err)
		}
		if got, err := repo.ListBySession(t.Context(), "ws-1", "nope"); err != nil || len(got) != 0 {
			t.Errorf("a session without records = %v, %v", got, err)
		}
	})

	t.Run("AppPrefixesAreLiteral", func(t *testing.T) {
		repo := factory(t)("pod-a")
		for _, app := range []string{"cron:a", "cronXa", `100%_\x`, "100abc"} {
			inv := record(app, done, now)
			inv.AppName = app
			save(t, repo, inv)
		}
		for prefix, want := range map[string]string{"cron:": "cron:a", `100%_\`: `100%_\x`} {
			got, _, _, err := repo.List(t.Context(), invocation.ListFilter{OrAppPrefixes: []string{prefix}}, 10, "")
			if err != nil || !slices.Equal(ids(got), []string{want}) {
				t.Errorf("prefix %q = %v, %v, want only %q", prefix, ids(got), err, want)
			}
		}
	})

	t.Run("Summaries", func(t *testing.T) {
		repo := factory(t)("pod-a")
		for i, r := range []struct {
			agent, ws string
			status    agentsv1.InvocationStatus
		}{
			{"writer", "ws-1", running}, {"writer", "ws-1", running}, {"writer", "ws-1", queued}, {"writer", "ws-1", failed},
			{"reader", "ws-1", done}, {"writer", "ws-2", running}, {"unasked", "ws-1", running},
		} {
			inv := record(fmt.Sprintf("inv-%d", i), r.status, now.Add(time.Duration(i)*time.Minute))
			inv.AgentName, inv.WorkspaceId = r.agent, r.ws
			save(t, repo, inv)
		}
		got, err := repo.StatusSummaries(t.Context(), "ws-1", []string{"writer", "reader", "idle"})
		if err != nil || len(got) != 2 {
			t.Fatalf("StatusSummaries = %v, %v, want writer and reader", got, err)
		}
		if w := got["writer"]; w.Latest.GetId() != "inv-3" || w.Running != 2 {
			t.Errorf("writer = %v running %d, want inv-3 with 2", w.Latest.GetId(), w.Running)
		}
		if r := got["reader"]; r.Latest.GetId() != "inv-4" || r.Running != 0 {
			t.Errorf("reader = %v running %d, want inv-4 with 0", r.Latest.GetId(), r.Running)
		}
		if none, err := repo.StatusSummaries(t.Context(), "ws-1", nil); err != nil || len(none) != 0 {
			t.Errorf("no agents = %v, %v", none, err)
		}
		// The window includes its start, not its end: inv-3 to inv-5.
		total, failures, err := repo.CountByTimeRange(t.Context(), now.Add(3*time.Minute), now.Add(6*time.Minute))
		if err != nil || total != 3 || failures != 1 {
			t.Errorf("CountByTimeRange = %d, %d, %v, want 3 with 1 failed", total, failures, err)
		}
		// This one does not include its start: inv-4 on.
		all, err := repo.CountStartedSince(t.Context(), "", now.Add(3*time.Minute))
		if err != nil {
			t.Fatal(err)
		}
		var sum int64
		for id, n := range all {
			sum += n
			if one, err := repo.CountStartedSince(t.Context(), id, now.Add(3*time.Minute)); err != nil || len(one) != 1 || one[id] != n {
				t.Errorf("CountStartedSince(%s) = %v, %v, want %d", id, one, err, n)
			}
		}
		later, _, err := repo.CountByTimeRange(t.Context(), now.Add(3*time.Minute+time.Millisecond), now.Add(time.Hour))
		if err != nil || sum != later || len(all) < 2 {
			t.Errorf("CountStartedSince = %v, want %d together (%v)", all, later, err)
		}
	})
}

// countAfter is how many records the page token leaves unread.
func countAfter(t *testing.T, repo invocation.Repository, f invocation.ListFilter, token string) int32 {
	t.Helper()
	if token == "" {
		return 0
	}
	var n int32
	for {
		page, next, _, err := repo.List(t.Context(), f, 2, token)
		if err != nil {
			t.Fatalf("List(%+v): %v", f, err)
		}
		n += int32(len(page))
		if token = next; token == "" {
			return n
		}
	}
}
