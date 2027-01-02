package http

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/application"
	"go.orx.me/apps/butter/internal/repo/invocation"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	wsctx "go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// The limits on the runs of a workspace (BUTTER-35, ADR-0024), through the HTTP
// contract with a real runner. The other entry points are in internal/app.

const (
	concurrentRuns = agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS
	runsPerDay     = agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY
)

// limitedHarness is a detachHarness with limits, whose handler and runner ask
// one gate, as in production. It serves the card agent and the approval workflow.
type limitedHarness struct {
	*detachHarness
	limits *quotamemory.Store
	slots  *admission.Memory
}

func newLimitedHarness(t *testing.T) *limitedHarness {
	t.Helper()
	l := &limitedHarness{detachHarness: newDetachHarness(t), limits: quotamemory.New(), slots: admission.NewMemory(time.Minute)}
	l.providers[0].Models = append(l.providers[0].Models, &agentsv1.ModelConfig{Name: "drafter"}, &agentsv1.ModelConfig{Name: "publisher"})
	l.reload(append(approvalWorkflow(deployForm()), cardAgent()))
	l.echoModels("card-model", "drafter", "publisher")
	gate := admission.New(l.limits, l.invocations, l.slots)
	l.runner.SetAdmission(gate)
	l.handler.SetAdmission(gate)
	return l
}

func (l *limitedHarness) limit(resource agentsv1.QuotaResource, most int) {
	l.t.Helper()
	if _, err := l.limits.Change(l.t.Context(), "", quota.Limits{resource: {Max: int64(most)}}, nil); err != nil {
		l.t.Fatal(err)
	}
}

func (l *limitedHarness) unlimit(resource agentsv1.QuotaResource) {
	l.t.Helper()
	if _, err := l.limits.Change(l.t.Context(), "", nil, []agentsv1.QuotaResource{resource}); err != nil {
		l.t.Fatal(err)
	}
}

func (l *limitedHarness) running(want int64) {
	l.t.Helper()
	got, err := l.slots.Count(l.t.Context(), []string{"ws-a"})
	if err != nil || got["ws-a"] != want {
		l.t.Errorf("%v runs have a place, %v, want %d", got, err, want)
	}
}

// reads is everything that a client can read of the card agent's thread.
func (l *limitedHarness) reads(threadID string) string {
	l.t.Helper()
	_, history := l.history("carder", threadID)
	_, ui := l.snapshot("carder", threadID)
	attached := attachRun(l.t, l.router, "carder", threadID)
	raw, err := json.Marshal([]any{history, ui, attached.Code, attached.Body.String()})
	if err != nil {
		l.t.Fatal(err)
	}
	return strings.ReplaceAll(string(raw), threadID, "THREAD")
}

// runKinds are the two kinds of a run: one that asks to detach, and one in its
// request. A refusal is the same for both.
var runKinds = map[string]bool{"detached": true, "in its request": false}

func quotaBody(threadID, runID, text string, detach bool) map[string]any {
	if detach {
		return detachBody(threadID, runID, text)
	}
	body := minimalAGUIBody(threadID, text)
	body["runId"] = runID
	return body
}

// requireRefused checks that w is the stream of a run that a limit refused:
// that it started and failed, with the code, the reason and nothing else.
func requireRefused(t *testing.T, w *httptest.ResponseRecorder, runID, reason string) {
	t.Helper()
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status = %d, headers = %v, body = %s; want a stream", w.Code, w.Header(), w.Body.String())
	}
	if types := eventTypes(t, w.Body.String()); !slices.Equal(types, []string{"RUN_STARTED", "RUN_ERROR"}) {
		t.Fatalf("events = %v\n%s", types, w.Body.String())
	}
	refusal := sseEvents(t, w.Body.String())[1]
	if message, _ := refusal["message"].(string); refusal["code"] != "quota_exceeded" || refusal["runId"] != runID || !strings.Contains(message, reason) {
		t.Errorf("RUN_ERROR = %v, want the code quota_exceeded and %q", refusal, reason)
	}
}

func requireFinished(t *testing.T, w *httptest.ResponseRecorder) {
	t.Helper()
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"type":"RUN_FINISHED"`) {
		t.Fatalf("status = %d, body = %s; want a run that finished", w.Code, w.Body.String())
	}
}

func TestAGUIQuota_ARefusedNewThreadLeavesNothingBehind(t *testing.T) {
	for kind, detach := range runKinds {
		t.Run(kind, func(t *testing.T) {
			l := newLimitedHarness(t)
			l.limit(concurrentRuns, 1)
			model := l.gate("card-model", "done")
			first := l.start("carder", detachBody("t-busy", "run-1", "hi"))
			model.waitStarted(t)

			// The same thread is busy, whatever the limit: its turns need one place.
			if w := l.post("carder", quotaBody("t-busy", "run-2", "hello", detach)); w.Code != http.StatusConflict {
				t.Errorf("a second message: status = %d, body = %s", w.Code, w.Body.String())
			}
			requireRefused(t, l.post("carder", quotaBody("t-new", "run-1", "hello", detach)), "run-1",
				"at most 1 agent runs at the same time per workspace")

			if got, never := l.reads("t-new"), l.reads("t-never"); got != never {
				t.Errorf("the thread reads\n%s\nwant as one that never was\n%s", got, never)
			}
			if _, ok := l.threadSession("t-new"); ok {
				t.Error("the thread has a session")
			}
			if st, ok := l.runState("ws-a:u1:agui-t-new"); ok {
				t.Errorf("the thread has a run state: %+v", st)
			}
			if all := l.allRecords(); len(all) != 1 || all[0].GetSessionId() != "agui-t-busy" {
				t.Errorf("records = %+v, want only the first run's", all)
			}
			if l.lease.isHeld("ws-a:u1:agui-t-new") {
				t.Error("the thread's lease is still held")
			}
			if n := l.backend.CallCount("card-model"); n != 1 {
				t.Errorf("the model was called %d times", n)
			}

			// Once the place is free the same request runs, under the same runId.
			model.open()
			requireFinished(t, first.wait(t))
			requireFinished(t, l.post("carder", quotaBody("t-new", "run-1", "hello", detach)))
			l.waitForRuns()
			l.running(0)
		})
	}
}

// The refusal does not count as a run, nor as the agent's latest one.
func TestAGUIQuota_ARefusedRunChangesNothing(t *testing.T) {
	for kind, detach := range runKinds {
		t.Run(kind, func(t *testing.T) {
			l := newLimitedHarness(t)
			l.limit(runsPerDay, 2)
			requireFinished(t, l.post("carder", quotaBody("t-1", "run-1", "one", detach)))
			requireFinished(t, l.post("carder", quotaBody("t-1", "run-2", "two", detach)))
			l.waitForRuns()
			before := l.reads("t-1")
			for _, runID := range []string{"run-3", "run-4"} {
				requireRefused(t, l.post("carder", quotaBody("t-1", runID, "three", detach)), runID,
					"at most 2 agent runs in 24 hours per workspace, and 2 are in use")
			}
			if after := l.reads("t-1"); after != before {
				t.Errorf("the thread reads\n%s\nwant as before\n%s", after, before)
			}

			agents := application.NewAgentServiceServer(l.repo)
			agents.SetInvocationRepo(l.invocations)
			status, err := agents.GetAgentRuntimeStatus(wsctx.WithID(t.Context(), "ws-a"),
				connect.NewRequest(&agentsv1.GetAgentRuntimeStatusRequest{AgentId: "carder"}))
			if state := status.Msg.GetStatus().GetState(); err != nil || state != agentsv1.AgentRuntimeState_AGENT_RUNTIME_STATE_IDLE {
				t.Errorf("the agent's state = %v, %v", state, err)
			}

			l.limit(runsPerDay, 3)
			requireFinished(t, l.post("carder", quotaBody("t-1", "run-3", "three", detach)))
			l.waitForRuns()
			l.running(0)
		})
	}
}

// What has begun can go on: an answer to a paused workflow is not refused for the
// runs of the last 24 hours, however it is given.
func TestAGUIQuota_AnswersGoThroughWhenTheRunsAreUsedUp(t *testing.T) {
	for kind, detach := range runKinds {
		for how, body := range map[string]func(threadID string, form formFixture) map[string]any{
			"form": func(threadID string, form formFixture) map[string]any {
				return resumeBody(threadID, "run-2", form.interruptID, formSubmission(form.form, form.surfaceID, validDeployValues()))
			},
			"resume": func(threadID string, form formFixture) map[string]any {
				return resumeBody(threadID, "run-2", form.interruptID, "go ahead")
			},
			"text": func(threadID string, _ formFixture) map[string]any {
				return liveBody(threadID, "run-2", "go ahead", false)
			},
		} {
			t.Run(kind+" "+how, func(t *testing.T) {
				l := newLimitedHarness(t)
				form := l.pauseWithForm("t-1")
				l.limit(runsPerDay, 1)

				answer := body("t-1", form)
				if detach {
					props := maps.Clone(answer["forwardedProps"].(map[string]any))
					props["butterRun"] = map[string]any{"detach": true}
					answer["forwardedProps"] = props
				}
				w := l.post("approval", answer)
				requireFinished(t, w)
				if !strings.Contains(w.Body.String(), "publisher(") {
					t.Errorf("the workflow did not go on: %s", w.Body.String())
				}
				l.waitForRuns()

				// The answer counted, and with no question left a text is a run
				// like any other.
				requireRefused(t, l.post("approval", quotaBody("t-1", "run-3", "again", detach)), "run-3", "2 are in use")
			})
		}
	}
}

// An answer needs a place among the runs at the same time, as any run does, and
// the question stays open when there is none.
func TestAGUIQuota_AnswersNeedAPlace(t *testing.T) {
	l := newLimitedHarness(t)
	form := l.pauseWithForm("t-1")
	l.limit(concurrentRuns, 0)
	answer := resumeBody("t-1", "run-2", form.interruptID, formSubmission(form.form, form.surfaceID, validDeployValues()))
	requireRefused(t, l.post("approval", answer), "run-2", "at the same time")
	l.unlimit(concurrentRuns)
	requireFinished(t, l.post("approval", answer))
}

// The result of a frontend tool is an ordinary run. Refused, it can be sent again.
func TestAGUIQuota_AToolResultIsAnOrdinaryRun(t *testing.T) {
	l := newLimitedHarness(t)
	l.backend.ScriptRequest("card-model", func(w http.ResponseWriter, req openaifake.ChatCompletionRequest) {
		if req.LastRole() == "tool" {
			openaifake.WriteReply(w, req, "Confirmed.")
			return
		}
		openaifake.WriteReply(w, req, "", openaifake.ToolCall{ID: "call-1", Name: "confirm", Arguments: `{}`})
	})
	ask := detachBody("t-1", "run-1", "deploy")
	ask["tools"] = []map[string]any{{"name": "confirm", "description": "Ask the user", "parameters": map[string]any{"type": "object"}}}
	requireFinished(t, l.post("carder", ask))
	_, history := l.history("carder", "t-1")
	calls := history.Messages[len(history.Messages)-1].ToolCalls
	if len(calls) != 1 {
		t.Fatalf("the run left no call to answer: %+v", history.Messages)
	}

	l.limit(runsPerDay, 1)
	result := toolResultBody("t-1", calls[0].ID, "yes")
	requireRefused(t, l.post("carder", result), "run-2", "in 24 hours")
	l.unlimit(runsPerDay)
	w := l.post("carder", result)
	requireFinished(t, w)
	if !strings.Contains(w.Body.String(), "Confirmed.") {
		t.Errorf("the result did not reach the agent: %s", w.Body.String())
	}
}

// A client that repeats a request has to learn that it ran already. Told that a
// limit refused it, it would send it as a new run.
func TestAGUIQuota_ARepeatedRunIsNotTakenForARefusedOne(t *testing.T) {
	l := newLimitedHarness(t)
	requireFinished(t, l.post("carder", detachBody("t-1", "run-1", "hi")))
	l.limit(runsPerDay, 1)
	w := l.post("carder", detachBody("t-1", "run-1", "hi"))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), aguiCodeRunExists) {
		t.Errorf("status = %d, body = %s, want %s", w.Code, w.Body.String(), aguiCodeRunExists)
	}
}

// panickingRunner panics in every turn.
type panickingRunner struct{ AGUIRunnerService }

func (panickingRunner) RunSSE(context.Context, string, []*genai.Part, string, *agentsv1.ContextInfo, runner.EventCallback, runner.CompactionCallback) (string, error) {
	panic("the turn panicked")
}

// failingRecords fails to save a record the n-th time.
type failingRecords struct {
	invocation.Repository
	n     int32
	saves atomic.Int32
}

func (f *failingRecords) Save(ctx context.Context, inv *agentsv1.Invocation) error {
	if f.saves.Add(1) == f.n {
		return errors.New("the database is out of reach")
	}
	return f.Repository.Save(ctx, inv)
}

// A run has its place for as long as it lasts, however it ends. With a limit of 1
// the next one shows that the place is free as soon as the response has ended.
func TestAGUIQuota_ARunGivesItsPlaceBack(t *testing.T) {
	type attempt struct {
		l      *limitedHarness
		detach bool
	}
	post := func(a attempt) { a.l.post("carder", quotaBody("t-1", "run-1", "hi", a.detach)) }
	for name, run := range map[string]func(t *testing.T, a attempt){
		"finished": func(t *testing.T, a attempt) {
			model := a.l.gate("card-model", "done")
			p := a.l.start("carder", quotaBody("t-1", "run-1", "hi", a.detach))
			model.waitStarted(t)
			a.l.running(1)
			model.open()
			requireFinished(t, p.wait(t))
		},
		"failed": func(_ *testing.T, a attempt) {
			a.l.failModel("card-model")
			post(a)
		},
		"stopped": func(t *testing.T, a attempt) {
			model := a.l.gate("card-model", "never")
			p := a.l.start("carder", quotaBody("t-1", "run-1", "hi", a.detach))
			model.waitStarted(t)
			if a.detach {
				stopRun(t, a.l.router, "carder", "t-1")
			} else {
				p.disconnect()
			}
			p.wait(t)
		},
		"panicked": func(_ *testing.T, a attempt) {
			a.l.handler.SetRunnerService(panickingRunner{a.l.runner})
			defer a.l.handler.SetRunnerService(a.l.runner)
			defer func() { _ = recover() }() // a run in its request leaves it to the server
			post(a)
		},
		"not recorded": func(_ *testing.T, a attempt) {
			a.l.handler.SetInvocationRepo(&failingRecords{Repository: a.l.invocations, n: 1})
			post(a)
		},
		"not started": func(_ *testing.T, a attempt) {
			a.l.handler.SetInvocationRepo(&failingRecords{Repository: a.l.invocations, n: 2})
			post(a)
		},
	} {
		for kind, detach := range runKinds {
			t.Run(name+" "+kind, func(t *testing.T) {
				l := newLimitedHarness(t)
				l.limit(concurrentRuns, 1)
				run(t, attempt{l, detach})
				l.running(0)
				l.answer("card-model", "next")
				requireFinished(t, l.post("carder", quotaBody("t-2", "run-2", "hi", detach)))
			})
		}
	}
}
