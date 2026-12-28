// Package repotest is a conformance suite for the automation repositories:
// every backend must behave identically through these seams.
package repotest

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/runtime/automation"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Repos are the repositories of one backend.
type Repos struct {
	Definitions automation.DefinitionRepo
	Runs        automation.RunRepo
	Steps       automation.StepRunRepo
}

const (
	running   = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING
	succeeded = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED
	waiting   = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT
)

var base = time.Date(2026, 6, 13, 10, 0, 0, 0, time.UTC)

func names(automations []*agentsv1.Automation) []string {
	out := []string{}
	for _, a := range automations {
		out = append(out, a.GetWorkspaceId()+"/"+a.GetName())
	}
	return out
}

func runIDs(runs []*agentsv1.AutomationRun) []string {
	out := []string{}
	for _, r := range runs {
		out = append(out, r.GetId())
	}
	return out
}

// Run executes the conformance suite; factory returns fresh, empty repositories.
func Run(t *testing.T, factory func(t *testing.T) Repos) {
	t.Run("Definitions", func(t *testing.T) {
		definitions(t, func(t *testing.T) automation.DefinitionRepo { return factory(t).Definitions })
	})
	t.Run("Runs", func(t *testing.T) { runs(t, func(t *testing.T) automation.RunRepo { return factory(t).Runs }) })
	t.Run("Steps", func(t *testing.T) { steps(t, factory) })
}

func definitions(t *testing.T, factory func(t *testing.T) automation.DefinitionRepo) {
	create := func(t *testing.T, r automation.DefinitionRepo, a *agentsv1.Automation) {
		t.Helper()
		if err := r.Create(t.Context(), a); err != nil {
			t.Fatalf("Create %s/%s: %v", a.GetWorkspaceId(), a.GetName(), err)
		}
	}
	get := func(t *testing.T, r automation.DefinitionRepo) (*agentsv1.Automation, string) {
		t.Helper()
		a, version, err := r.GetVersioned(t.Context(), "ws", "daily")
		if err != nil || version == "" || a.GetVersion() != version {
			t.Fatalf("GetVersioned = %v, %q, %v", a, version, err)
		}
		return a, version
	}
	daily := func() *agentsv1.Automation {
		return &agentsv1.Automation{
			Name: "daily", WorkspaceId: "ws", Enabled: true, Metadata: map[string]string{"说明": "x"},
			Trigger: &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL},
			Steps:   []*agentsv1.AutomationStep{{Name: "ask", InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: "a", ModelOverride: "\x00 <b>"}}},
		}
	}

	t.Run("RoundTrip", func(t *testing.T) {
		r := factory(t)
		in := daily()
		in.Version = "forged"
		create(t, r, in)
		stored, version := get(t, r)
		want := daily()
		want.Version = version
		if version == "forged" || !proto.Equal(stored, want) {
			t.Errorf("GetVersioned = %v, want %v", stored, want)
		}
		if got, err := r.Get(t.Context(), "ws", "daily"); err != nil || !proto.Equal(got, want) {
			t.Errorf("Get = %v, %v, want %v", got, err, want)
		}
		if err := r.Create(t.Context(), daily()); !errors.Is(err, automation.ErrAutomationAlreadyExists) {
			t.Errorf("creating it again: %v, want ErrAutomationAlreadyExists", err)
		}
		deleted, err := r.Delete(t.Context(), "ws", "daily")
		if err != nil || !proto.Equal(deleted, want) {
			t.Errorf("Delete = %v, %v, want %v", deleted, err, want)
		}
		create(t, r, daily())
	})

	t.Run("ListsAreSorted", func(t *testing.T) {
		r := factory(t)
		for _, a := range [][2]string{{"ws-b", "daily"}, {"ws-a", "weekly"}, {"ws-a", "daily"}, {"ws-a", "Zero"}} {
			create(t, r, &agentsv1.Automation{WorkspaceId: a[0], Name: a[1]})
		}
		if got, err := r.List(t.Context(), "ws-a"); err != nil || !slices.Equal(names(got), []string{"ws-a/Zero", "ws-a/daily", "ws-a/weekly"}) || got[0].GetVersion() == "" {
			t.Errorf("List = %q, %v", names(got), err)
		}
		if got, err := r.ListAll(t.Context()); err != nil || !slices.Equal(names(got), []string{"ws-a/Zero", "ws-a/daily", "ws-a/weekly", "ws-b/daily"}) {
			t.Errorf("ListAll = %q, %v", names(got), err)
		}
	})

	t.Run("EveryWriteIsAVersion", func(t *testing.T) {
		r := factory(t)
		create(t, r, daily())
		change, first := get(t, r)
		change.Enabled = false
		second, err := r.UpdateIfVersion(t.Context(), change, first)
		if err != nil || second == first {
			t.Fatalf("UpdateIfVersion = %q, %v, was %q", second, err, first)
		}
		if stored, version := get(t, r); version != second || stored.GetEnabled() {
			t.Errorf("GetVersioned = %v at %q, want the change at %q", stored, version, second)
		}
		for _, old := range []string{first, "", "x"} {
			if _, err := r.UpdateIfVersion(t.Context(), daily(), old); !errors.Is(err, automation.ErrAutomationVersionConflict) {
				t.Errorf("UpdateIfVersion %q: %v, want ErrAutomationVersionConflict", old, err)
			}
		}
		if err := r.Update(t.Context(), daily()); err != nil {
			t.Fatalf("Update: %v", err)
		}
		if stored, version := get(t, r); version == second || !stored.GetEnabled() {
			t.Errorf("GetVersioned after Update = %v at %q", stored, version)
		}
	})

	t.Run("OneOfManyWritersWins", func(t *testing.T) {
		r := factory(t)
		create(t, r, daily())
		for round := range 8 {
			change, version := get(t, r)
			results := make([]error, 6)
			var wg sync.WaitGroup
			for i := range results {
				a := proto.Clone(change).(*agentsv1.Automation)
				a.Metadata = map[string]string{"writer": fmt.Sprint(i)}
				wg.Go(func() { _, results[i] = r.UpdateIfVersion(t.Context(), a, version) })
			}
			wg.Wait()
			winner := ""
			for i, err := range results {
				if err == nil {
					winner += fmt.Sprint(i)
				} else if !errors.Is(err, automation.ErrAutomationVersionConflict) {
					t.Errorf("UpdateIfVersion: %v, want ErrAutomationVersionConflict", err)
				}
			}
			if stored, _ := get(t, r); stored.GetMetadata()["writer"] != winner {
				t.Fatalf("round %d: writers %q succeeded, %v is stored", round, winner, stored.GetMetadata())
			}
		}
	})

	t.Run("Missing", func(t *testing.T) {
		r := factory(t)
		create(t, r, daily())
		for _, id := range [][2]string{{"ws", "none"}, {"ws-2", "daily"}} {
			a := daily()
			a.WorkspaceId, a.Name = id[0], id[1]
			_, get := r.Get(t.Context(), id[0], id[1])
			_, _, versioned := r.GetVersioned(t.Context(), id[0], id[1])
			_, conditional := r.UpdateIfVersion(t.Context(), a, "x")
			_, deleted := r.Delete(t.Context(), id[0], id[1])
			for name, err := range map[string]error{"Get": get, "GetVersioned": versioned, "Update": r.Update(t.Context(), a), "UpdateIfVersion": conditional, "Delete": deleted} {
				if !errors.Is(err, automation.ErrAutomationNotFound) {
					t.Errorf("%s %q: %v, want ErrAutomationNotFound", name, id, err)
				}
			}
		}
		get(t, r)
	})
}

func runs(t *testing.T, factory func(t *testing.T) automation.RunRepo) {
	save := func(t *testing.T, r automation.RunRepo, runs ...*agentsv1.AutomationRun) {
		t.Helper()
		for _, run := range runs {
			if err := r.Save(t.Context(), run); err != nil {
				t.Fatalf("Save %s: %v", run.GetId(), err)
			}
		}
	}
	run := func(id, ws, name string, started time.Time) *agentsv1.AutomationRun {
		return &agentsv1.AutomationRun{Id: id, WorkspaceId: ws, AutomationName: name, Status: running, StartedAt: timestamppb.New(started)}
	}

	t.Run("SaveCreatesAndReplaces", func(t *testing.T) {
		r := factory(t)
		in := run("1", "ws", "daily", base.Add(123456789))
		in.TriggerPayloadJson, in.SessionAppName, in.SessionUserId, in.SessionId, in.AgentName = `{"a":"\u0000"}`, "app", "u", "s", "agent"
		save(t, r, in)
		check := func() {
			t.Helper()
			if got, err := r.Get(t.Context(), "ws", "1"); err != nil || !proto.Equal(got, in) {
				t.Errorf("Get = %v, %v, want %v", got, err, in)
			}
		}
		check()
		in.Status, in.Error, in.FinishedAt, in.DurationMs = succeeded, "错误", timestamppb.New(base.Add(time.Minute)), 60000
		save(t, r, in)
		check()
		if got, err := r.ListStaleRunning(t.Context(), base.Add(time.Hour)); err != nil || len(got) != 0 {
			t.Errorf("ListStaleRunning = %q, %v, want nothing", runIDs(got), err)
		}
		for _, id := range [][2]string{{"ws", "2"}, {"ws-2", "1"}} {
			if _, err := r.Get(t.Context(), id[0], id[1]); !errors.Is(err, automation.ErrRunNotFound) {
				t.Errorf("Get %q: %v, want ErrRunNotFound", id, err)
			}
		}
	})

	t.Run("PagesMissNothing", func(t *testing.T) {
		r := factory(t)
		var want []string
		for i := range 12 {
			// Four runs in each millisecond, started in the order of their IDs
			// or against it.
			ms, part := i/4, i%4
			if ms == 1 {
				part = 3 - part
			}
			id := fmt.Sprintf("%02d", i)
			save(t, r, run(id, "ws", "daily", base.Add(time.Duration(ms)*time.Millisecond+time.Duration(part*200)*time.Microsecond)))
			want = append(want, id)
		}
		slices.Reverse(want)
		save(t, r, run("x", "ws", "weekly", base.Add(time.Hour)), run("y", "ws-2", "daily", base.Add(time.Hour)))
		for _, size := range []int32{1, 3, 5} {
			var got []string
			token := ""
			for range 20 {
				page, next, err := r.List(t.Context(), "ws", "daily", size, token)
				if err != nil {
					t.Fatalf("List: %v", err)
				}
				got = append(got, runIDs(page)...)
				if token = next; token == "" {
					break
				}
			}
			if !slices.Equal(got, want) {
				t.Errorf("in pages of %d: %q, want %q", size, got, want)
			}
		}
		if all, next, err := r.List(t.Context(), "ws", "", 0, ""); err != nil || next != "" || len(all) != 13 || all[0].GetId() != "x" {
			t.Errorf("List of every automation = %q, %q, %v", runIDs(all), next, err)
		}
	})

	t.Run("ListByTimeRange", func(t *testing.T) {
		r := factory(t)
		save(t, r,
			run("a", "ws", "daily", base), run("b", "ws", "weekly", base.Add(time.Minute)),
			run("c", "ws-2", "daily", base.Add(time.Minute)), run("d", "ws", "daily", base.Add(time.Hour)))
		for name, tc := range map[string]struct {
			ws, automation string
			end            time.Duration
			want           []string
		}{
			"everything":       {"", "", 2 * time.Hour, []string{"a", "b", "c", "d"}},
			"the end is out":   {"", "", time.Hour, []string{"a", "b", "c"}},
			"of a workspace":   {"ws", "", 2 * time.Hour, []string{"a", "b", "d"}},
			"of an automation": {"", "daily", 2 * time.Hour, []string{"a", "c", "d"}},
			"nothing":          {"ws-3", "", 2 * time.Hour, []string{}},
		} {
			got, err := r.ListByTimeRange(t.Context(), tc.ws, tc.automation, base, base.Add(tc.end))
			if err != nil || !slices.Equal(runIDs(got), tc.want) {
				t.Errorf("%s: %q, %v, want %q", name, runIDs(got), err, tc.want)
			}
		}
		// A range that starts within the millisecond of a run includes it.
		if got, err := r.ListByTimeRange(t.Context(), "", "", base.Add(500*time.Microsecond), base.Add(time.Second)); err != nil || len(got) > 1 {
			t.Errorf("ListByTimeRange = %q, %v", runIDs(got), err)
		}
	})

	t.Run("RunsToRecoverOrResume", func(t *testing.T) {
		r := factory(t)
		wait := func(id, app, user, session string, status agentsv1.AutomationRunStatus) *agentsv1.AutomationRun {
			out := run(id, "ws", "approval", base)
			out.SessionAppName, out.SessionUserId, out.SessionId, out.Status = app, user, session, status
			return out
		}
		save(t, r,
			run("old b", "ws", "daily", base), run("old a", "ws-2", "daily", base.Add(time.Second)), run("new", "ws", "daily", base.Add(time.Minute)),
			wait("w2", "app", "u", "s", waiting), wait("w1", "app", "u", "s", waiting), wait("done", "app", "u", "s", succeeded),
			wait("app", "app-2", "u", "s", waiting), wait("user", "app", "u-2", "s", waiting), wait("session", "app", "u", "s-2", waiting))
		if got, err := r.ListStaleRunning(t.Context(), base.Add(time.Minute)); err != nil || !slices.Equal(runIDs(got), []string{"old a", "old b"}) {
			t.Errorf("ListStaleRunning = %q, %v", runIDs(got), err)
		}
		if got, err := r.ListWaitingBySession(t.Context(), "app", "u", "s"); err != nil || !slices.Equal(runIDs(got), []string{"w1", "w2"}) {
			t.Errorf("ListWaitingBySession = %q, %v", runIDs(got), err)
		}
	})
}

func steps(t *testing.T, factory func(t *testing.T) Repos) {
	r := factory(t)
	for _, run := range [][2]string{{"run-1", "ws"}, {"run-2", "ws"}, {"run-3", "ws-2"}} {
		if err := r.Runs.Save(t.Context(), &agentsv1.AutomationRun{Id: run[0], WorkspaceId: run[1], StartedAt: timestamppb.New(base)}); err != nil {
			t.Fatalf("Save %s: %v", run[0], err)
		}
	}
	step := func(id, ws, run string, order int32, started time.Duration) *agentsv1.AutomationStepRun {
		return &agentsv1.AutomationStepRun{Id: id, WorkspaceId: ws, RunId: run, Order: order, StartedAt: timestamppb.New(base.Add(started))}
	}
	first := step("first", "ws", "run-1", 1, time.Hour) // the order counts, not the start
	for _, s := range []*agentsv1.AutomationStepRun{
		step("third b", "ws", "run-1", 2, time.Minute), step("third a", "ws", "run-1", 2, time.Minute), step("second", "ws", "run-1", 2, time.Second),
		first, step("other run", "ws", "run-2", 1, 0), step("other workspace", "ws-2", "run-3", 1, 0),
	} {
		if err := r.Steps.Save(t.Context(), s); err != nil {
			t.Fatalf("Save %s: %v", s.GetId(), err)
		}
	}
	first.StepName, first.AttemptCount, first.InputJson, first.OutputJson, first.Error = "ask", 2, `"\u0000"`, `{"a":"输出"}`, "e"
	first.Status, first.InvocationId, first.FinishedAt = agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_SUCCEEDED, "inv", timestamppb.New(base.Add(time.Second))
	if err := r.Steps.Save(t.Context(), first); err != nil {
		t.Fatalf("saving a step again: %v", err)
	}
	if got, err := r.Steps.Get(t.Context(), "ws", "first"); err != nil || !proto.Equal(got, first) {
		t.Errorf("Get = %v, %v, want %v", got, err, first)
	}
	got, err := r.Steps.ListByRun(t.Context(), "ws", "run-1")
	var ids []string
	for _, s := range got {
		ids = append(ids, s.GetId())
	}
	if err != nil || !slices.Equal(ids, []string{"first", "second", "third a", "third b"}) {
		t.Errorf("ListByRun = %q, %v", ids, err)
	}
	if got, err := r.Steps.ListByRun(t.Context(), "ws-2", "run-1"); err != nil || len(got) != 0 {
		t.Errorf("ListByRun from another workspace = %v, %v", got, err)
	}
	for _, id := range [][2]string{{"ws", "none"}, {"ws-2", "first"}} {
		if _, err := r.Steps.Get(t.Context(), id[0], id[1]); !errors.Is(err, automation.ErrStepRunNotFound) {
			t.Errorf("Get %q: %v, want ErrStepRunNotFound", id, err)
		}
	}
}
