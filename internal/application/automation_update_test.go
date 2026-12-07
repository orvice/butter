package application

import (
	"sync"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func scheduledAutomation(name, expr string) *agentsv1.Automation {
	a := validAutomation(name)
	a.Trigger = &agentsv1.AutomationTrigger{
		Type:     agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
		Schedule: &agentsv1.AutomationScheduleTrigger{Schedule: expr, Timezone: "UTC"},
	}
	a.Delivery = &agentsv1.AutomationDelivery{
		Type:            agentsv1.AutomationDeliveryType_AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP,
		NotifyGroupName: "ops",
	}
	a.NotifyOn = agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_FAILURE
	return a
}

func mask(paths ...string) *fieldmaskpb.FieldMask { return &fieldmaskpb.FieldMask{Paths: paths} }

func TestAutomationUpdatePartialPreservesOtherFields(t *testing.T) {
	svc, _, _, _, _ := newAutomationTestService()
	ctx := testCtx()
	created, err := svc.CreateAutomation(ctx, connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: scheduledAutomation("daily", "0 9 * * *")}))
	if err != nil {
		t.Fatal(err)
	}
	if created.Msg.GetAutomation().GetVersion() == "" {
		t.Fatal("created automation has no version")
	}

	// A toggle names only `enabled`: steps, trigger, delivery stay.
	resp, err := svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{
		Automation:      &agentsv1.Automation{Name: "daily", Enabled: false},
		ExpectedVersion: created.Msg.GetAutomation().GetVersion(),
		UpdateMask:      mask("enabled"),
	}))
	if err != nil {
		t.Fatalf("toggle: %v", err)
	}
	got := resp.Msg.GetAutomation()
	if got.GetEnabled() {
		t.Fatal("enabled not cleared")
	}
	if got.GetTrigger().GetSchedule().GetSchedule() != "0 9 * * *" ||
		len(got.GetSteps()) != 1 ||
		got.GetDelivery().GetNotifyGroupName() != "ops" ||
		got.GetNotifyOn() != agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_FAILURE {
		t.Fatalf("toggle changed other fields: %v", got)
	}
	if got.GetVersion() == "" || got.GetVersion() == created.Msg.GetAutomation().GetVersion() {
		t.Fatalf("version did not advance: %q", got.GetVersion())
	}

	// Reschedule only: delivery and enabled state stay.
	resp, err = svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{
		Automation: &agentsv1.Automation{Name: "daily", Trigger: &agentsv1.AutomationTrigger{
			Type:     agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
			Schedule: &agentsv1.AutomationScheduleTrigger{Schedule: "0 12 * * *", Timezone: "Asia/Shanghai"},
		}},
		UpdateMask: mask("trigger"),
	}))
	if err != nil {
		t.Fatalf("reschedule: %v", err)
	}
	got = resp.Msg.GetAutomation()
	if got.GetTrigger().GetSchedule().GetSchedule() != "0 12 * * *" || got.GetEnabled() || got.GetDelivery().GetNotifyGroupName() != "ops" {
		t.Fatalf("reschedule result wrong: %v", got)
	}

	// The persisted definition matches what was returned.
	read, err := svc.GetAutomation(ctx, connect.NewRequest(&agentsv1.GetAutomationRequest{Name: "daily"}))
	if err != nil {
		t.Fatal(err)
	}
	if read.Msg.GetAutomation().GetVersion() != got.GetVersion() {
		t.Fatalf("stored version %q != returned %q", read.Msg.GetAutomation().GetVersion(), got.GetVersion())
	}
}

func TestAutomationUpdateStaleVersionConflicts(t *testing.T) {
	svc, defRepo, _, _, _ := newAutomationTestService()
	ctx := testCtx()
	created, err := svc.CreateAutomation(ctx, connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: scheduledAutomation("daily", "0 9 * * *")}))
	if err != nil {
		t.Fatal(err)
	}
	stale := created.Msg.GetAutomation().GetVersion()

	// Another writer (MCP, another tab) reschedules first.
	if _, err := svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{
		Automation: &agentsv1.Automation{Name: "daily", Trigger: &agentsv1.AutomationTrigger{
			Type:     agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
			Schedule: &agentsv1.AutomationScheduleTrigger{Schedule: "0 6 * * *", Timezone: "UTC"},
		}},
		ExpectedVersion: stale,
		UpdateMask:      mask("trigger"),
	})); err != nil {
		t.Fatal(err)
	}

	_, err = svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{
		Automation:      &agentsv1.Automation{Name: "daily", Enabled: false},
		ExpectedVersion: stale,
		UpdateMask:      mask("enabled"),
	}))
	if connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale update code = %v (err %v), want Aborted", connect.CodeOf(err), err)
	}
	stored, err := defRepo.Get(ctx, wsTest, "daily")
	if err != nil {
		t.Fatal(err)
	}
	if !stored.GetEnabled() || stored.GetTrigger().GetSchedule().GetSchedule() != "0 6 * * *" {
		t.Fatalf("conflicting update changed the stored definition: %v", stored)
	}
}

func TestAutomationConcurrentPartialUpdatesKeepEveryField(t *testing.T) {
	svc, _, _, _, _ := newAutomationTestService()
	ctx := testCtx()
	if _, err := svc.CreateAutomation(ctx, connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: scheduledAutomation("daily", "0 9 * * *")})); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{
			Automation: &agentsv1.Automation{Name: "daily", Enabled: false}, UpdateMask: mask("enabled"),
		}))
		if err != nil {
			t.Errorf("toggle: %v", err)
		}
	}()
	go func() {
		defer wg.Done()
		_, err := svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{
			Automation: &agentsv1.Automation{Name: "daily", NotifyOn: agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_SUCCESS}, UpdateMask: mask("notify_on"),
		}))
		if err != nil {
			t.Errorf("notify_on: %v", err)
		}
	}()
	wg.Wait()
	read, err := svc.GetAutomation(ctx, connect.NewRequest(&agentsv1.GetAutomationRequest{Name: "daily"}))
	if err != nil {
		t.Fatal(err)
	}
	got := read.Msg.GetAutomation()
	if got.GetEnabled() || got.GetNotifyOn() != agentsv1.AutomationNotifyOn_AUTOMATION_NOTIFY_ON_SUCCESS {
		t.Fatalf("a concurrent partial update was lost: enabled=%v notify_on=%v", got.GetEnabled(), got.GetNotifyOn())
	}
}

func TestAutomationUpdateRejectsUnknownMaskPathAndInvalidSchedule(t *testing.T) {
	svc, _, _, _, _ := newAutomationTestService()
	ctx := testCtx()
	if _, err := svc.CreateAutomation(ctx, connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: scheduledAutomation("daily", "0 9 * * *")})); err != nil {
		t.Fatal(err)
	}
	_, err := svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{
		Automation: &agentsv1.Automation{Name: "daily"}, UpdateMask: mask("workspace_id"),
	}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("unknown mask path code = %v, want InvalidArgument", connect.CodeOf(err))
	}
	bad := func(expr, tz string) *agentsv1.Automation {
		return &agentsv1.Automation{Name: "daily", Trigger: &agentsv1.AutomationTrigger{
			Type:     agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE,
			Schedule: &agentsv1.AutomationScheduleTrigger{Schedule: expr, Timezone: tz},
		}}
	}
	for _, tc := range []struct{ expr, tz string }{{"not a cron", "UTC"}, {"0 9 * * *", "Mars/Olympus"}} {
		_, err := svc.UpdateAutomation(ctx, connect.NewRequest(&agentsv1.UpdateAutomationRequest{Automation: bad(tc.expr, tc.tz), UpdateMask: mask("trigger")}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("update %q/%q code = %v, want InvalidArgument", tc.expr, tc.tz, connect.CodeOf(err))
		}
		a := scheduledAutomation("other", tc.expr)
		a.Trigger.Schedule.Timezone = tc.tz
		_, err = svc.CreateAutomation(ctx, connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: a}))
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Fatalf("create %q/%q code = %v, want InvalidArgument", tc.expr, tc.tz, connect.CodeOf(err))
		}
	}
	// Nothing was stored by the failed attempts.
	list, _ := svc.ListAutomations(ctx, connect.NewRequest(&agentsv1.ListAutomationsRequest{}))
	if len(list.Msg.GetAutomations()) != 1 {
		t.Fatalf("automations = %d, want only the original", len(list.Msg.GetAutomations()))
	}
}

func TestAutomationRunNowThenRunAndStepsAreVisible(t *testing.T) {
	svc, _, _, _, _ := newAutomationTestService()
	ctx := testCtx()
	if _, err := svc.CreateAutomation(ctx, connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: validAutomation("manual")})); err != nil {
		t.Fatal(err)
	}
	resp, err := svc.RunAutomationNow(ctx, connect.NewRequest(&agentsv1.RunAutomationNowRequest{Name: "manual"}))
	if err != nil {
		t.Fatal(err)
	}
	runID := resp.Msg.GetRun().GetId()
	if runID == "" {
		t.Fatal("run-now returned no run id")
	}
	run := waitForTerminalRun(t, svc, ctx, runID)
	if run.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SUCCEEDED {
		t.Fatalf("status = %s", run.GetStatus())
	}
	steps, err := svc.ListAutomationStepRuns(ctx, connect.NewRequest(&agentsv1.ListAutomationStepRunsRequest{RunId: runID}))
	if err != nil {
		t.Fatal(err)
	}
	if len(steps.Msg.GetStepRuns()) != 1 || steps.Msg.GetStepRuns()[0].GetStepName() != "invoke" {
		t.Fatalf("steps = %v", steps.Msg.GetStepRuns())
	}
	list, err := svc.ListAutomationRuns(ctx, connect.NewRequest(&agentsv1.ListAutomationRunsRequest{AutomationName: "manual"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Msg.GetRuns()) != 1 || list.Msg.GetRuns()[0].GetId() != runID {
		t.Fatalf("history does not show the same run id %s", runID)
	}
}
