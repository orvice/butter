package plane

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/eventqueue"
	"go.orx.me/apps/butter/internal/repo/invocation"
	invocationmem "go.orx.me/apps/butter/internal/repo/invocation/memory"
	processingmem "go.orx.me/apps/butter/internal/repo/planeprocessing/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/runtime/runner"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	concurrentRuns = agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS
	runsPerDay     = agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY
)

type postedActivity struct {
	Type    string `json:"type"`
	Content struct {
		Body string `json:"body"`
	} `json:"content"`
}

// limitedFixture is a worker on real Redis with the real runner behind a gate. Only
// storage, the agent and Plane's HTTP API are test doubles.
type limitedFixture struct {
	queue       *StreamQueue
	base        *Event
	worker      *Worker
	records     *processingmem.Store
	invocations *invocationmem.Store
	limits      *quotamemory.Store
	gate        *admission.Gate

	status int // what Plane answers
	posted []postedActivity
	runs   int
	runErr error
}

func newLimitedFixture(t *testing.T) *limitedFixture {
	t.Helper()
	f := &limitedFixture{records: processingmem.New(), invocations: invocationmem.New(), limits: quotamemory.New(), status: http.StatusCreated}
	f.queue, f.base = planeQueueFixture(t)
	plain, _, app := invocationProcessor(t, func(agent.InvocationContext) (string, error) {
		f.runs++
		return "answer", f.runErr
	}, f.invocations)
	f.base.WorkspaceID, f.base.AgentID = "ws", app.GetAgentId()
	f.gate = admission.New(f.limits, f.invocations, admission.NewMemory(time.Minute))
	plain.runner.(*runner.Service).SetAdmission(f.gate)

	client := NewActivityHTTPClient("https://plane.invalid", &http.Client{Transport: activityRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/v1/workspaces/"+f.base.PlaneWorkspaceID+"/runs/"+f.base.AgentRunID+"/activities/" {
			t.Errorf("the activity went to %s", r.URL.Path)
		}
		var a postedActivity
		if err := json.UnmarshalRead(r.Body, &a); err != nil {
			t.Error(err)
		}
		f.posted = append(f.posted, a)
		return &http.Response{StatusCode: f.status, Body: io.NopCloser(strings.NewReader(`{"id":"created"}`))}, nil
	})}, func(context.Context, string, string, string) (string, error) { return "token", nil }, nil)
	p := batchProcessor(f.queue, plain.runner, f.records, "pod")
	p.publisher = NewDurablePublisher(ActivityReplyPublisher{Client: client}, NewMemoryDeliveryStore())
	p.publisher.(*DurablePublisher).observe = p.deliveryProjection
	p.invocations = f.invocations
	app.InboundEnabled = true
	f.worker = NewWorker(f.queue, p, &planeTestResolver{app: app}, "pod")
	return f
}

// useUp limits resource to one and takes that one.
func (f *limitedFixture) useUp(t *testing.T, resource agentsv1.QuotaResource) {
	t.Helper()
	if _, err := f.limits.Change(t.Context(), "", quota.Limits{resource: {Max: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	if resource == concurrentRuns {
		other, err := f.gate.Admit(t.Context(), "ws", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(other.Release)
	} else if err := f.invocations.Save(t.Context(), &agentsv1.Invocation{Id: "earlier", WorkspaceId: "ws", StartedAt: timestamppb.Now()}); err != nil {
		t.Fatal(err)
	}
}

func (f *limitedFixture) makeRoom(t *testing.T) {
	t.Helper()
	if _, err := f.limits.Change(t.Context(), "", nil, []agentsv1.QuotaResource{concurrentRuns, runsPerDay}); err != nil {
		t.Fatal(err)
	}
}

// prompt sends messages of the discussion and has the worker handle them.
func (f *limitedFixture) prompt(t *testing.T, ids ...string) []eventqueue.Entry {
	t.Helper()
	for _, id := range ids {
		e := *f.base
		e.ActivityID, e.Prompt = id, "do "+id
		if _, err := f.queue.Accept(t.Context(), &e); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := f.queue.Read(t.Context(), "pod", int64(len(ids)), time.Second)
	if err != nil || len(entries) != len(ids) {
		t.Fatalf("read %d entries, %v, want %d", len(entries), err, len(ids))
	}
	f.handle(t, entries)
	return entries
}

// handle has the worker process entries, all of which it has to acknowledge.
func (f *limitedFixture) handle(t *testing.T, entries []eventqueue.Entry) {
	t.Helper()
	for _, entry := range entries {
		f.worker.processEntry(t.Context(), f.queue.inner, entry)
	}
	if pending, err := f.queue.client.XPending(t.Context(), StreamKey, ConsumerGroup).Result(); err != nil || pending.Count != 0 {
		t.Errorf("%+v, %v left in the queue, want everything acknowledged", pending, err)
	}
}

func (f *limitedFixture) record(t *testing.T, activityID string) *agentsv1.PlaneProcessingRecord {
	t.Helper()
	row, err := f.records.FindByEvent(t.Context(), &agentsv1.PlaneProcessingRecord{WorkspaceId: "ws", AppId: f.base.AppID,
		InstallationId: f.base.InstallationID, RunId: f.base.AgentRunID, ActivityId: activityID, EventAction: f.base.Action})
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func (f *limitedFixture) invocationCount(t *testing.T) int {
	t.Helper()
	rows, _, _, err := f.invocations.List(t.Context(), invocation.ListFilter{WorkspaceID: "ws"}, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	return len(rows)
}

func TestALimitOnRunsIsAnsweredInTheDiscussionAndThePromptsNeverRun(t *testing.T) {
	for resource, reason := range map[agentsv1.QuotaResource]string{
		concurrentRuns: "limit reached: at most 1 agent runs at the same time per workspace, and 1 are in use",
		runsPerDay:     "limit reached: at most 1 agent runs in 24 hours per workspace, and 1 are in use",
	} {
		t.Run(resource.String(), func(t *testing.T) {
			f := newLimitedFixture(t)
			f.useUp(t, resource)
			before := f.invocationCount(t)
			refused := f.prompt(t, "first", "second")
			if len(f.posted) != 1 || f.posted[0].Type != "response" {
				t.Fatalf("posted %+v, want one response for both prompts", f.posted)
			}
			if body := f.posted[0].Content.Body; !strings.Contains(body, "Not run") || !strings.Contains(body, reason) {
				t.Errorf("answer = %q, want that nothing ran and %q", body, reason)
			}
			check := func(when string) {
				t.Helper()
				for _, id := range []string{"first", "second"} {
					if row := f.record(t, id); row.GetStatus() != agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED ||
						row.GetFailureReason() != reason || row.GetReplyDeliveryStatus() != "delivered" {
						t.Errorf("%s: record of %s = %v, want FAILED with the reason, and the answer delivered", when, id, row)
					}
				}
				if f.runs != 0 || f.invocationCount(t) != before {
					t.Errorf("%s: %d runs and %d invocations, want 0 and %d", when, f.runs, f.invocationCount(t), before)
				}
			}
			check("after the refusal")

			f.makeRoom(t)
			f.handle(t, refused)
			if len(f.posted) != 1 {
				t.Errorf("the redelivery posted %+v", f.posted[1:])
			}
			check("after the redelivery")

			// The refused prompts do not hold up the next one.
			f.prompt(t, "third")
			if f.runs != 1 || len(f.posted) != 2 || f.posted[1].Content.Body != "answer" {
				t.Errorf("%d runs, posted %+v, want the next prompt answered", f.runs, f.posted)
			}
		})
	}
}

func TestAnUndeliveredRefusalIsSentByTheRecovery(t *testing.T) {
	f := newLimitedFixture(t)
	f.useUp(t, runsPerDay)
	f.status = http.StatusTooManyRequests
	f.prompt(t, "first")
	row := f.record(t, "first")
	if row.GetStatus() != agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED || row.GetReplyDeliveryStatus() != string(DeliveryRetryable) {
		t.Fatalf("record = %v, want FAILED and the answer to be sent again", row)
	}

	f.makeRoom(t)
	f.status = http.StatusCreated
	if err := f.worker.processor.publisher.(*DurablePublisher).Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(f.posted) != 2 || f.posted[1] != f.posted[0] || f.runs != 0 {
		t.Errorf("posted %+v with %d runs, want the same answer again and no run", f.posted, f.runs)
	}
	if got := f.record(t, "first").GetReplyDeliveryStatus(); got != "delivered" {
		t.Errorf("the answer is %s, want delivered", got)
	}
}

// Whether other failures are told to the discussion is not decided here.
func TestOtherFailuresAreStillNotAnswered(t *testing.T) {
	f := newLimitedFixture(t)
	f.runErr = errors.New("box failed")
	f.prompt(t, "first")
	if row := f.record(t, "first"); row.GetStatus() != agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED || !strings.Contains(row.GetFailureReason(), "box failed") {
		t.Errorf("record = %v, want FAILED with the reason", row)
	}
	if len(f.posted) != 0 || f.runs != 1 || f.invocationCount(t) != 1 {
		t.Errorf("posted %+v, %d runs, %d invocations, want nothing posted and one run", f.posted, f.runs, f.invocationCount(t))
	}
}

// The holder of a run that was perhaps refused is gone, so the run is recorded as
// uncertain. Nothing started for certain, so nothing counts.
func TestARunWithoutAHolderDoesNotCount(t *testing.T) {
	f := newLimitedFixture(t)
	e := *f.base
	e.ActivityID = "first"
	if _, err := f.queue.Accept(t.Context(), &e); err != nil {
		t.Fatal(err)
	}
	entries, err := f.queue.Read(t.Context(), "pod", 1, time.Second)
	if err != nil || len(entries) != 1 {
		t.Fatalf("read %v, %v", entries, err)
	}
	control, batch := NewRedisRunControl(f.queue.client), e
	batch.Members = []*Event{&e}
	if err := errors.Join(control.Begin(t.Context(), &batch, "holder"), control.StartBatch(t.Context(), &batch, "holder")); err != nil {
		t.Fatal(err)
	}
	f.queue.client.Del(t.Context(), controlKey(&e)) // its lease ran out

	f.handle(t, entries)
	if got := f.record(t, "first").GetStatus(); got != agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_FAILED_UNCERTAIN {
		t.Errorf("status = %s, want FAILED_UNCERTAIN", got)
	}
	if n, err := f.invocations.CountStartedSince(t.Context(), "ws", time.Time{}); err != nil || f.invocationCount(t) != 1 || n["ws"] != 0 {
		t.Errorf("%d invocations, %v count, %v, want one that does not count", f.invocationCount(t), n, err)
	}
}
