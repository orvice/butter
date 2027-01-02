// Package admission decides whether an agent run may start: it keeps a workspace to
// the limits on runs at the same time and on runs within 24 hours (ADR-0024).
//
// The runner asks the Gate for every run, so no entry point goes past it. One that
// has to know before it writes anything, or that wants to wait for a place, asks
// first and passes the Turn on in the context (With); the runner then takes that
// instead of asking again.
//
// A quota is not a security boundary. When Redis or the database does not answer,
// runs start as if there were no limit.
package admission

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/google/uuid"

	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	// Window is how long a run counts after it began.
	Window = 24 * time.Hour

	concurrentRuns = agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS
	runsPerDay     = agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY

	// takeTimeout is how long a run waits for the slots to answer. The Redis client
	// has no timeout as short as that, and does not heed the context's.
	takeTimeout = time.Second
	// pollInterval is how often Wait asks again, with up to as much again at random.
	pollInterval = 2 * time.Second
)

// Runs counts runs by workspace: an invocation.Repository.
type Runs interface {
	CountStartedSince(ctx context.Context, workspaceID string, since time.Time) (map[string]int64, error)
}

// Gate admits runs. A nil Gate admits all of them.
type Gate struct {
	limits quota.Source
	runs   Runs
	slots  Slots
	poll   time.Duration
}

func New(limits quota.Source, runs Runs, slots Slots) *Gate {
	return &Gate{limits: limits, runs: runs, slots: slots, poll: pollInterval}
}

// Turn is the permission for one run. It holds a place among the runs at the same
// time until Release.
type Turn struct {
	claimed atomic.Bool
	release func()
}

// Release gives the place back. It can be called more than once, and on nil.
func (t *Turn) Release() {
	if t != nil && t.release != nil {
		t.release()
	}
}

type turnKey struct{}

// With passes a Turn on to the runner, for the next run in this context. Who got the
// Turn releases it, when that run has ended.
func With(ctx context.Context, turn *Turn) context.Context {
	return context.WithValue(ctx, turnKey{}, turn)
}

// Claim returns the Turn in the context, once: a run that begins within another one
// needs a place of its own.
func Claim(ctx context.Context) *Turn {
	turn, _ := ctx.Value(turnKey{}).(*Turn)
	if turn == nil || !turn.claimed.CompareAndSwap(false, true) {
		return nil
	}
	return turn
}

// Admit lets a run of the workspace start, or returns a *quota.ExceededError. A run
// without a workspace, as only global admins have, is not limited. answers reports
// whether the run answers a paused workflow, which the limit of 24 hours does not
// keep from going on; it is only asked when that matters, and may be nil.
func (g *Gate) Admit(ctx context.Context, workspaceID string, answers func() bool) (*Turn, error) {
	if g == nil || workspaceID == "" {
		return &Turn{}, nil
	}
	if err := g.CheckDay(ctx, workspaceID); err != nil && (answers == nil || !answers()) {
		return nil, err
	}
	return g.take(ctx, workspaceID)
}

// CheckDay returns the *quota.ExceededError of Admit if the runs within 24 hours are
// used up. It is for who can say so before the run is asked for, and takes no place.
func (g *Gate) CheckDay(ctx context.Context, workspaceID string) error {
	if g == nil || workspaceID == "" {
		return nil
	}
	limit := g.limit(ctx, workspaceID, runsPerDay)
	if limit.Unlimited {
		return nil
	}
	n, err := g.runs.CountStartedSince(ctx, workspaceID, time.Now().Add(-Window))
	if err != nil {
		log.FromContext(ctx).Warn("the runs of a workspace could not be counted; the run starts anyway", "workspace_id", workspaceID, "err", err)
		return nil
	}
	return limit.Check(runsPerDay, n[workspaceID])
}

// Wait is Admit for a run that nobody is waiting for. While other runs have all the
// places it asks again, for as long as patience. Any other refusal is final.
func (g *Gate) Wait(ctx context.Context, workspaceID string, answers func() bool, patience time.Duration) (*Turn, error) {
	deadline := time.Now().Add(patience)
	for {
		turn, err := g.Admit(ctx, workspaceID, answers)
		if err == nil || !quota.Exceeded(err, concurrentRuns) {
			return turn, err
		}
		left := time.Until(deadline)
		if left <= 0 {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(min(left, g.poll+rand.N(g.poll))): // the last time at the deadline
		}
	}
}

func (g *Gate) limit(ctx context.Context, workspaceID string, resource agentsv1.QuotaResource) quota.Limit {
	limit, err := g.limits.Limit(ctx, workspaceID, resource)
	if err != nil {
		log.FromContext(ctx).Warn("a limit could not be read; the run starts anyway", "workspace_id", workspaceID, "resource", resource.String(), "err", err)
		return quota.Limit{Unlimited: true}
	}
	return limit
}

// Running counts the runs that go on now, by workspace. When Redis does not answer
// the error is quota.ErrUnknown.
func (g *Gate) Running(ctx context.Context, workspaceIDs []string) (map[string]int64, error) {
	var counts map[string]int64
	err := within(ctx, takeTimeout, func(ctx context.Context) error {
		n, err := g.slots.Count(ctx, workspaceIDs)
		if err == nil {
			counts = n
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", quota.ErrUnknown, err)
	}
	return counts, nil
}

// take gets a place among the runs at the same time. It does that without a limit,
// too, since the usage is shown, and keeps the place until the Turn is released.
func (g *Gate) take(ctx context.Context, workspaceID string) (*Turn, error) {
	limit := g.limit(ctx, workspaceID, concurrentRuns)
	most := limit.Max
	if limit.Unlimited {
		most = -1
	}
	type answer struct {
		ok   bool
		used int64
		err  error
	}
	token := uuid.NewString()
	detached := context.WithoutCancel(ctx)
	answered := make(chan answer, 1)
	go func() {
		ok, used, err := g.slots.Take(detached, workspaceID, token, most)
		answered <- answer{ok, used, err}
	}()
	select {
	case a := <-answered:
		if a.err != nil {
			log.FromContext(ctx).Warn("the running turns of a workspace could not be counted; the run starts anyway", "workspace_id", workspaceID, "err", a.err)
		} else if !a.ok {
			return nil, &quota.ExceededError{Resource: concurrentRuns, Used: a.used, Max: limit.Max}
		}
	case <-time.After(takeTimeout):
		log.FromContext(ctx).Warn("the running turns of a workspace are not counted in time; the run starts anyway", "workspace_id", workspaceID)
	case <-ctx.Done():
		go func() {
			if a := <-answered; a.ok {
				_ = g.slots.Release(detached, workspaceID, token) // it lapses otherwise
			}
		}()
		return nil, ctx.Err()
	}
	return &Turn{release: g.keep(detached, workspaceID, token)}, nil
}

// keep renews a place until the returned function is called, which gives it back. A
// place that lapsed or was never taken, since Redis was out of reach, is taken with
// the next renewal. Nothing here ends the run.
func (g *Gate) keep(ctx context.Context, workspaceID, token string) (release func()) {
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(g.slots.TTL() / 3)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			if err := within(ctx, g.slots.TTL()/3, func(ctx context.Context) error { return g.slots.Renew(ctx, workspaceID, token) }); err != nil {
				log.FromContext(ctx).Warn("a running turn could not be renewed; others may take its place", "workspace_id", workspaceID, "err", err)
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(stop)
		// Nobody waits longer than that for a Redis that hangs, but the place is given
		// back even then, and after the renewal, which would take it again.
		if err := within(ctx, takeTimeout, func(context.Context) error {
			<-stopped
			return g.slots.Release(ctx, workspaceID, token)
		}); err != nil {
			log.FromContext(ctx).Warn("the place of a turn is not given back in time; it lapses otherwise", "workspace_id", workspaceID, "err", err)
		}
	})
}

// within bounds a call that does not heed its context.
func within(ctx context.Context, timeout time.Duration, call func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	done := make(chan error, 1)
	go func() {
		defer cancel()
		done <- call(ctx)
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		return context.DeadlineExceeded
	}
}
