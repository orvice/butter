package automation

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"butterfly.orx.me/core/log"
	robfigcron "github.com/robfig/cron/v3"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var automationCronParser = robfigcron.NewParser(
	robfigcron.Minute | robfigcron.Hour | robfigcron.Dom | robfigcron.Month | robfigcron.Dow | robfigcron.Descriptor,
)

// SchedulerLeaseKey elects the single Pod whose cron fires execute. Every Pod
// registers every schedule (so failover needs no re-registration); leadership
// decides which Pod's fire runs.
const SchedulerLeaseKey = "butter:automation:lease:scheduler"

// SchedulerLeaseTTL bounds how long a crashed leader blocks scheduled fires.
// The renewal tick must be comfortably shorter than this.
const SchedulerLeaseTTL = 60 * time.Second

// schedulerLeaderTick is how often the leader loop re-acquires (renews) the
// lease. TTL/4 keeps two missed ticks from losing leadership.
const schedulerLeaderTick = SchedulerLeaseTTL / 4

// SchedulerLeader elects the single instance whose cron fires execute.
// Optional: without one, every instance executes its own fires (single-Pod
// deployments and tests).
type SchedulerLeader interface {
	// Acquire takes or keeps the lease; it doubles as the renewal.
	Acquire(ctx context.Context) (bool, error)
	// Release gives the lease up immediately on graceful shutdown.
	Release(ctx context.Context) error
}

// Scheduler registers schedule-triggered automations and delegates execution
// to Engine. Definitions remain persisted through DefinitionRepo.
type Scheduler struct {
	cron   *robfigcron.Cron
	repo   DefinitionRepo
	engine *Engine
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	entries map[string]scheduledEntry

	leaderMu   sync.RWMutex
	leader     SchedulerLeader
	holdsLease bool
	leaderDone chan struct{}
}

type scheduleConfig struct {
	expression string
	timezone   string
}

type scheduledEntry struct {
	id     robfigcron.EntryID
	config scheduleConfig
}

func NewScheduler(ctx context.Context, repo DefinitionRepo, engine *Engine) (*Scheduler, error) {
	schedCtx, cancel := context.WithCancel(ctx)
	s := &Scheduler{
		cron:    robfigcron.New(),
		repo:    repo,
		engine:  engine,
		ctx:     schedCtx,
		cancel:  cancel,
		entries: make(map[string]scheduledEntry),
	}
	if err := s.refreshSchedules(ctx); err != nil {
		cancel()
		return nil, fmt.Errorf("loading automations: %w", err)
	}
	return s, nil
}

// SetLeader wires leader election. Must be called before Start.
func (s *Scheduler) SetLeader(leader SchedulerLeader) {
	s.leaderMu.Lock()
	defer s.leaderMu.Unlock()
	s.leader = leader
}

func (s *Scheduler) Start() {
	s.startLeaderLoop()
	s.cron.Start()
}

func (s *Scheduler) Stop() context.Context {
	s.cancel()
	s.leaderMu.RLock()
	leader := s.leader
	done := s.leaderDone
	s.leaderMu.RUnlock()
	if done != nil {
		<-done
	}
	if leader != nil {
		// Release on a detached context so the next leader does not wait out
		// the TTL after a graceful shutdown.
		releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(s.ctx), 5*time.Second)
		_ = leader.Release(releaseCtx)
		cancel()
	}
	return s.cron.Stop()
}

// startLeaderLoop keeps leadership fresh in the background so a fire only has
// to consult the cached verdict. Without a configured leader this Pod always
// executes.
func (s *Scheduler) startLeaderLoop() {
	s.leaderMu.Lock()
	leader := s.leader
	if leader == nil {
		s.holdsLease = true
		s.leaderMu.Unlock()
		return
	}
	done := make(chan struct{})
	s.leaderDone = done
	s.leaderMu.Unlock()

	s.tickLeader(leader)
	go func() {
		defer close(done)
		ticker := time.NewTicker(schedulerLeaderTick)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				s.tickLeader(leader)
			}
		}
	}()
}

func (s *Scheduler) tickLeader(leader SchedulerLeader) {
	held, err := leader.Acquire(s.ctx)
	if err != nil {
		// Redis being unreachable must not silently duplicate fires across the
		// fleet: keep the last verdict a leader had, and let a non-leader stay
		// passive until leadership can be evaluated again.
		log.FromContext(s.ctx).Warn("automation scheduler could not evaluate leadership", "err", err)
		return
	}
	s.leaderMu.Lock()
	s.holdsLease = held
	s.leaderMu.Unlock()
	if held {
		// An edit can reach a follower. The elected scheduler reconciles
		// persisted schedules on its next lease tick.
		ctx, cancel := context.WithTimeout(s.ctx, schedulerLeaderTick/2)
		defer cancel()
		if err := s.refreshSchedules(ctx); err != nil {
			log.FromContext(ctx).Error("failed to refresh automation schedules", "err", err)
		}
	}
}

// HoldsLease reports whether this instance currently executes scheduled fires.
func (s *Scheduler) HoldsLease() bool {
	s.leaderMu.RLock()
	defer s.leaderMu.RUnlock()
	return s.holdsLease
}

func (s *Scheduler) Reschedule(a *agentsv1.Automation) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setSchedule(a)
}

func (s *Scheduler) setSchedule(a *agentsv1.Automation) error {
	workspaceID, name := a.GetWorkspaceId(), a.GetName()
	key := automationID(workspaceID, name)
	if !shouldScheduleAutomation(a) {
		s.removeSchedule(key)
		return nil
	}
	config := automationScheduleConfig(a)
	if entry, ok := s.entries[key]; ok && entry.config == config {
		return nil
	}
	schedule, err := parseAutomationSchedule(a)
	if err != nil {
		return err
	}
	s.removeSchedule(key)
	entryID := s.cron.Schedule(schedule, robfigcron.FuncJob(func() {
		if !s.HoldsLease() {
			return
		}
		current, err := s.repo.Get(s.ctx, workspaceID, name)
		if err != nil {
			log.FromContext(s.ctx).Error("failed to load automation for scheduled execution", "automation", name, "workspace_id", workspaceID, "err", err)
			return
		}
		if !shouldScheduleAutomation(current) || automationScheduleConfig(current) != config {
			return
		}
		if _, err := s.engine.Execute(s.ctx, current, agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE, "{}"); err != nil {
			log.FromContext(s.ctx).Error("scheduled automation execution failed", "automation", name, "workspace_id", workspaceID, "err", err)
		}
	}))
	s.entries[key] = scheduledEntry{id: entryID, config: config}
	return nil
}

// RefreshSchedule applies the latest persisted schedule even if another
// update committed after the caller's write.
func (s *Scheduler) RefreshSchedule(ctx context.Context, workspaceID, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.repo.Get(ctx, workspaceID, name)
	if errors.Is(err, ErrAutomationNotFound) {
		s.removeSchedule(automationID(workspaceID, name))
		return nil
	}
	if err != nil {
		return err
	}
	return s.setSchedule(current)
}

func (s *Scheduler) refreshSchedules(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	automations, err := s.repo.ListAll(ctx)
	if err != nil {
		return err
	}
	present := make(map[string]bool, len(automations))
	for _, a := range automations {
		key := automationID(a.GetWorkspaceId(), a.GetName())
		present[key] = true
		if err := s.setSchedule(a); err != nil {
			log.FromContext(ctx).Error("failed to register scheduled automation", "automation", a.GetName(), "workspace_id", a.GetWorkspaceId(), "err", err)
		}
	}
	for key := range s.entries {
		if !present[key] {
			s.removeSchedule(key)
		}
	}
	return nil
}

func (s *Scheduler) Unregister(workspaceID, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeSchedule(automationID(workspaceID, name))
}

func (s *Scheduler) removeSchedule(key string) {
	if entry, ok := s.entries[key]; ok {
		delete(s.entries, key)
		s.cron.Remove(entry.id)
	}
}

func automationScheduleConfig(a *agentsv1.Automation) scheduleConfig {
	schedule := a.GetTrigger().GetSchedule()
	return scheduleConfig{expression: schedule.GetSchedule(), timezone: schedule.GetTimezone()}
}

func shouldScheduleAutomation(a *agentsv1.Automation) bool {
	return a != nil &&
		a.GetEnabled() &&
		a.GetTrigger().GetType() == agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE &&
		a.GetTrigger().GetSchedule().GetSchedule() != ""
}

// ValidateSchedule checks the schedule expression before a versioned edit is saved.
func ValidateSchedule(a *agentsv1.Automation) error {
	if a.GetTrigger().GetType() != agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_SCHEDULE {
		return nil
	}
	_, err := parseAutomationSchedule(a)
	return err
}

func parseAutomationSchedule(a *agentsv1.Automation) (robfigcron.Schedule, error) {
	schedule := a.GetTrigger().GetSchedule().GetSchedule()
	if tz := a.GetTrigger().GetSchedule().GetTimezone(); tz != "" {
		if _, err := time.LoadLocation(tz); err != nil {
			return nil, fmt.Errorf("invalid timezone %q: %w", tz, err)
		}
		schedule = fmt.Sprintf("CRON_TZ=%s %s", tz, schedule)
	}
	parsed, err := automationCronParser.Parse(schedule)
	if err != nil {
		return nil, fmt.Errorf("invalid automation schedule %q: %w", a.GetTrigger().GetSchedule().GetSchedule(), err)
	}
	return parsed, nil
}
