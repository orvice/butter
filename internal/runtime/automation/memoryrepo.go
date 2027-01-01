package automation

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/quota"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type MemoryDefinitionRepo struct {
	mu     sync.RWMutex
	byID   map[string]versionedDefinition
	limits quota.Source // nil: nothing is limited
}

type versionedDefinition struct {
	automation *agentsv1.Automation
	version    string
}

// snapshot clones the stored definition stamped with its current version.
func (d versionedDefinition) snapshot() *agentsv1.Automation {
	a := proto.Clone(d.automation).(*agentsv1.Automation)
	a.Version = d.version
	return a
}

func NewMemoryDefinitionRepo() *MemoryDefinitionRepo {
	return &MemoryDefinitionRepo{byID: make(map[string]versionedDefinition)}
}

// SetLimits has the repo keep to the limits on what it creates.
func (r *MemoryDefinitionRepo) SetLimits(limits quota.Source) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.limits = limits
}

func (r *MemoryDefinitionRepo) Count(_ context.Context, workspaceID string) (map[string]int64, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.count(workspaceID), nil
}

func (r *MemoryDefinitionRepo) count(workspaceID string) map[string]int64 {
	out := map[string]int64{}
	for _, definition := range r.byID {
		if id := definition.automation.GetWorkspaceId(); workspaceID == "" || workspaceID == id {
			out[id]++
		}
	}
	return out
}

func (r *MemoryDefinitionRepo) List(_ context.Context, workspaceID string) ([]*agentsv1.Automation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*agentsv1.Automation, 0)
	for _, definition := range r.byID {
		a := definition.automation
		if a.GetWorkspaceId() == workspaceID {
			out = append(out, definition.snapshot())
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].GetName() < out[j].GetName() })
	return out, nil
}

func (r *MemoryDefinitionRepo) ListAll(_ context.Context) ([]*agentsv1.Automation, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*agentsv1.Automation, 0, len(r.byID))
	for _, definition := range r.byID {
		out = append(out, definition.snapshot())
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].GetWorkspaceId() == out[j].GetWorkspaceId() {
			return out[i].GetName() < out[j].GetName()
		}
		return out[i].GetWorkspaceId() < out[j].GetWorkspaceId()
	})
	return out, nil
}

func (r *MemoryDefinitionRepo) Get(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, error) {
	a, _, err := r.GetVersioned(ctx, workspaceID, name)
	return a, err
}

func (r *MemoryDefinitionRepo) GetVersioned(_ context.Context, workspaceID, name string) (*agentsv1.Automation, string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	definition, ok := r.byID[automationID(workspaceID, name)]
	if !ok {
		return nil, "", ErrAutomationNotFound
	}
	return definition.snapshot(), definition.version, nil
}

func (r *MemoryDefinitionRepo) Create(ctx context.Context, automation *agentsv1.Automation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := automationID(automation.GetWorkspaceId(), automation.GetName())
	if _, exists := r.byID[id]; exists {
		return ErrAutomationAlreadyExists
	}
	workspaceID := automation.GetWorkspaceId()
	if err := quota.Check(ctx, r.limits, workspaceID, agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS, int(r.count(workspaceID)[workspaceID])); err != nil {
		return err
	}
	r.byID[id] = versionedDefinition{proto.Clone(automation).(*agentsv1.Automation), uuid.NewString()}
	return nil
}

func (r *MemoryDefinitionRepo) Update(ctx context.Context, automation *agentsv1.Automation) error {
	_, err := r.update(ctx, automation, "")
	return err
}

func (r *MemoryDefinitionRepo) UpdateIfVersion(ctx context.Context, automation *agentsv1.Automation, expectedVersion string) (string, error) {
	if expectedVersion == "" {
		return "", ErrAutomationVersionConflict
	}
	return r.update(ctx, automation, expectedVersion)
}

func (r *MemoryDefinitionRepo) update(_ context.Context, automation *agentsv1.Automation, expectedVersion string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := automationID(automation.GetWorkspaceId(), automation.GetName())
	definition, exists := r.byID[id]
	if !exists {
		return "", ErrAutomationNotFound
	}
	if expectedVersion != "" && expectedVersion != definition.version {
		return "", ErrAutomationVersionConflict
	}
	version := uuid.NewString()
	r.byID[id] = versionedDefinition{proto.Clone(automation).(*agentsv1.Automation), version}
	return version, nil
}

func (r *MemoryDefinitionRepo) Delete(_ context.Context, workspaceID, name string) (*agentsv1.Automation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id := automationID(workspaceID, name)
	a, ok := r.byID[id]
	if !ok {
		return nil, ErrAutomationNotFound
	}
	delete(r.byID, id)
	return a.snapshot(), nil
}

type MemoryRunRepo struct {
	mu   sync.RWMutex
	byID map[string]*agentsv1.AutomationRun
}

func NewMemoryRunRepo() *MemoryRunRepo {
	return &MemoryRunRepo{byID: make(map[string]*agentsv1.AutomationRun)}
}

func (r *MemoryRunRepo) Save(_ context.Context, run *agentsv1.AutomationRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byID[run.GetId()] = proto.Clone(run).(*agentsv1.AutomationRun)
	return nil
}

func (r *MemoryRunRepo) Get(_ context.Context, workspaceID, id string) (*agentsv1.AutomationRun, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	run, ok := r.byID[id]
	if !ok || run.GetWorkspaceId() != workspaceID {
		return nil, ErrRunNotFound
	}
	return proto.Clone(run).(*agentsv1.AutomationRun), nil
}

func (r *MemoryRunRepo) List(_ context.Context, workspaceID, automationName string, pageSize int32, pageToken string) ([]*agentsv1.AutomationRun, string, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*agentsv1.AutomationRun, 0, len(r.byID))
	for _, run := range r.byID {
		if run.GetWorkspaceId() != workspaceID {
			continue
		}
		if automationName != "" && run.GetAutomationName() != automationName {
			continue
		}
		out = append(out, proto.Clone(run).(*agentsv1.AutomationRun))
	}
	slices.SortFunc(out, func(a, b *agentsv1.AutomationRun) int { return compareRuns(b, a) })
	page, next := paginateRuns(out, pageSize, pageToken)
	return page, next, nil
}

func (r *MemoryRunRepo) ListByTimeRange(_ context.Context, workspaceID, automationName string, start, end time.Time) ([]*agentsv1.AutomationRun, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*agentsv1.AutomationRun, 0)
	for _, run := range r.byID {
		if workspaceID != "" && run.GetWorkspaceId() != workspaceID {
			continue
		}
		if automationName != "" && run.GetAutomationName() != automationName {
			continue
		}
		started := run.GetStartedAt().AsTime()
		if started.Before(start) || !started.Before(end) {
			continue
		}
		out = append(out, proto.Clone(run).(*agentsv1.AutomationRun))
	}
	slices.SortFunc(out, compareRuns)
	return out, nil
}

func (r *MemoryRunRepo) ListStaleRunning(_ context.Context, before time.Time) ([]*agentsv1.AutomationRun, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*agentsv1.AutomationRun, 0)
	for _, run := range r.byID {
		if run.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING {
			continue
		}
		if run.GetStartedAt().AsTime().Before(before) {
			out = append(out, proto.Clone(run).(*agentsv1.AutomationRun))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].GetId() < out[j].GetId() })
	return out, nil
}

func (r *MemoryRunRepo) ListWaitingBySession(_ context.Context, appName, userID, sessionID string) ([]*agentsv1.AutomationRun, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*agentsv1.AutomationRun, 0)
	for _, run := range r.byID {
		if run.GetStatus() != agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT {
			continue
		}
		if run.GetSessionAppName() == appName && run.GetSessionUserId() == userID && run.GetSessionId() == sessionID {
			out = append(out, proto.Clone(run).(*agentsv1.AutomationRun))
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].GetId() < out[j].GetId() })
	return out, nil
}

type MemoryStepRunRepo struct {
	mu   sync.RWMutex
	byID map[string]*agentsv1.AutomationStepRun
}

func NewMemoryStepRunRepo() *MemoryStepRunRepo {
	return &MemoryStepRunRepo{byID: make(map[string]*agentsv1.AutomationStepRun)}
}

func (r *MemoryStepRunRepo) Save(_ context.Context, stepRun *agentsv1.AutomationStepRun) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byID[stepRun.GetId()] = proto.Clone(stepRun).(*agentsv1.AutomationStepRun)
	return nil
}

func (r *MemoryStepRunRepo) Get(_ context.Context, workspaceID, id string) (*agentsv1.AutomationStepRun, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	stepRun, ok := r.byID[id]
	if !ok || stepRun.GetWorkspaceId() != workspaceID {
		return nil, ErrStepRunNotFound
	}
	return proto.Clone(stepRun).(*agentsv1.AutomationStepRun), nil
}

func (r *MemoryStepRunRepo) ListByRun(_ context.Context, workspaceID, runID string) ([]*agentsv1.AutomationStepRun, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*agentsv1.AutomationStepRun, 0)
	for _, stepRun := range r.byID {
		if stepRun.GetWorkspaceId() == workspaceID && stepRun.GetRunId() == runID {
			out = append(out, proto.Clone(stepRun).(*agentsv1.AutomationStepRun))
		}
	}
	slices.SortFunc(out, func(a, b *agentsv1.AutomationStepRun) int {
		return cmp.Or(cmp.Compare(a.GetOrder(), b.GetOrder()), a.GetStartedAt().AsTime().Compare(b.GetStartedAt().AsTime()), cmp.Compare(a.GetId(), b.GetId()))
	})
	return out, nil
}

// compareRuns orders runs by start, oldest first, at the precision of the page
// token.
func compareRuns(a, b *agentsv1.AutomationRun) int {
	return cmp.Or(cmp.Compare(a.GetStartedAt().AsTime().UnixMilli(), b.GetStartedAt().AsTime().UnixMilli()), cmp.Compare(a.GetId(), b.GetId()))
}

// paginateRuns applies the same (started_at, id) cursor as the PostgreSQL repo to
// an already-sorted (started_at desc, id desc) slice, so tests exercise the
// production token semantics. started_at compares at millisecond precision,
// matching what the token keeps.
func paginateRuns(items []*agentsv1.AutomationRun, pageSize int32, pageToken string) ([]*agentsv1.AutomationRun, string) {
	pageSize = ClampRunPageSize(pageSize)
	start := 0
	if after, afterID, ok := DecodeRunPageToken(pageToken); ok {
		afterMs := after.UnixMilli()
		for start < len(items) {
			run := items[start]
			ms := run.GetStartedAt().AsTime().UnixMilli()
			if ms < afterMs || (ms == afterMs && run.GetId() < afterID) {
				break
			}
			start++
		}
	}
	if start >= len(items) {
		return nil, ""
	}
	end := min(start+int(pageSize), len(items))
	next := ""
	if end < len(items) {
		last := items[end-1]
		next = EncodeRunPageToken(last.GetStartedAt().AsTime(), last.GetId())
	}
	return items[start:end], next
}
