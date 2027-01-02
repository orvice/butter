package linear

// Limit tests (ADR-0024): a message that a limit of its workspace keeps from
// running is answered in its session, and never runs later by itself.

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/linearapi"
	"go.orx.me/apps/butter/internal/linearapi/lineartest"
	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	linearprocessingmemory "go.orx.me/apps/butter/internal/repo/linearprocessing/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/runtime/runner"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	concurrentRuns = agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS
	runsPerDay     = agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY

	succeeded = agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_SUCCEEDED
)

// limitedFixture has the real runner behind a gate, and a worker in front.
type limitedFixture struct {
	*orchestratorFixture
	records *linearprocessingmemory.Store
	pi      *linearPiClient
	queue   *scriptedQueue
	worker  *Worker
	limits  *quotamemory.Store
	runs    *invocationmemory.Store
	gate    *admission.Gate
}

func newLimitedFixture(t *testing.T, resource agentsv1.QuotaResource) *limitedFixture {
	t.Helper()
	fx, records := newRecoveryFixture(t)
	l := &limitedFixture{
		orchestratorFixture: fx, records: records, pi: &linearPiClient{}, queue: &scriptedQueue{},
		limits: quotamemory.New(), runs: invocationmemory.New(),
	}
	if _, err := l.limits.Change(t.Context(), "", quota.Limits{resource: {Max: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	l.gate = admission.New(l.limits, l.runs, admission.NewMemory(time.Minute))
	agents := piRunner(t, l.pi)
	agents.SetInvocationRecorder(l.runs)
	agents.SetAdmission(l.gate)
	fx.orch.runner = agents
	l.worker = NewWorker(l.queue, fx.orch, "pod-a", 1)
	return l
}

// useUp takes what the limit allows.
func (fx *limitedFixture) useUp(t *testing.T, resource agentsv1.QuotaResource) {
	t.Helper()
	if resource == concurrentRuns {
		other, err := fx.gate.Admit(t.Context(), "ws-a", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(other.Release)
	} else if err := fx.runs.Save(t.Context(), &agentsv1.Invocation{Id: "earlier", WorkspaceId: "ws-a", StartedAt: timestamppb.Now()}); err != nil {
		t.Fatal(err)
	}
}

func (fx *limitedFixture) makeRoom(t *testing.T) {
	t.Helper()
	if _, err := fx.limits.Change(t.Context(), "", nil, []agentsv1.QuotaResource{concurrentRuns, runsPerDay}); err != nil {
		t.Fatal(err)
	}
}

func (fx *limitedFixture) submitted() int {
	_, submits, _ := fx.pi.snapshot()
	return len(submits)
}

// counted is what counts for the limit of 24 hours.
func (fx *limitedFixture) counted(t *testing.T) int64 {
	t.Helper()
	n, err := fx.runs.CountStartedSince(t.Context(), "ws-a", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return n["ws-a"]
}

func TestALimitOnRunsIsAnsweredInTheSessionAndTheMessageNeverRuns(t *testing.T) {
	for resource, reason := range map[agentsv1.QuotaResource]string{
		concurrentRuns: "at most 1 agent runs at the same time per workspace, and 1 are in use",
		runsPerDay:     "at most 1 agent runs in 24 hours per workspace, and 1 are in use",
	} {
		t.Run(resource.String(), func(t *testing.T) {
			fx := newLimitedFixture(t, resource)
			fx.useUp(t, resource)
			before := fx.counted(t)
			delivery := Delivery{ID: "1-0", Event: fx.event(ActionCreated)}
			fx.worker.processOne(t.Context(), delivery)
			if acked := fx.queue.ackedIDs(); len(acked) != 1 {
				t.Fatalf("acknowledged %v, want the refused event", acked)
			}
			acts := fx.linear.Activities()
			last := acts[len(acts)-1]
			if got := strings.Join(activityTypes(acts), ","); got != "thought,error" || last.AgentSessionID != "session-1" {
				t.Fatalf("activities = %+v, want the reason after the acknowledgement", acts)
			}
			if !strings.Contains(last.Body, "Not run") || !strings.Contains(last.Body, reason) {
				t.Errorf("answer = %q, want that nothing ran and %q", last.Body, reason)
			}
			record := onlyRecord(t, fx.records)
			if record.GetStatus() != succeeded || !record.GetDelivered() || record.GetDeadLettered() || record.GetError() != "" || record.GetOutput() != last.Body {
				t.Errorf("record = %+v, want it answered with the reason", record)
			}
			if record.GetInvocationId() != "" {
				t.Errorf("the record names the invocation %s, which does not exist", record.GetInvocationId())
			}

			fx.makeRoom(t)
			fx.worker.processOne(t.Context(), delivery)
			if acked := fx.queue.ackedIDs(); len(acked) != 2 {
				t.Errorf("acknowledged %v, want the redelivery, too", acked)
			}
			if n := len(fx.linear.Activities()); n != len(acts) || fx.submitted() != 0 || fx.counted(t) != before {
				t.Errorf("after the redelivery: %d activities, %d runs, %d of them counted", n, fx.submitted(), fx.counted(t))
			}

			// The session goes on, with the context that the first message had.
			fx.handle(t, fx.prompted("try again"))
			if _, submits, _ := fx.pi.snapshot(); len(submits) != 1 || !strings.HasPrefix(submits[0].GetMessage(), "Linear context:") {
				t.Errorf("runs after there is room = %+v, want one with the context", submits)
			}
		})
	}
}

// Messages that waited for a run are answered together, by one activity that can be
// sent again.
func TestQueuedMessagesAreRefusedTogether(t *testing.T) {
	fx := newLimitedFixture(t, runsPerDay)
	fx.pi.hold, fx.pi.submitted = make(chan struct{}), make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() { done <- fx.orch.Handle(t.Context(), fx.event(ActionCreated)) }()
	select {
	case <-fx.pi.submitted:
	case <-time.After(3 * time.Second):
		t.Fatal("the first run never started")
	}
	for _, text := range []string{"one", "two"} {
		fx.handle(t, fx.prompted(text))
	}
	fx.linear.OnActivity(func(a lineartest.Activity) *lineartest.Failure {
		if a.Type == linearapi.ActivityError {
			return &lineartest.Failure{Status: 502}
		}
		return nil
	})
	close(fx.pi.hold)
	if err := <-done; err != nil {
		t.Fatalf("Handle = %v", err)
	}
	if got := recordFor(t, fx.records, "d-created").GetStatus(); got != succeeded {
		t.Errorf("the run before them = %s, want SUCCEEDED", got)
	}
	for _, id := range []string{"d-one", "d-two"} {
		if r := recordFor(t, fx.records, id); r.GetStatus() != agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_FAILED || !strings.Contains(r.GetOutput(), "Not run") || r.GetDeadLettered() {
			t.Fatalf("%s = %+v, want the undelivered answer kept", id, r)
		}
	}

	fx.linear.OnActivity(nil)
	before := len(fx.linear.Activities())
	if _, err := fx.orch.Resend(t.Context(), "ws-a", recordFor(t, fx.records, "d-two").GetId()); err != nil {
		t.Fatalf("Resend = %v", err)
	}
	if posted := fx.linear.Activities()[before:]; len(posted) != 1 || posted[0].Type != linearapi.ActivityError || !strings.Contains(posted[0].Body, "Not run") {
		t.Errorf("posted %+v, want the answer once", posted)
	}
	for _, id := range []string{"d-one", "d-two"} {
		if got := recordFor(t, fx.records, id).GetStatus(); got != succeeded {
			t.Errorf("%s = %s, want SUCCEEDED", id, got)
		}
	}
	if fx.submitted() != 1 {
		t.Errorf("%d runs, want only the first", fx.submitted())
	}
}

func TestAStopComesBeforeARefusal(t *testing.T) {
	fx, records := newRecoveryFixture(t)
	fx.runner.err = &quota.ExceededError{Resource: concurrentRuns, Used: 1, Max: 1}
	fx.runner.emit = func(runner.EventCallback, runner.CompactionCallback) {
		if err := fx.otherPod(t).Handle(t.Context(), fx.stopEvent()); err != nil {
			t.Errorf("Handle(stop) = %v", err)
		}
	}
	fx.handle(t, fx.event(ActionCreated))
	acts := fx.linear.Activities()
	if got := strings.Join(activityTypes(acts), ","); got != "thought,response" || !strings.Contains(acts[1].Body, "Stopped") {
		t.Fatalf("activities = %+v, want only the stop confirmed", acts)
	}
	if got := recordFor(t, records, "d-created").GetStatus(); got != agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_CANCELLED {
		t.Errorf("status = %s, want CANCELLED", got)
	}
}
