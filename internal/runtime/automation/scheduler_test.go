package automation

import (
	"context"
	"sync"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/redislease"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestSchedulerRegistersEnabledScheduleAutomations(t *testing.T) {
	ctx := context.Background()
	defRepo := NewMemoryDefinitionRepo()
	runRepo := NewMemoryRunRepo()
	stepRepo := NewMemoryStepRunRepo()
	engine := NewEngine(defRepo, runRepo, stepRepo, EngineOptions{})
	enabled := scheduleAutomation("enabled", true)
	disabled := scheduleAutomation("disabled", false)
	manual := &agentsv1.Automation{
		Name:        "manual",
		Enabled:     true,
		WorkspaceId: "ws1",
		Trigger:     &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL},
	}
	for _, a := range []*agentsv1.Automation{enabled, disabled, manual} {
		if err := defRepo.Create(ctx, a); err != nil {
			t.Fatalf("Create(%s): %v", a.GetName(), err)
		}
	}

	scheduler, err := NewScheduler(ctx, defRepo, engine)
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	defer scheduler.Stop()
	if len(scheduler.entries) != 1 {
		t.Fatalf("entry count = %d, want 1", len(scheduler.entries))
	}
	if _, ok := scheduler.entries[automationID("ws1", "enabled")]; !ok {
		t.Fatal("enabled schedule automation was not registered")
	}
}

func TestSchedulerRescheduleAndUnregister(t *testing.T) {
	ctx := context.Background()
	defRepo := NewMemoryDefinitionRepo()
	scheduler, err := NewScheduler(ctx, defRepo, NewEngine(defRepo, NewMemoryRunRepo(), NewMemoryStepRunRepo(), EngineOptions{}))
	if err != nil {
		t.Fatalf("NewScheduler: %v", err)
	}
	defer scheduler.Stop()

	a := scheduleAutomation("daily", true)
	if err := scheduler.Reschedule(a); err != nil {
		t.Fatalf("Reschedule enabled: %v", err)
	}
	if len(scheduler.entries) != 1 {
		t.Fatalf("entry count after enable = %d, want 1", len(scheduler.entries))
	}
	a.Enabled = false
	if err := scheduler.Reschedule(a); err != nil {
		t.Fatalf("Reschedule disabled: %v", err)
	}
	if len(scheduler.entries) != 0 {
		t.Fatalf("entry count after disable = %d, want 0", len(scheduler.entries))
	}
}

func scheduleAutomation(name string, enabled bool) *agentsv1.Automation {
	return &agentsv1.Automation{
		Name:        name,
		Enabled:     enabled,
		WorkspaceId: "ws1",
		Trigger: &agentsv1.AutomationTrigger{
			Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
			Schedule: &agentsv1.AutomationScheduleTrigger{
				Schedule: "@daily",
				Timezone: "UTC",
			},
		},
		Steps: []*agentsv1.AutomationStep{
			{Name: "noop", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK, CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://example.test"}},
		},
	}
}

func TestSchedulerRefreshesScheduleSavedByAnotherInstance(t *testing.T) {
	repo := NewMemoryDefinitionRepo()
	a := scheduleAutomation("daily", true)
	if err := repo.Create(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	scheduler, err := NewScheduler(t.Context(), repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Stop()

	key := automationID(a.GetWorkspaceId(), a.GetName())
	original := scheduler.entries[key]
	a.Trigger.Schedule.Schedule = "0 12 * * *"
	if err := repo.Update(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.refreshSchedules(t.Context()); err != nil {
		t.Fatal(err)
	}
	updated := scheduler.entries[key]
	if updated.id == original.id || updated.config.expression != a.Trigger.Schedule.Schedule {
		t.Fatalf("scheduler entry = %+v, original = %+v", updated, original)
	}
	if err := scheduler.refreshSchedules(t.Context()); err != nil {
		t.Fatal(err)
	}
	if scheduler.entries[key] != updated {
		t.Fatal("refresh replaced an unchanged schedule")
	}
	if _, err := repo.Delete(t.Context(), a.GetWorkspaceId(), a.GetName()); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.refreshSchedules(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, ok := scheduler.entries[key]; ok {
		t.Fatal("scheduler retained a deleted automation")
	}
}

type fakeLeader struct {
	mu   sync.Mutex
	held bool
}

func (l *fakeLeader) set(held bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.held = held
}

func (l *fakeLeader) Acquire(context.Context) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held, nil
}

func (l *fakeLeader) Release(context.Context) error { return nil }

// A create, reschedule, disable or delete that landed on another Pod reaches
// the persisted definitions; only the leader turns them into cron entries, and
// it does so without being called by that Pod.
func TestLeaderReconcilesDefinitionsWrittenByAnotherPod(t *testing.T) {
	repo := NewMemoryDefinitionRepo()
	scheduler, err := NewScheduler(t.Context(), repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer scheduler.Stop()
	leader := &fakeLeader{}
	scheduler.SetLeader(leader)
	scheduler.Start()

	// Written by "another Pod": the scheduler is never told.
	a := scheduleAutomation("daily", true)
	if err := repo.Create(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	key := automationID(a.GetWorkspaceId(), a.GetName())

	// A follower does not reconcile.
	scheduler.reconcileIfLeader()
	if _, ok := scheduler.entries[key]; ok {
		t.Fatal("a follower registered a schedule")
	}

	// Taking over leadership reconciles at once: the new leader never runs a
	// stale plan.
	leader.set(true)
	scheduler.tickLeader(leader)
	original, ok := scheduler.entries[key]
	if !ok {
		t.Fatal("the new leader did not register the persisted schedule")
	}

	// Reschedule from the other Pod.
	a.Trigger.Schedule.Schedule = "0 12 * * *"
	if err := repo.Update(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	scheduler.reconcileIfLeader()
	rescheduled := scheduler.entries[key]
	if rescheduled.id == original.id || rescheduled.config.expression != "0 12 * * *" {
		t.Fatalf("schedule not rescheduled: %+v (was %+v)", rescheduled, original)
	}

	// Disable from the other Pod.
	a.Enabled = false
	if err := repo.Update(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	scheduler.reconcileIfLeader()
	if _, ok := scheduler.entries[key]; ok {
		t.Fatal("a disabled automation is still scheduled")
	}

	// Delete from the other Pod.
	a.Enabled = true
	if err := repo.Update(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	scheduler.reconcileIfLeader()
	if _, ok := scheduler.entries[key]; !ok {
		t.Fatal("re-enabled automation is not scheduled")
	}
	if _, err := repo.Delete(t.Context(), a.GetWorkspaceId(), a.GetName()); err != nil {
		t.Fatal(err)
	}
	scheduler.reconcileIfLeader()
	if _, ok := scheduler.entries[key]; ok {
		t.Fatal("a deleted automation is still scheduled")
	}

	// Losing the lease stops reconciling and firing.
	leader.set(false)
	scheduler.tickLeader(leader)
	if scheduler.HoldsLease() {
		t.Fatal("scheduler still holds the lease")
	}
}

// Two Pods that both register the schedule and both believe they are leader
// (a lease handover) still run each scheduled tick once.
func TestScheduledTickRunsOnceAcrossPods(t *testing.T) {
	repo := NewMemoryDefinitionRepo()
	runRepo := NewMemoryRunRepo()
	stepRepo := NewMemoryStepRunRepo()
	runnerSvc := &engineRunner{outputs: []string{"ok"}}
	engine := NewEngine(repo, runRepo, stepRepo, EngineOptions{Runner: runnerSvc})

	a := scheduleAutomation("every-second", true)
	a.Trigger.Schedule.Schedule = "@every 1s"
	a.Steps = []*agentsv1.AutomationStep{
		{Name: "ask", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_INVOKE_AGENT, InvokeAgent: &agentsv1.AutomationInvokeAgentStep{AgentId: "agent1-id", Input: "go"}},
	}
	if err := repo.Create(t.Context(), a); err != nil {
		t.Fatal(err)
	}

	claimer := redislease.NewMemoryClaimer()
	var schedulers []*Scheduler
	for range 2 {
		s, err := NewScheduler(t.Context(), repo, engine)
		if err != nil {
			t.Fatal(err)
		}
		s.SetFireClaimer(claimer)
		s.Start()
		schedulers = append(schedulers, s)
	}
	defer func() {
		for _, s := range schedulers {
			s.Stop()
		}
	}()

	time.Sleep(3500 * time.Millisecond)
	runs, _, err := runRepo.List(t.Context(), "ws1", "every-second", 100, "")
	if err != nil {
		t.Fatal(err)
	}
	// ~3 ticks; two unclaimed schedulers would have produced ~6.
	if len(runs) == 0 || len(runs) > 4 {
		t.Fatalf("runs = %d over ~3 ticks, want each tick executed once", len(runs))
	}
}
