package admission

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// runs says how many runs every workspace had.
type runs struct {
	n     int64
	err   error
	asked int
}

func (r *runs) CountStartedSince(_ context.Context, workspaceID string, since time.Time) (map[string]int64, error) {
	r.asked++
	if age := time.Since(since); age < Window || age > Window+time.Minute {
		return nil, errors.New("not the last 24 hours")
	}
	return map[string]int64{workspaceID: r.n}, r.err
}

func gate(t *testing.T, limits quota.Limits, r *runs, slots Slots) *Gate {
	t.Helper()
	source := quotamemory.New()
	if _, err := source.Change(t.Context(), "", limits, nil); err != nil {
		t.Fatal(err)
	}
	g := New(source, r, slots)
	g.poll = 5 * time.Millisecond
	return g
}

func admit(t *testing.T, g *Gate, workspaceID string) *Turn {
	t.Helper()
	turn, err := g.Admit(t.Context(), workspaceID, nil)
	if err != nil {
		t.Fatalf("Admit(%s) = %v", workspaceID, err)
	}
	return turn
}

func refused(t *testing.T, err error, resource agentsv1.QuotaResource, used int64) {
	t.Helper()
	var exceeded *quota.ExceededError
	if !errors.As(err, &exceeded) || exceeded.Resource != resource || exceeded.Used != used {
		t.Errorf("err = %v, want that %d of %s are in use", err, used, resource)
	}
}

func TestRunsAtTheSameTime(t *testing.T) {
	slots := NewMemory(time.Minute)
	g := gate(t, quota.Limits{concurrentRuns: {Max: 1}}, &runs{}, slots)
	first := admit(t, g, "a")
	_, err := g.Admit(t.Context(), "a", func() bool { return true }) // that is for the other limit
	refused(t, err, concurrentRuns, 1)
	admit(t, g, "b").Release()
	admit(t, g, "").Release() // no workspace, no limit
	first.Release()
	first.Release()
	admit(t, g, "a").Release()
	count(t, slots, map[string]int64{}, "a", "b", "")
}

func TestRunsWithin24Hours(t *testing.T) {
	r := &runs{n: 9}
	slots := NewMemory(time.Minute)
	g := gate(t, quota.Limits{runsPerDay: {Max: 10}}, r, slots)
	admit(t, g, "a").Release()
	r.n = 10
	asked := 0
	_, err := g.Admit(t.Context(), "a", func() bool { asked++; return false })
	refused(t, err, runsPerDay, 10)
	count(t, slots, map[string]int64{}, "a") // what is refused takes no place
	turn, err := g.Admit(t.Context(), "a", func() bool { asked++; return true })
	if err != nil || asked != 2 {
		t.Errorf("an answer to a paused workflow: %v, asked %d times", err, asked)
	}
	turn.Release()
}

// Without limits nothing is counted in the database, but the running turns are: the
// usage shows them.
func TestWithoutLimits(t *testing.T) {
	r, slots := &runs{err: errors.New("asked")}, NewMemory(time.Minute)
	g := gate(t, nil, r, slots)
	turn := admit(t, g, "a")
	count(t, slots, map[string]int64{"a": 1}, "a")
	turn.Release()
	if r.asked > 0 {
		t.Error("the runs were counted without a limit")
	}
	var none *Gate
	admit(t, none, "a").Release()
}

// outOfReach are slots that do not answer, or answer with an error.
type outOfReach struct {
	Slots
	hang chan struct{}
}

func (o outOfReach) Take(context.Context, string, string, int64) (bool, int64, error) {
	if o.hang != nil {
		<-o.hang
	}
	return false, 0, errors.New("out of reach")
}
func (o outOfReach) Release(ctx context.Context, _, _ string) error {
	_, _, err := o.Take(ctx, "", "", 0)
	return err
}
func (o outOfReach) Renew(ctx context.Context, _, _ string) error { return o.Release(ctx, "", "") }

func TestRunsStartWhileTheCountsAreOutOfReach(t *testing.T) {
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	for name, slots := range map[string]Slots{"error": outOfReach{Slots: NewMemory(time.Minute)}, "silence": outOfReach{NewMemory(time.Minute), hang}} {
		t.Run(name, func(t *testing.T) {
			g := gate(t, quota.Limits{concurrentRuns: {Max: 0}, runsPerDay: {Max: 0}}, &runs{err: errors.New("down")}, slots)
			start := time.Now()
			admit(t, g, "a").Release()
			if took := time.Since(start); took > 3*takeTimeout {
				t.Errorf("the run waited %v", took)
			}
		})
	}
}

// A place is renewed for as long as the run lasts, and comes back after Redis lost it.
func TestAPlaceIsKept(t *testing.T) {
	slots := NewMemory(150 * time.Millisecond)
	turn := admit(t, gate(t, nil, &runs{}, slots), "a")
	time.Sleep(2 * slots.TTL())
	count(t, slots, map[string]int64{"a": 1}, "a")
	slots.mu.Lock()
	clear(slots.until)
	slots.mu.Unlock()
	time.Sleep(slots.TTL())
	count(t, slots, map[string]int64{"a": 1}, "a")
	turn.Release()
	time.Sleep(slots.TTL() / 2)
	count(t, slots, map[string]int64{}, "a")
}

// slow are slots whose renewals hang, as with a server that is frozen.
type slow struct {
	Slots
	hang  chan struct{}
	calls chan string
}

func (s slow) Renew(context.Context, string, string) error {
	<-s.hang
	s.calls <- "renewed"
	return nil
}

func (s slow) Release(context.Context, string, string) error {
	s.calls <- "released"
	return nil
}

// Who waits for the answer of a run must not wait for Redis. The place is still given
// back after the renewal, which would take it again otherwise.
func TestTheEndOfARunDoesNotWaitForARenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		slots := slow{NewMemory(DefaultTTL), make(chan struct{}), make(chan string, 9)}
		turn := admit(t, gate(t, nil, &runs{}, slots), "a")
		time.Sleep(DefaultTTL/3 + time.Second)
		start := time.Now()
		turn.Release()
		if took := time.Since(start); took > takeTimeout {
			t.Errorf("the run waited %v", took)
		}
		close(slots.hang)
		synctest.Wait()
		close(slots.calls)
		var last string
		for last = range slots.calls {
		}
		if last != "released" {
			t.Errorf("the last call is %q", last)
		}
	})
}

// It is asked before something that should not be there if the run is refused.
func TestTheLimitOf24HoursAlone(t *testing.T) {
	slots := NewMemory(time.Minute)
	g := gate(t, quota.Limits{concurrentRuns: {Max: 0}, runsPerDay: {Max: 2}}, &runs{n: 1}, slots)
	if err := g.CheckDay(t.Context(), "a"); err != nil {
		t.Errorf("CheckDay = %v", err)
	}
	refused(t, gate(t, quota.Limits{runsPerDay: {Max: 2}}, &runs{n: 2}, slots).CheckDay(t.Context(), "a"), runsPerDay, 2)
	var none *Gate
	if err := none.CheckDay(t.Context(), "a"); err != nil {
		t.Errorf("without a gate: %v", err)
	}
	count(t, slots, map[string]int64{}, "a")
}

func TestWait(t *testing.T) {
	r := &runs{}
	g := gate(t, quota.Limits{concurrentRuns: {Max: 1}, runsPerDay: {Max: 5}}, r, NewMemory(time.Minute))
	first := admit(t, g, "a")
	time.AfterFunc(30*time.Millisecond, first.Release)
	next, err := g.Wait(t.Context(), "a", nil, time.Minute)
	if err != nil {
		t.Fatalf("Wait = %v", err)
	}
	_, err = g.Wait(t.Context(), "a", nil, 30*time.Millisecond)
	refused(t, err, concurrentRuns, 1)
	ctx, cancel := context.WithCancel(t.Context())
	time.AfterFunc(20*time.Millisecond, cancel)
	if _, err := g.Wait(ctx, "a", nil, time.Minute); !errors.Is(err, context.Canceled) {
		t.Errorf("Wait of a run that was stopped = %v", err)
	}
	next.Release()
	r.n = 5
	start := time.Now()
	_, err = g.Wait(t.Context(), "a", nil, time.Minute)
	refused(t, err, runsPerDay, 5)
	if time.Since(start) > 10*time.Second {
		t.Error("it waited for the day to end")
	}
}

func TestATurnIsForOneRun(t *testing.T) {
	var released atomic.Int32
	turn := &Turn{release: func() { released.Add(1) }}
	ctx := With(t.Context(), turn)
	if got := Claim(ctx); got != turn {
		t.Errorf("Claim = %v", got)
	}
	if got := Claim(ctx); got != nil {
		t.Errorf("a run within the run = %v", got)
	}
	if got := Claim(t.Context()); got != nil {
		t.Errorf("Claim without one = %v", got)
	}
	(*Turn)(nil).Release()
	if released.Load() > 0 {
		t.Error("claiming released it")
	}
}
