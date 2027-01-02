package runner

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"

	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/storagequota"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	concurrentRuns = agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS
	runsPerDay     = agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY
	storage        = agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES
)

// limitedService is the approval workflow behind a gate that counts its runs.
type limitedService struct {
	*Service
	t        *testing.T
	backend  *fakeBackend
	sessions session.Service
	runs     *invocationmemory.Store
	limits   *quotamemory.Store
	slots    *admission.Memory
}

func newLimitedService(t *testing.T) limitedService {
	t.Helper()
	l := limitedService{
		t: t, backend: newFakeBackend(t), sessions: session.InMemoryService(),
		runs: invocationmemory.New(), limits: quotamemory.New(), slots: admission.NewMemory(time.Minute),
	}
	l.Service = buildWorkflowService(t, l.backend, approvalAgents(), []string{"drafter", "publisher"}, l.sessions)
	l.SetInvocationRecorder(l.runs)
	l.SetAdmission(admission.New(l.limits, l.runs, l.slots))
	l.SetImageCheck(storagequota.New(l.limits))
	return l
}

func (l limitedService) limit(resource agentsv1.QuotaResource, most int64) {
	l.t.Helper()
	if _, err := l.limits.Change(l.t.Context(), "", quota.Limits{resource: {Max: most}}, nil); err != nil {
		l.t.Fatal(err)
	}
}

func (l limitedService) turn(ctx context.Context, sessionID string, part *genai.Part) (*TurnResult, error) {
	info := turnCtxInfo(&approvalAgents()[0])
	info.SessionId, info.Uuid = sessionID, "" // each run has a record of its own
	return l.RunTurn(ctx, "approval", []*genai.Part{part}, "", info, nil, nil)
}

func (l limitedService) counted(want int64) {
	l.t.Helper()
	got, err := l.runs.CountStartedSince(l.t.Context(), "ws-a", time.Time{})
	if err != nil || got["ws-a"] != want {
		l.t.Errorf("there are %v runs, %v, want %d", got, err, want)
	}
	if running, err := l.slots.Count(l.t.Context(), []string{"ws-a"}); err != nil || len(running) > 0 {
		l.t.Errorf("there are still %v running, %v", running, err)
	}
}

func TestALimitOnRunsIsNotForAnswers(t *testing.T) {
	l := newLimitedService(t)
	l.limit(runsPerDay, 1)
	paused, err := l.turn(t.Context(), "paused", genai.NewPartFromText("write a post"))
	if err != nil || !paused.Interrupted() {
		t.Fatalf("the first run = %+v, %v", paused, err)
	}
	if _, err := l.turn(t.Context(), "new", genai.NewPartFromText("write another")); !quota.Exceeded(err, runsPerDay) {
		t.Errorf("one run too many = %v", err)
	}
	l.counted(1)
	if _, err := l.sessions.Get(workspace.WithID(t.Context(), "ws-a"), &session.GetRequest{AppName: turnCtxInfo(&approvalAgents()[0]).GetChannelName(), UserID: "u1", SessionID: "new"}); !errors.Is(err, session.ErrNotFound) {
		t.Errorf("the refused run left a session: %v", err)
	}

	// An answer to something else than the question does not go through, the answer
	// does, and it counts.
	other := &genai.Part{FunctionResponse: &genai.FunctionResponse{ID: "other", Name: "x"}}
	if _, err := l.turn(t.Context(), "paused", other); !quota.Exceeded(err, runsPerDay) {
		t.Errorf("a response to no question = %v", err)
	}
	if done, err := l.turn(t.Context(), "paused", genai.NewPartFromText("yes")); err != nil || done.Interrupted() {
		t.Errorf("the answer = %+v, %v", done, err)
	}
	l.counted(2)
	if _, err := l.turn(t.Context(), "paused", genai.NewPartFromText("more")); !quota.Exceeded(err, runsPerDay) {
		t.Errorf("after the workflow ended = %v", err)
	}
}

// Messages that wait for the same session do not run at the same time, so they need
// one place together.
func TestTurnsOfOneSessionShareAPlace(t *testing.T) {
	l := newLimitedService(t)
	l.limit(concurrentRuns, 1)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := l.turn(t.Context(), "same", genai.NewPartFromText("hi")); err != nil {
				t.Errorf("a turn of the session = %v", err)
			}
		})
	}
	wg.Wait()
	l.counted(4)
}

func TestARunTakesThePlaceItWasGiven(t *testing.T) {
	l := newLimitedService(t)
	l.limit(concurrentRuns, 1)
	gate := admission.New(l.limits, l.runs, l.slots)
	place, err := gate.Admit(t.Context(), "ws-a", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := admission.With(t.Context(), place)
	if _, err := l.turn(ctx, "a", genai.NewPartFromText("hi")); err != nil {
		t.Errorf("the run with the place = %v", err)
	}
	if _, err := l.turn(ctx, "b", genai.NewPartFromText("hi")); !quota.Exceeded(err, concurrentRuns) {
		t.Errorf("another run with the same place = %v", err)
	}
	place.Release()
	l.counted(1)
}

// Messages that wait for their session were all let through when there was still
// room. What the ones before them stored counts when their turn comes.
func TestImagesAreCheckedWhenTheTurnComes(t *testing.T) {
	l := newLimitedService(t)
	l.limit(storage, 30<<10)
	image := genai.NewPartFromBytes(make([]byte, 20<<10), "image/png")
	info := turnCtxInfo(&approvalAgents()[0])
	before, err := l.acquireSessionTurn(t.Context(), "ws-a", info.GetChannelName(), info.GetUserId(), "s")
	if err != nil {
		t.Fatal(err)
	}
	refused := make(chan error)
	go func() {
		_, err := l.turn(t.Context(), "s", image)
		refused <- err
	}()
	time.Sleep(50 * time.Millisecond) // until it waits
	l.limits.AddStorage("ws-a", 20<<10)
	before()
	if err := <-refused; !quota.Exceeded(err, storage) {
		t.Errorf("the image without room = %v", err)
	}
	l.counted(0)
	if _, err := l.turn(t.Context(), "s", genai.NewPartFromText("hi")); err != nil {
		t.Errorf("text = %v", err)
	}
	l.counted(1)
}
