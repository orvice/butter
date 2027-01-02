package automation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	adkrunner "google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/redislease"
	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Most of these tests run in a synctest bubble, whose clock only moves while
// everybody waits, so ten minutes pass at once.

const (
	concurrentRuns = agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS
	runsPerDay     = agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY

	runRunning   = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING
	runSucceeded = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED
	runFailed    = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED
	runCancelled = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_CANCELLED
	runSkipped   = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED
	runWaiting   = agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT
)

// agentFunc is a runner with one agent. As the real one it takes the place that it
// was given, and would be refused one of its own.
type agentFunc func(ctx context.Context) (*runner.TurnResult, error)

func (agentFunc) ResolveAgentRef(_, agentID string) (string, bool) { return agentID, true }

func (f agentFunc) RunTurnSSE(ctx context.Context, _ string, _ []*genai.Part, _ string, _ *agentsv1.ContextInfo, _ runner.EventCallback, _ runner.CompactionCallback) (*runner.TurnResult, error) {
	if admission.Claim(ctx) == nil {
		return nil, errors.New("the run was given no place")
	}
	return f(ctx)
}

// work is an agent that takes that long.
func work(d time.Duration) agentFunc {
	return func(ctx context.Context) (*runner.TurnResult, error) {
		select {
		case <-time.After(d):
			return &runner.TurnResult{Output: "done"}, nil
		case <-ctx.Done():
			return &runner.TurnResult{}, ctx.Err()
		}
	}
}

// limited is a workspace with limits on its runs.
type limited struct {
	t         *testing.T
	defs      *MemoryDefinitionRepo
	runs      *MemoryRunRepo
	steps     *MemoryStepRunRepo
	slots     *admission.Memory
	gate      *admission.Gate
	telegram  *fakeTelegram
	agentRuns *invocationmemory.Store
}

func newLimited(t *testing.T, limits quota.Limits) limited {
	t.Helper()
	source := quotamemory.New()
	if _, err := source.Change(t.Context(), "ws1", limits, nil); err != nil {
		t.Fatal(err)
	}
	l := limited{
		t: t, defs: NewMemoryDefinitionRepo(), runs: NewMemoryRunRepo(), steps: NewMemoryStepRunRepo(),
		slots: admission.NewMemory(admission.DefaultTTL), telegram: &fakeTelegram{}, agentRuns: invocationmemory.New(),
	}
	l.gate = admission.New(source, l.agentRuns, l.slots)
	return l
}

func (l limited) engine(agent runnerService, guard RunGuard) *Engine {
	e := NewEngine(l.defs, l.runs, l.steps, EngineOptions{Runner: agent, RunGuard: guard, Admission: l.gate, HTTPClient: &engineHTTPClient{}})
	e.SetTelegramDelivery(l.telegram)
	return e
}

// occupy takes a place, as a run that is not of an automation.
func (l limited) occupy() *admission.Turn {
	l.t.Helper()
	place, err := l.gate.Admit(l.t.Context(), "ws1", nil)
	if err != nil {
		l.t.Error(err)
	}
	return place
}

func (l limited) wantPlaces(want int64) {
	l.t.Helper()
	got, err := l.slots.Count(l.t.Context(), []string{"ws1"})
	if err != nil || got["ws1"] != want {
		l.t.Errorf("%d places are taken, %v, want %d", got["ws1"], err, want)
	}
}

// fire executes an automation, as a tick of its schedule does.
func (l limited) fire(ctx context.Context, e *Engine, a *agentsv1.Automation) *agentsv1.AutomationRun {
	l.t.Helper()
	run, err := e.Execute(ctx, a, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE, "{}")
	if err != nil {
		l.t.Error(err)
	}
	return run
}

func (l limited) wantRun(run *agentsv1.AutomationRun, want agentsv1.AutomationRunStatus) {
	l.t.Helper()
	got, err := l.runs.Get(l.t.Context(), run.GetWorkspaceId(), run.GetId())
	if err != nil || got.GetStatus() != want {
		l.t.Errorf("the run is %s, %q, %v, want %s", got.GetStatus(), got.GetError(), err, want)
	}
}

// asks is an automation with one step, which invokes the agent.
func asks(name string, run, step *agentsv1.AutomationPolicy) *agentsv1.Automation {
	return &agentsv1.Automation{
		Name: name, Enabled: true, WorkspaceId: "ws1", Policy: run,
		Steps: []*agentsv1.AutomationStep{{
			Name: "ask", Policy: step,
			Type:        agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT,
			InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: "approval", Input: "go"},
		}},
	}
}

func retries(n int32, backoff time.Duration) *agentsv1.AutomationPolicy {
	return &agentsv1.AutomationPolicy{Retry: &agentsv1.AutomationRetryPolicy{MaxAttempts: n, Backoff: durationpb.New(backoff)}}
}

func timeout(d time.Duration) *agentsv1.AutomationPolicy {
	return &agentsv1.AutomationPolicy{Timeout: durationpb.New(d)}
}

// about reports whether it took that long, with the few seconds until a run that
// waits asks again.
func about(got, want time.Duration) bool { return got >= want && got < want+5*time.Second }

func TestAutomationsThatFireTogetherTakeTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimited(t, quota.Limits{concurrentRuns: {Max: 2}})
		var running atomic.Int32
		e := l.engine(agentFunc(func(ctx context.Context) (*runner.TurnResult, error) {
			if n := running.Add(1); n > 2 {
				t.Errorf("%d run at the same time, want 2", n)
			}
			defer running.Add(-1)
			return work(time.Minute)(ctx)
		}), nil)
		for i := range 5 {
			a := asks(fmt.Sprintf("report-%d", i), nil, nil)
			a.Trigger = &agentsv1.AutomationTrigger{
				Type:     agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
				Schedule: &agentsv1.AutomationScheduleTrigger{Schedule: "0 9 * * *", Timezone: "UTC"},
			}
			if err := l.defs.Create(t.Context(), a); err != nil {
				t.Fatal(err)
			}
		}
		s, err := NewScheduler(t.Context(), l.defs, e)
		if err != nil {
			t.Fatal(err)
		}
		s.Start()
		// Two at a time, in three rounds of a minute.
		time.Sleep(time.Until(time.Date(2000, 1, 1, 9, 3, 15, 0, time.UTC)))
		for i := range 5 {
			runs, _, err := l.runs.List(t.Context(), "ws1", fmt.Sprintf("report-%d", i), 10, "")
			if err != nil || len(runs) != 1 {
				t.Fatalf("automation %d has %d runs, %v", i, len(runs), err)
			}
			l.wantRun(runs[0], runSucceeded)
		}
		l.wantPlaces(0)
		<-s.Stop().Done()
	})
}

// Nobody is asked to try again what a limit refuses, as it would be refused again.
func TestARunWithoutAPlaceFails(t *testing.T) {
	for name, tc := range map[string]struct {
		limit  agentsv1.QuotaResource
		after  time.Duration
		reason string
	}{
		"after waiting in vain":             {concurrentRuns, 10 * time.Minute, "waited 10m0s for other runs to end: limit reached: at most 1 agent runs at the same time"},
		"at once when 24 hours are used up": {runsPerDay, 0, "limit reached: at most 1 agent runs in 24 hours"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLimited(t, quota.Limits{tc.limit: {Max: 1}})
				if err := l.agentRuns.Save(t.Context(), &agentsv1.Invocation{Id: "earlier", WorkspaceId: "ws1", StartedAt: timestamppb.New(time.Now().Add(-23 * time.Hour))}); err != nil {
					t.Fatal(err)
				}
				if tc.limit == concurrentRuns {
					defer l.occupy().Release()
				}
				a := asks("report", nil, retries(3, time.Minute))
				a.NotifyOn = agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_FAILURE
				a.Delivery = telegramAutomation("", 0).GetDelivery()
				start := time.Now()
				run := l.fire(t.Context(), l.engine(agentFunc(func(context.Context) (*runner.TurnResult, error) {
					t.Error("the agent ran")
					return nil, nil
				}), nil), a)
				if took := time.Since(start); took != tc.after {
					t.Errorf("it failed after %v, want %v", took, tc.after)
				}
				l.wantRun(run, runFailed)
				if !strings.HasPrefix(run.GetError(), tc.reason) {
					t.Errorf("error = %q, want %q", run.GetError(), tc.reason)
				}
				if l.telegram.count() != 1 || !strings.Contains(l.telegram.sends[0].text, tc.reason) {
					t.Errorf("delivered %+v, want the reason once", l.telegram.sends)
				}
				steps, err := l.steps.ListByRun(t.Context(), "ws1", run.GetId())
				if err != nil || len(steps) != 1 || steps[0].GetAttemptCount() != 0 || steps[0].GetInvocationId() != "" ||
					steps[0].GetStatus() != agentsv1.AutomationStepRunStatus_AUTOMATION_STEP_RUN_STATUS_FAILED || steps[0].GetError() != run.GetError() {
					t.Errorf("steps = %v, %v, want one that failed without an attempt", steps, err)
				}
			})
		})
	}
}

// Who presses "Run now" is told at once, and there is no run that could only fail.
func TestRunNowWhenTheRunsOf24HoursAreUsedUp(t *testing.T) {
	webhook := &agentsv1.AutomationStep{Name: "call", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK, CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://example.com/hook"}}
	onlyUrgent := []*agentsv1.AutomationCondition{{Selector: "payload.priority", Operator: agentsv1.AutomationConditionOperator_AUTOMATION_CONDITION_OPERATOR_EQUALS, Value: "urgent"}}
	for name, tc := range map[string]struct {
		limit  agentsv1.QuotaResource
		change func(a *agentsv1.Automation)
		want   agentsv1.AutomationRunStatus // unspecified if it is refused
	}{
		"the agent comes first":      {limit: runsPerDay},
		"something else does":        {runsPerDay, func(a *agentsv1.Automation) { a.Steps = append([]*agentsv1.AutomationStep{webhook}, a.Steps...) }, runFailed},
		"its conditions do not hold": {runsPerDay, func(a *agentsv1.Automation) { a.Conditions = onlyUrgent }, runSkipped},
		"others have all the places": {limit: concurrentRuns, want: runRunning},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLimited(t, quota.Limits{tc.limit: {Max: 0}})
				a := asks("report", nil, nil)
				if tc.change != nil {
					tc.change(a)
				}
				if err := l.defs.Create(t.Context(), a); err != nil {
					t.Fatal(err)
				}
				e := l.engine(agentFunc(work(0)), nil)
				run, err := e.RunNowAsync(t.Context(), "ws1", "report", `{"priority":"low"}`)
				if refused := tc.want == 0; refused {
					if !quota.Exceeded(err, runsPerDay) {
						t.Errorf("RunNowAsync = %v, %v", run, err)
					}
					if runs, _, err := l.runs.List(t.Context(), "ws1", "report", 10, ""); err != nil || len(runs) > 0 {
						t.Errorf("there are the runs %v, %v", runs, err)
					}
					return
				}
				if err != nil {
					t.Fatalf("RunNowAsync = %v", err)
				}
				synctest.Wait()
				l.wantRun(run, tc.want)
				time.Sleep(placePatience + time.Minute) // until nothing waits any more
			})
		})
	}
}

func TestWaitingIsNotPartOfATimeout(t *testing.T) {
	const wait = 5 * time.Minute
	for name, tc := range map[string]struct {
		run, step *agentsv1.AutomationPolicy
		works     time.Duration
		want      agentsv1.AutomationRunStatus
		after     time.Duration
	}{
		"step in time":  {nil, timeout(30 * time.Second), 20 * time.Second, runSucceeded, wait + 20*time.Second},
		"step too long": {nil, timeout(30 * time.Second), 40 * time.Second, runFailed, wait + 30*time.Second},
		"run in time":   {timeout(time.Minute), nil, 50 * time.Second, runSucceeded, wait + 50*time.Second},
		"run too long":  {timeout(time.Minute), timeout(time.Hour), 70 * time.Second, runFailed, wait + time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLimited(t, quota.Limits{concurrentRuns: {Max: 1}})
				time.AfterFunc(wait, l.occupy().Release)
				start := time.Now()
				l.wantRun(l.fire(t.Context(), l.engine(work(tc.works), nil), asks("report", tc.run, tc.step)), tc.want)
				if took := time.Since(start); !about(took, tc.after) {
					t.Errorf("it took %v, want %v", took, tc.after)
				}
				l.wantPlaces(0)
			})
		})
	}
}

// The time between two attempts passes as it is set up, and counts for the timeout of
// the run. Only then the next attempt waits for a place, which does not count.
func TestWaitingIsNotTheTimeBetweenAttempts(t *testing.T) {
	for most, want := range map[time.Duration]agentsv1.AutomationRunStatus{
		100 * time.Second: runSucceeded,
		80 * time.Second:  runFailed,
	} {
		t.Run(want.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLimited(t, quota.Limits{concurrentRuns: {Max: 1}})
				attempts := 0
				e := l.engine(agentFunc(func(ctx context.Context) (*runner.TurnResult, error) {
					if attempts++; attempts == 1 {
						time.AfterFunc(30*time.Second, func() { // the first one's place is free
							time.AfterFunc(3*time.Minute, l.occupy().Release)
						})
						return nil, errors.New("out of order")
					}
					return work(30 * time.Second)(ctx)
				}), nil)
				start := time.Now()
				policy := retries(1, time.Minute)
				policy.Timeout = durationpb.New(most)
				l.wantRun(l.fire(t.Context(), e, asks("report", policy, nil)), want)
				if took := time.Since(start); attempts != 2 || took < 3*time.Minute+30*time.Second {
					t.Errorf("%d attempts took %v", attempts, took)
				}
			})
		})
	}
}

func TestAWaitingRunStopsAtOnce(t *testing.T) {
	for name, tc := range map[string]struct{ programEnds, leaseIsLost time.Duration }{
		"when the program ends":  {time.Minute, time.Hour},
		"when its lease is lost": {time.Hour, time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLimited(t, quota.Limits{concurrentRuns: {Max: 1}})
				defer l.occupy().Release()
				ctx, cancel := context.WithCancel(t.Context())
				time.AfterFunc(tc.programEnds, cancel)
				policy := &agentsv1.AutomationPolicy{Concurrency: agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_SKIP}
				start := time.Now()
				run := l.fire(ctx, l.engine(work(0), lostLease{tc.leaseIsLost}), asks("report", policy, retries(3, 0)))
				if took := time.Since(start); took != time.Minute {
					t.Errorf("it waited %v, want until it was stopped", took)
				}
				l.wantRun(run, runCancelled)
				l.wantPlaces(1)
			})
		})
	}
}

// lostLease is a run guard whose lease does not last.
type lostLease struct{ after time.Duration }

func (g lostLease) Acquire(ctx context.Context, _ string) (context.Context, func(), bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	time.AfterFunc(g.after, cancel)
	return ctx, cancel, true, nil
}

// To its automation, a run that waits is a running one.
func TestATickWhileARunWaits(t *testing.T) {
	type policy = agentsv1.AutomationConcurrencyPolicy
	for concurrency, want := range map[policy][2]agentsv1.AutomationRunStatus{
		agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_SKIP:    {runSucceeded, runSkipped},
		agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_QUEUE:   {runSucceeded, runSucceeded},
		agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_REPLACE: {runCancelled, runSucceeded},
	} {
		t.Run(concurrency.String(), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLimited(t, quota.Limits{concurrentRuns: {Max: 1}})
				time.AfterFunc(5*time.Minute, l.occupy().Release)
				e, a := l.engine(work(time.Second), nil), asks("report", &agentsv1.AutomationPolicy{Concurrency: concurrency}, nil)
				first := make(chan *agentsv1.AutomationRun, 1)
				go func() { first <- l.fire(t.Context(), e, a) }()
				time.Sleep(time.Minute)
				if stale, err := e.ReconcileStaleRuns(t.Context()); err != nil || stale != 0 {
					t.Errorf("%d runs are stale, %v", stale, err)
				}
				second := l.fire(t.Context(), e, a)
				l.wantRun(<-first, want[0])
				l.wantRun(second, want[1])
				l.wantPlaces(0)
			})
		})
	}
}

// The lease of an automation is much shorter than a run may wait.
func TestAWaitingRunKeepsItsLease(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR is required for the lease of a run")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() { _ = rdb.Close() })
	l := newLimited(t, quota.Limits{concurrentRuns: {Max: 1}})
	defer l.occupy().Release()
	a := asks(uuid.NewString(), &agentsv1.AutomationPolicy{Concurrency: agentsv1.AutomationConcurrencyPolicy_AUTOMATION_CONCURRENCY_POLICY_SKIP}, nil)
	pod := func() *Engine {
		return l.engine(work(0), redislease.NewGuard(rdb, uuid.NewString(), time.Second))
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := make(chan *agentsv1.AutomationRun, 1)
	go func() { first <- l.fire(ctx, pod(), a) }()
	time.Sleep(2 * time.Second)
	second := l.fire(t.Context(), pod(), a)
	l.wantRun(second, runSkipped)
	if !strings.Contains(second.GetError(), "another instance") {
		t.Errorf("error = %q", second.GetError())
	}
	cancel()
	l.wantRun(<-first, runCancelled)
}

func TestThePlaceIsFreeAfterAnAttempt(t *testing.T) {
	question := &runner.TurnResult{Output: "Publish?", Pending: []runner.PendingInput{{InterruptID: "1", Question: "Publish?"}}}
	for name, tc := range map[string]struct {
		agent agentFunc
		want  agentsv1.AutomationRunStatus
	}{
		"that succeeded":     {work(time.Second), runSucceeded},
		"that failed":        {func(context.Context) (*runner.TurnResult, error) { return nil, errors.New("out of order") }, runFailed},
		"that took too long": {work(time.Hour), runFailed},
		"that paused":        {func(context.Context) (*runner.TurnResult, error) { return question, nil }, runWaiting},
		"that was cancelled": {func(context.Context) (*runner.TurnResult, error) { return nil, context.Canceled }, runCancelled},
		"that panicked":      {func(context.Context) (*runner.TurnResult, error) { panic("out of order") }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l := newLimited(t, quota.Limits{concurrentRuns: {Max: 1}})
				e := l.engine(agentFunc(func(ctx context.Context) (*runner.TurnResult, error) {
					l.wantPlaces(1)
					return tc.agent(ctx)
				}), nil)
				func() {
					defer func() {
						if r := recover(); (r != nil) != (tc.want == 0) {
							t.Errorf("panic: %v", r)
						}
					}()
					l.wantRun(l.fire(t.Context(), e, asks("report", nil, timeout(time.Minute))), tc.want)
				}()
				l.wantPlaces(0)
			})
		})
	}
}

func TestStepsWithoutAnAgentNeedNoPlace(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimited(t, quota.Limits{concurrentRuns: {Max: 0}, runsPerDay: {Max: 0}})
		a := &agentsv1.Automation{Name: "ping", Enabled: true, WorkspaceId: "ws1", Steps: []*agentsv1.AutomationStep{{
			Name: "ping", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
			CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://example.test/hook"},
		}}}
		start := time.Now()
		l.wantRun(l.fire(t.Context(), l.engine(nil, nil), a), runSucceeded)
		if took := time.Since(start); took != 0 {
			t.Errorf("it waited %v", took)
		}
	})
}

// With the real runner: the run has one place and no more, holds none while it waits
// for a person, and can still be answered after a limit refused an answer.
func TestARefusedAnswerLeavesTheRunWaiting(t *testing.T) {
	l := newLimited(t, quota.Limits{concurrentRuns: {Max: 1}, runsPerDay: {Max: 1}})
	backend := openaifake.New(t)
	backend.Answer("writer", "published")
	svc, err := runner.NewService(t.Context(), []agentsv1.Agent{
		{
			Name: "approval", AgentId: "approval", WorkspaceId: "ws1", Type: agentsv1.AgentType_AGENT_TYPE_WORKFLOW, ChildAgentIds: []string{"publish"},
			Config: &agentsv1.AgentConfig{Workflow: &agentsv1.WorkflowConfig{
				Nodes: []*agentsv1.WorkflowNode{
					{Name: "ask", Kind: agentsv1.WorkflowNodeKind_WORKFLOW_NODE_KIND_HUMAN_INPUT, Question: "Publish?"},
					{Name: "publish", Kind: agentsv1.WorkflowNodeKind_WORKFLOW_NODE_KIND_AGENT, AgentId: "publish"},
				},
				Edges: []*agentsv1.WorkflowEdge{{From: "START", To: "ask"}, {From: "ask", To: "publish"}},
			}},
		},
		{Name: "publish", AgentId: "publish", WorkspaceId: "ws1", Config: &agentsv1.AgentConfig{Model: "writer"}},
	}, []agentsv1.ModelProvider{{WorkspaceId: "ws1", Name: "fake", Type: "openai", BaseUrl: backend.URL(), Models: []*agentsv1.ModelConfig{{Name: "writer"}}}},
		nil, nil, nil, nil, session.InMemoryService(), nil, nil, adkrunner.PluginConfig{})
	if err != nil {
		t.Fatal(err)
	}
	svc.SetInvocationRecorder(l.agentRuns)
	svc.SetAdmission(l.gate)
	e := l.engine(svc, nil)
	svc.AddTurnListener(e.HandleTurn)

	run := l.fire(t.Context(), e, asks("report", nil, nil))
	l.wantRun(run, runWaiting)
	l.wantPlaces(0)

	answer := func() error {
		_, err := svc.RunTurn(t.Context(), run.GetAgentName(), []*genai.Part{genai.NewPartFromText("yes")}, "", &agentsv1.ContextInfo{
			ChannelName: run.GetSessionAppName(), UserId: run.GetSessionUserId(), SessionId: run.GetSessionId(), WorkspaceId: "ws1",
		}, nil, nil)
		return err
	}
	other, err := admission.New(quotamemory.New(), l.agentRuns, l.slots).Admit(t.Context(), "ws1", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := answer(); !quota.Exceeded(err, concurrentRuns) {
		t.Errorf("an answer without a place = %v", err)
	}
	l.wantRun(run, runWaiting)
	other.Release()
	if err := answer(); err != nil { // although the runs of 24 hours are used up
		t.Errorf("the answer = %v", err)
	}
	l.wantRun(run, runSucceeded)
}
