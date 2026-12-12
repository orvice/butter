package runner

import (
	"context"
	"fmt"
	"sync"

	"google.golang.org/adk/v2/model"

	internalagent "go.orx.me/apps/butter/internal/agent"
	"go.orx.me/apps/butter/internal/modelgroup"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type groupSnapshotKey struct {
	workspaceID string
	groupID     string
}

// groupSnapshotRuntime holds hot-reloadable snapshots and shared rotation for all groups.
// Registry survives ReloadProtoAgents; AtomicSnapshot.Store on reload updates the next generation.
type groupSnapshotRuntime struct {
	mu        sync.Mutex
	registry  *modelgroup.Registry
	recorder  modelgroup.Recorder
	snapshots map[groupSnapshotKey]*modelgroup.AtomicSnapshot
}

func newGroupSnapshotRuntime(recorder modelgroup.Recorder) *groupSnapshotRuntime {
	if recorder == nil {
		recorder = modelgroup.NopRecorder{}
	}
	return &groupSnapshotRuntime{
		registry:  modelgroup.NewRegistry(),
		recorder:  recorder,
		snapshots: make(map[groupSnapshotKey]*modelgroup.AtomicSnapshot),
	}
}

// SetGroupRecorder assigns the attempt recorder used for generation logging and tracing.
func (s *Service) SetGroupRecorder(rec modelgroup.Recorder) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groupRuntime == nil {
		s.groupRuntime = newGroupSnapshotRuntime(rec)
		return
	}
	if rec == nil {
		rec = modelgroup.NopRecorder{}
	}
	s.groupRuntime.recorder = rec
}

// GroupRegistry returns the process-wide rotation registry shared by all group routers.
func (s *Service) GroupRegistry() *modelgroup.Registry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groupRuntime == nil {
		s.groupRuntime = newGroupSnapshotRuntime(nil)
	}
	return s.groupRuntime.registry
}

func (s *Service) modelGroupWire() *internalagent.ModelGroupWire {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.groupRuntime == nil {
		s.groupRuntime = newGroupSnapshotRuntime(nil)
	}
	return &internalagent.ModelGroupWire{
		Groups:  s.modelGroups,
		Factory: s.groupRuntime,
	}
}

func (g *groupSnapshotRuntime) GroupLLM(workspaceID, groupID string) model.LLM {
	key := groupSnapshotKey{workspaceID: workspaceID, groupID: groupID}
	g.mu.Lock()
	snap, ok := g.snapshots[key]
	if !ok {
		snap = modelgroup.NewAtomicSnapshot(modelgroup.Snapshot{WorkspaceID: workspaceID, GroupID: groupID})
		g.snapshots[key] = snap
	}
	g.mu.Unlock()
	return modelgroup.NewLLM(snap, g.registry, g.recorder)
}

func (s *Service) refreshGroupSnapshots(ctx context.Context, groups []agentsv1.ModelGroup, providers []agentsv1.ModelProvider) error {
	s.mu.Lock()
	if s.groupRuntime == nil {
		s.groupRuntime = newGroupSnapshotRuntime(nil)
	}
	rt := s.groupRuntime
	s.mu.Unlock()

	keep := make([]modelgroup.GroupKey, 0, len(groups))
	keepSnapshots := make(map[groupSnapshotKey]struct{}, len(groups))
	for i := range groups {
		g := &groups[i]
		if len(g.GetMembers()) == 0 {
			continue
		}
		workspaceID := g.GetWorkspaceId()
		wsProviders := internalagent.ProvidersForWorkspace(providers, workspaceID)
		snap, err := internalagent.BuildGroupSnapshot(ctx, g, wsProviders)
		if err != nil {
			return fmt.Errorf("model group %q: %w", g.GetGroupId(), err)
		}
		key := groupSnapshotKey{workspaceID: workspaceID, groupID: g.GetGroupId()}
		keep = append(keep, modelgroup.GroupKey{WorkspaceID: workspaceID, GroupID: g.GetGroupId()})
		keepSnapshots[key] = struct{}{}
		rt.mu.Lock()
		atomic, ok := rt.snapshots[key]
		if !ok {
			atomic = modelgroup.NewAtomicSnapshot(snap)
			rt.snapshots[key] = atomic
		} else {
			atomic.Store(snap)
		}
		rt.mu.Unlock()
	}
	rt.mu.Lock()
	for key := range rt.snapshots {
		if _, ok := keepSnapshots[key]; !ok {
			delete(rt.snapshots, key)
		}
	}
	rt.mu.Unlock()
	rt.registry.Retain(keep)
	return nil
}
