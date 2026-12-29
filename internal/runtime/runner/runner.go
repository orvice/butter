package runner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"butterfly.orx.me/core/log"
	"github.com/achetronic/adk-utils-go/plugin/contextguard"
	"github.com/google/uuid"
	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/artifact"
	"google.golang.org/adk/v2/memory"
	adkrunner "google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/adk/v2/tool/skilltoolset"
	"google.golang.org/genai"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/a2ui"
	internalagent "go.orx.me/apps/butter/internal/agent"
	"go.orx.me/apps/butter/internal/agentfiletool"
	"go.orx.me/apps/butter/internal/memorytool"
	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	"go.orx.me/apps/butter/internal/runtime/eventcommit"
	"go.orx.me/apps/butter/internal/runtime/interrupt"
	"go.orx.me/apps/butter/internal/runtime/mem0memory"
	"go.orx.me/apps/butter/internal/runtime/memoryhook"
	"go.orx.me/apps/butter/internal/runtime/tracing"
	"go.orx.me/apps/butter/internal/skilltool"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// errRunnerServiceClosed rejects a turn that starts after Service.Close: the
// registry and every connection its agents held are gone, so no new work may
// begin even for an agent that never owned resources (a builder agent).
var errRunnerServiceClosed = errors.New("runner service is closed")

// isRunnableAgent reports whether an agent with the given lifecycle status may
// enter the runner registry. Only ACTIVE agents (and legacy UNSPECIFIED rows
// created before the lifecycle field existed, treated as active) are runnable;
// PROVISIONING, ERROR, DELETING, DELETED, and MIGRATION_REQUIRED agents are
// excluded so tombstoned or half-provisioned agents can never be invoked or
// used as dependencies (issue #218).
func isRunnableAgent(status agentsv1.AgentLifecycleStatus) bool {
	switch status {
	case agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_ACTIVE,
		agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_UNSPECIFIED:
		return true
	default:
		return false
	}
}

// InvocationRecorder receives a per-Run record at start (status=RUNNING) and
// again at completion (status=SUCCEEDED/FAILED). Save must be idempotent /
// upsert by Invocation.Id.
type InvocationRecorder interface {
	Save(ctx context.Context, inv *agentsv1.Invocation) error
}

// AgentStatus holds a snapshot of an agent's configuration for display.
type AgentStatus struct {
	Name        string
	Description string
	MCPServers  []string
	SubAgents   []*AgentStatus
}

// AgentBuilderFunc is a function that builds an agent with a specific model.
// It is used for agents that cannot be rebuilt from proto (e.g., system agent).
type AgentBuilderFunc func(ctx context.Context, model string) (agent.Agent, error)

// Service manages an agent registry and per-channel ADK runners.
type Service struct {
	agents           map[string]agent.Agent
	agentsProto      map[string]*agentsv1.Agent          // original proto configs keyed by name
	agentResources   map[string]*internalagent.Resources // live MCP connections each agent owns, keyed by name
	agentBuilders    map[string]AgentBuilderFunc         // dynamic builder funcs keyed by agent name
	providers        []agentsv1.ModelProvider            // model providers for runtime resolution
	modelGroups      []agentsv1.ModelGroup               // workspace model groups for failover routing
	mcpRegistry      []agentsv1.MCPServer
	remoteAgents     []agentsv1.RemoteAgent
	daemonRegistry   *daemon.Registry
	sessionSvc       session.Service
	memorySvc        memory.Service
	artifactSvc      artifact.Service
	toolsetDeps      toolsetDeps
	basePluginConfig adkrunner.PluginConfig
	pluginConfigs    map[string]adkrunner.PluginConfig // by workspace; see buildPluginConfigs
	unavailable      map[string]struct{}               // names of the agents that could not be built
	mcpHTTPFactory   internalagent.MCPHTTPClientFactory
	boxBuilders      *internalagent.BoxAgentBuilders

	mu           sync.Mutex
	runtimeCache runtimeCache
	// closed is set by Close: a turn that resolves an agent afterwards fails
	// instead of spinning on retired resources.
	closed bool
	// admission is the service-wide lease every turn holds from admission to
	// return. It is taken under s.mu, the same lock Close uses to set closed
	// and retire it, so admission and shutdown have one linearization point:
	// a turn that got the lease runs to completion, a turn that did not is
	// refused — including an agent with no resources of its own (a builder
	// agent), whose nil owner can never fail Acquire.
	admission *internalagent.Resources

	invRecorder InvocationRecorder

	groupRuntime *groupSnapshotRuntime

	listenerMu    sync.Mutex
	turnListeners []TurnListener

	// memoryHooks performs Memory Recall before and Memory Capture after
	// each turn (ADR-0013); nil disables both.
	memoryHooks *memoryhook.Hooks

	cancelMu  sync.Mutex
	cancelers map[string]cancelEntry

	sessionTurnMu    sync.Mutex
	sessionTurnLocks map[string]*sessionTurnLock
}

// TurnListener observes the outcome of every agent turn, whatever the entry
// point (channel, RPC, cron). The cron scheduler registers one to close
// WAITING_INPUT executions when a reply completes a paused workflow
// (ADR 0003). Listeners run synchronously after the turn and must not block.
type TurnListener func(ctxInfo *agentsv1.ContextInfo, turn *TurnResult, runErr error)

// SetMemoryHooks wires Workspace/Agent Memory recall and capture into every
// turn. Call it during bootstrap, before the service handles turns.
func (s *Service) SetMemoryHooks(h *memoryhook.Hooks) { s.memoryHooks = h }

// AddTurnListener registers a listener called after every turn.
func (s *Service) AddTurnListener(fn TurnListener) {
	if fn == nil {
		return
	}
	s.listenerMu.Lock()
	defer s.listenerMu.Unlock()
	s.turnListeners = append(s.turnListeners, fn)
}

// notifyTurnListeners fans the finished turn out to every listener.
func (s *Service) notifyTurnListeners(ctxInfo *agentsv1.ContextInfo, turn *TurnResult, runErr error) {
	s.listenerMu.Lock()
	listeners := slices.Clone(s.turnListeners)
	s.listenerMu.Unlock()
	for _, fn := range listeners {
		fn(ctxInfo, turn, runErr)
	}
}

type cancelEntry struct {
	cancel      context.CancelFunc
	workspaceID string
}

// SetInvocationRecorder attaches a recorder that observes every Run call.
// Passing nil disables recording.
func (s *Service) SetInvocationRecorder(rec InvocationRecorder) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invRecorder = rec
}

func (s *Service) recorder() InvocationRecorder {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.invRecorder
}

type invocationRecordingDisabledKey struct{}

// WithoutInvocationRecording marks a run whose Invocation lifecycle is
// already owned by an outer coordinator. Session execution is unchanged, but
// runner-level persistence is skipped so it cannot overwrite async metadata
// such as request_id or misclassify explicit cancellation.
func WithoutInvocationRecording(ctx context.Context) context.Context {
	return context.WithValue(ctx, invocationRecordingDisabledKey{}, true)
}

func invocationRecordingDisabled(ctx context.Context) bool {
	disabled, _ := ctx.Value(invocationRecordingDisabledKey{}).(bool)
	return disabled
}

// CancelInvocation signals the in-flight invocation with the given id to stop.
// workspaceID scopes the cancel to the caller's tenant: an empty value is the
// admin/system path and may cancel any invocation, otherwise the invocation
// must have been started in the same workspace. Returns true if the
// invocation was found and the cancel signal was delivered.
func (s *Service) CancelInvocation(id, workspaceID string) bool {
	s.cancelMu.Lock()
	entry, ok := s.cancelers[id]
	s.cancelMu.Unlock()
	if !ok {
		return false
	}
	if workspaceID != "" && entry.workspaceID != workspaceID {
		return false
	}
	entry.cancel()
	return true
}

func (s *Service) registerCancel(id, workspaceID string, cancel context.CancelFunc) {
	s.cancelMu.Lock()
	if s.cancelers == nil {
		s.cancelers = make(map[string]cancelEntry)
	}
	s.cancelers[id] = cancelEntry{cancel: cancel, workspaceID: workspaceID}
	s.cancelMu.Unlock()
}

func (s *Service) deregisterCancel(id string) {
	s.cancelMu.Lock()
	delete(s.cancelers, id)
	s.cancelMu.Unlock()
}

type sessionTurnLock struct {
	token chan struct{}
	refs  int
}

func (s *Service) acquireSessionTurn(ctx context.Context, appName, userID, sessionID string) (func(), error) {
	key := appName + "\x00" + userID + "\x00" + sessionID

	s.sessionTurnMu.Lock()
	if s.sessionTurnLocks == nil {
		s.sessionTurnLocks = make(map[string]*sessionTurnLock)
	}
	entry := s.sessionTurnLocks[key]
	if entry == nil {
		entry = &sessionTurnLock{token: make(chan struct{}, 1)}
		entry.token <- struct{}{}
		s.sessionTurnLocks[key] = entry
	}
	entry.refs++
	s.sessionTurnMu.Unlock()

	select {
	case <-ctx.Done():
		s.releaseSessionTurnRef(key, entry)
		return nil, ctx.Err()
	case <-entry.token:
		return func() {
			entry.token <- struct{}{}
			s.releaseSessionTurnRef(key, entry)
		}, nil
	}
}

func (s *Service) releaseSessionTurnRef(key string, entry *sessionTurnLock) {
	s.sessionTurnMu.Lock()
	defer s.sessionTurnMu.Unlock()
	entry.refs--
	if entry.refs == 0 && s.sessionTurnLocks[key] == entry {
		delete(s.sessionTurnLocks, key)
	}
}

// NewService builds the agent registry from proto configs.
//
// artifactSvc is optional; pass nil to run without artifact persistence (ADK
// then no-ops artifact reads/writes inside agent tools).
func NewService(ctx context.Context, agents []agentsv1.Agent, providers []agentsv1.ModelProvider, modelGroups []agentsv1.ModelGroup, mcpRegistry []agentsv1.MCPServer, remoteAgentRegistry []agentsv1.RemoteAgent, daemonRegistry *daemon.Registry, sessionSvc session.Service, memorySvc memory.Service, artifactSvc artifact.Service, pluginConfig adkrunner.PluginConfig) (*Service, error) {
	return NewServiceWithMCPHTTPClientFactory(ctx, agents, providers, modelGroups, mcpRegistry, remoteAgentRegistry, daemonRegistry, sessionSvc, memorySvc, artifactSvc, nil, 0, nil, pluginConfig, nil, nil)
}

// NewServiceWithMCPHTTPClientFactory builds the agent registry with a shared
// MCP HTTP client factory used by runtime toolsets and optional box-backed
// agent builders (the ButterBox bridges for PI and CURSOR agents, ADR-0011 /
// ADR-0012).
func NewServiceWithMCPHTTPClientFactory(ctx context.Context, agents []agentsv1.Agent, providers []agentsv1.ModelProvider, modelGroups []agentsv1.ModelGroup, mcpRegistry []agentsv1.MCPServer, remoteAgentRegistry []agentsv1.RemoteAgent, daemonRegistry *daemon.Registry, sessionSvc session.Service, memorySvc memory.Service, artifactSvc artifact.Service, agentFileRepo agentfile.Repository, agentFileMaxBytes int64, skillRepo skillrepo.Repository, pluginConfig adkrunner.PluginConfig, mcpHTTPFactory internalagent.MCPHTTPClientFactory, boxBuilders *internalagent.BoxAgentBuilders) (*Service, error) {
	logger := log.FromContext(ctx)
	registry := make(map[string]agent.Agent, len(agents))
	unavailable := make(map[string]struct{})
	protoRegistry := make(map[string]*agentsv1.Agent, len(agents))
	resources := make(map[string]*internalagent.Resources, len(agents))
	deps := toolsetDeps{agentFileRepo: agentFileRepo, agentFileMaxBytes: agentFileMaxBytes, skillRepo: skillRepo}
	if ms, ok := memorySvc.(*mem0memory.Service); ok {
		deps.memory = ms
	}
	toolsetFactory := newToolsetFactory(deps)

	// Validate model alias uniqueness.
	if err := internalagent.ValidateModelAliases(providers); err != nil {
		return nil, fmt.Errorf("model config validation: %w", err)
	}

	logger.Info("building agent registry", "agent_count", len(agents))

	svc := &Service{
		agents:       nil,
		modelGroups:  append([]agentsv1.ModelGroup(nil), modelGroups...),
		providers:    providers,
		groupRuntime: newGroupSnapshotRuntime(modelgroup.DefaultRecorder()),
		runtimeCache: newRuntimeCache(),
		admission:    &internalagent.Resources{},
	}
	if err := svc.refreshGroupSnapshots(ctx, modelGroups, providers); err != nil {
		return nil, err
	}
	wire := svc.modelGroupWire()

	wsPools := buildWorkspacePools(agents)

	for i := range agents {
		name := agents[i].GetName()
		if !isRunnableAgent(agents[i].GetLifecycleStatus()) {
			logger.Warn("skipping non-runnable agent", "agent", name,
				"workspace_id", agents[i].GetWorkspaceId(), "lifecycle_status", agents[i].GetLifecycleStatus().String())
			continue
		}

		logger.Info("building agent from proto",
			"agent", name,
			"type", agents[i].GetType().String(),
			"description", agents[i].GetDescription(),
		)

		if prev, ok := protoRegistry[name]; ok {
			_ = closeOwnedResources(logger, resources)
			return nil, fmt.Errorf("agent name %q is used by both workspace %q and workspace %q: agent names must be unique across workspaces", name, prev.GetWorkspaceId(), agents[i].GetWorkspaceId())
		}

		a, res, err := internalagent.NewFromProtoWithToolsetFactory(ctx, &agents[i], providers, mcpRegistry, remoteAgentRegistry, daemonRegistry, mcpHTTPFactory, toolsetFactory, boxBuilders, wire, wsPools[agents[i].GetWorkspaceId()])
		if err != nil {
			// One agent that cannot be built must not keep the others, which
			// may be other workspaces', from starting.
			logger.Error("agent is unavailable: it cannot be built", "agent", name, "workspace_id", agents[i].GetWorkspaceId(), "err", err)
			unavailable[name] = struct{}{}
			continue
		}
		registry[name] = a
		resources[name] = res
		protoRegistry[name] = &agents[i]
		logger.Info("agent registered", "agent", name)
	}

	pluginConfigs, err := buildPluginConfigs(ctx, pluginConfig, protoRegistry, providers, modelGroups, wire)
	if err != nil {
		_ = closeOwnedResources(logger, resources)
		return nil, err
	}

	svc.agents = registry
	svc.agentsProto = protoRegistry
	svc.agentResources = resources
	svc.agentBuilders = make(map[string]AgentBuilderFunc)
	svc.providers = providers
	svc.mcpRegistry = mcpRegistry
	svc.remoteAgents = remoteAgentRegistry
	svc.daemonRegistry = daemonRegistry
	svc.sessionSvc = sessionSvc
	svc.memorySvc = memorySvc
	svc.artifactSvc = artifactSvc
	svc.toolsetDeps = deps
	svc.basePluginConfig = pluginConfig
	svc.pluginConfigs = pluginConfigs
	svc.unavailable = unavailable
	svc.mcpHTTPFactory = mcpHTTPFactory
	svc.boxBuilders = boxBuilders

	logger.Info("agent registry ready", "total_agents", len(registry))

	return svc, nil
}

// toolsetDeps bundles the backends the ToolsetFactory needs to build per-agent
// built-in toolsets (agent files, skills). They travel together through every
// agent-build path — initial construction, reload, and model override — so
// they are grouped rather than threaded loose.
type toolsetDeps struct {
	agentFileRepo     agentfile.Repository
	agentFileMaxBytes int64
	skillRepo         skillrepo.Repository
	// memory backs the search_memory / add_memory tools (ADR-0013 §7); nil
	// when the runner's memory service is not the mem0-backed one.
	memory *mem0memory.Service
}

func newToolsetFactory(deps toolsetDeps) internalagent.ToolsetFactory {
	if deps.agentFileRepo == nil && deps.skillRepo == nil && deps.memory == nil {
		return nil
	}
	return func(ctx context.Context, pb *agentsv1.Agent) ([]tool.Toolset, error) {
		var toolsets []tool.Toolset
		if mounts := pb.GetConfig().GetFileMounts(); deps.agentFileRepo != nil && len(mounts) > 0 {
			ts, err := agentfiletool.NewToolset(deps.agentFileRepo, mounts, deps.agentFileMaxBytes)
			if err != nil {
				return nil, err
			}
			if ts != nil {
				toolsets = append(toolsets, ts)
			}
		}
		// The skill source is bound to the agent's workspace, so agents
		// without a workspace binding (e.g. dynamic builder agents) get no
		// skill toolset and no catalog injection.
		if skills := pb.GetConfig().GetSkills(); deps.skillRepo != nil && pb.GetWorkspaceId() != "" && len(skills) > 0 {
			src := skilltool.NewSource(deps.skillRepo, pb.GetWorkspaceId(), skills)
			ts, err := skilltoolset.New(ctx, skilltoolset.Config{Source: src})
			if err != nil {
				return nil, fmt.Errorf("create skill toolset: %w", err)
			}
			toolsets = append(toolsets, ts)
		}
		// Memory tools are built for every LLM agent that enables them and
		// offered per turn only when that agent is the invocation's root.
		if mc := pb.GetConfig().GetMemory(); deps.memory != nil && mc.GetEnabled() && mc.GetEnableTools() {
			ts, err := memorytool.NewToolset(deps.memory, pb.GetAgentId())
			if err != nil {
				return nil, err
			}
			if ts != nil {
				toolsets = append(toolsets, ts)
			}
		}
		return toolsets, nil
	}
}

// buildPluginConfigs returns the plugins of each workspace: base, and what the
// context guard needs. A guard finds an agent's settings, the model that
// summarizes for it among them, by the agent's name, so it must not know the
// agents of another workspace.
func buildPluginConfigs(ctx context.Context, base adkrunner.PluginConfig, agents map[string]*agentsv1.Agent, providers []agentsv1.ModelProvider, modelGroups []agentsv1.ModelGroup, wire *internalagent.ModelGroupWire) (map[string]adkrunner.PluginConfig, error) {
	byWorkspace := make(map[string][]*agentsv1.Agent)
	for i := range providers {
		byWorkspace[providers[i].GetWorkspaceId()] = nil // its capacities are checked even without an agent
	}
	for _, a := range agents {
		byWorkspace[a.GetWorkspaceId()] = append(byWorkspace[a.GetWorkspaceId()], a)
	}
	configs := make(map[string]adkrunner.PluginConfig, len(byWorkspace))
	for workspaceID, agents := range byWorkspace {
		guard, err := buildContextGuardPlugin(ctx, workspaceID, agents, providers, modelGroups, wire)
		if err != nil {
			return nil, fmt.Errorf("building context guard plugin: %w", err)
		}
		config := mergePluginConfigs(base, guard)
		if len(guard.Plugins) > 0 {
			// After the guard, whose work it reports.
			config = mergePluginConfigs(config, newCompactionNotifierPlugin())
		}
		configs[workspaceID] = config
	}
	return configs, nil
}

// buildContextGuardPlugin builds a contextguard plugin for the agents of one
// workspace that have context_guard configured.
func buildContextGuardPlugin(ctx context.Context, workspaceID string, agents []*agentsv1.Agent, providers []agentsv1.ModelProvider, modelGroups []agentsv1.ModelGroup, wire *internalagent.ModelGroupWire) (adkrunner.PluginConfig, error) {
	logger := log.FromContext(ctx)

	// Collect all agents with context_guard config from the proto tree.
	type guardEntry struct {
		name      string
		modelName string
		cfg       *agentsv1.ContextGuardConfig
	}
	var entries []guardEntry
	var walk func(a *agentsv1.Agent)
	walk = func(a *agentsv1.Agent) {
		if cg := a.GetConfig().GetContextGuard(); cg != nil && cg.GetStrategy() != agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_UNSPECIFIED {
			if model := a.GetConfig().GetModel(); model != "" {
				entries = append(entries, guardEntry{
					name:      a.GetName(),
					modelName: model,
					cfg:       cg,
				})
			}
		}
		for _, sub := range a.GetSubAgents() {
			walk(sub)
		}
	}
	for _, a := range agents {
		walk(a)
	}

	embedded := newEmbeddedModelRegistry()
	registry, err := newConfiguredModelRegistry(workspaceID, providers, embedded)
	if err != nil {
		return adkrunner.PluginConfig{}, fmt.Errorf("configured model registry: %w", err)
	}
	if len(entries) == 0 {
		return adkrunner.PluginConfig{}, nil
	}

	guard := contextguard.New(registry)
	policies := make(map[string]contextGuardPolicy, len(entries))

	for _, e := range entries {
		m, err := internalagent.ResolveAgentModel(ctx, e.modelName, workspaceID, providers, wire)
		if err != nil {
			return adkrunner.PluginConfig{}, fmt.Errorf("resolving model %q for context guard on agent %q: %w", e.modelName, e.name, err)
		}

		var opts []contextguard.AgentOption
		configuredMaxTurns := int(e.cfg.GetMaxTurns())
		effectiveMaxTurns := 0
		switch e.cfg.GetStrategy() {
		case agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_THRESHOLD:
			// max_tokens is the Agent Context Override for the effective
			// context window; unset inherits the Model's capacity from the
			// registry (issue #322).
			if e.cfg.GetMaxTokens() > 0 {
				opts = append(opts, contextguard.WithMaxTokens(int(e.cfg.GetMaxTokens())))
			}
		case agentsv1.ContextGuardStrategy_CONTEXT_GUARD_STRATEGY_SLIDING_WINDOW:
			// max_turns is the content-entry trigger; 0 keeps the dependency's
			// default of 20. max_tokens is invalid with this strategy and is
			// rejected at write time (issue #322).
			effectiveMaxTurns = configuredMaxTurns
			if effectiveMaxTurns <= 0 {
				effectiveMaxTurns = 20
			}
			opts = append(opts, contextguard.WithSlidingWindow(effectiveMaxTurns))
		}

		policy := contextGuardPolicy{
			strategy:           e.cfg.GetStrategy(),
			agentOverride:      int(e.cfg.GetMaxTokens()),
			configuredMaxTurns: configuredMaxTurns,
			effectiveMaxTurns:  effectiveMaxTurns,
			configuredModelRef: e.modelName,
			workspaceID:        workspaceID,
		}
		if _, isGroup := modelgroup.ParseRef(e.modelName); isGroup {
			cap, capErr := registry.groupCapacityForGroup(e.modelName, workspaceID, modelGroups, providers, embedded.ContextWindow)
			if capErr != nil {
				return adkrunner.PluginConfig{}, fmt.Errorf("context guard on agent %q: %w", e.name, capErr)
			}
			policy.groupContextWindow = cap
		}
		guard.Add(e.name, m, opts...)
		policies[e.name] = policy
		logger.Info("context guard configured",
			"agent", e.name,
			"strategy", e.cfg.GetStrategy().String(),
			"max_turns", e.cfg.GetMaxTurns(),
			"max_tokens", e.cfg.GetMaxTokens(),
		)
	}

	loggerPC, err := newEffectiveContextWindowLoggerPlugin(registry, policies, modelGroups, providers)
	if err != nil {
		return adkrunner.PluginConfig{}, fmt.Errorf("effective context window logger: %w", err)
	}
	return mergePluginConfigs(loggerPC, guard.PluginConfig()), nil
}

// mergePluginConfigs returns a with the plugins of b after its own. The result
// shares no memory with a, which is merged once for every workspace.
func mergePluginConfigs(a, b adkrunner.PluginConfig) adkrunner.PluginConfig {
	merged := a
	merged.Plugins = slices.Concat(a.Plugins, b.Plugins)
	return merged
}

// RegisterAgent adds an agent to the registry. If an agent with the same name
// already exists, it is replaced and the replaced agent's MCP connections are
// closed.
func (s *Service) RegisterAgent(name string, ag agent.Agent) {
	s.mu.Lock()
	replaced := s.agentResources[name]
	delete(s.agentResources, name)
	s.agents[name] = ag
	s.mu.Unlock()
	_ = replaced.Close()
}

// RegisterAgentWithBuilder adds an agent with a builder function that can
// rebuild it with a different model. This is used for agents that are not
// proto-based (e.g., system agent) but still need to support model overrides.
func (s *Service) RegisterAgentWithBuilder(name string, ag agent.Agent, builder AgentBuilderFunc) {
	s.mu.Lock()
	replaced := s.agentResources[name]
	delete(s.agentResources, name)
	s.agents[name] = ag
	s.agentBuilders[name] = builder
	s.mu.Unlock()
	_ = replaced.Close()
}

// IsReservedAgentName reports whether name belongs to a dynamically registered
// builder agent (e.g. the built-in system agent). Proto agents must not use
// these names, as they would collide with the runtime entry.
func (s *Service) IsReservedAgentName(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.agentBuilders[name]
	return ok
}

// ModelGroups returns the last model-group snapshot passed to NewService or ReloadProtoAgents.
func (s *Service) ModelGroups() []agentsv1.ModelGroup {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]agentsv1.ModelGroup(nil), s.modelGroups...)
}

// ReloadProtoAgents rebuilds all proto-configured agents and refreshes runtime registries.
func (s *Service) ReloadProtoAgents(ctx context.Context, agents []agentsv1.Agent, providers []agentsv1.ModelProvider, modelGroups []agentsv1.ModelGroup, mcpRegistry []agentsv1.MCPServer, remoteAgentRegistry []agentsv1.RemoteAgent) error {
	logger := log.FromContext(ctx)
	registry := make(map[string]agent.Agent, len(agents))
	protoRegistry := make(map[string]*agentsv1.Agent, len(agents))
	resources := make(map[string]*internalagent.Resources, len(agents))
	unavailable := make(map[string]struct{})
	toolsetFactory := newToolsetFactory(s.toolsetDeps)

	if err := internalagent.ValidateModelAliases(providers); err != nil {
		return fmt.Errorf("model config validation: %w", err)
	}

	s.mu.Lock()
	reserved := make(map[string]struct{}, len(s.agentBuilders))
	for name := range s.agentBuilders {
		reserved[name] = struct{}{}
	}
	wasUnavailable := s.unavailable
	s.providers = providers
	s.modelGroups = append([]agentsv1.ModelGroup(nil), modelGroups...)
	s.mu.Unlock()

	if err := s.refreshGroupSnapshots(ctx, modelGroups, providers); err != nil {
		return err
	}
	wire := s.modelGroupWire()

	wsPools := buildWorkspacePools(agents)

	for i := range agents {
		name := agents[i].GetName()
		if !isRunnableAgent(agents[i].GetLifecycleStatus()) {
			logger.Warn("skipping non-runnable agent on reload", "agent", name,
				"workspace_id", agents[i].GetWorkspaceId(), "lifecycle_status", agents[i].GetLifecycleStatus().String())
			continue
		}
		if prev, ok := protoRegistry[name]; ok {
			_ = closeOwnedResources(logger, resources)
			return fmt.Errorf("agent name %q is used by both workspace %q and workspace %q: agent names must be unique across workspaces", name, prev.GetWorkspaceId(), agents[i].GetWorkspaceId())
		}
		if _, isReserved := reserved[name]; isReserved {
			logger.Warn("skipping proto agent that collides with a reserved builder name", "agent", name, "workspace_id", agents[i].GetWorkspaceId())
			continue
		}
		a, res, err := internalagent.NewFromProtoWithToolsetFactory(ctx, &agents[i], providers, mcpRegistry, remoteAgentRegistry, s.daemonRegistry, s.mcpHTTPFactory, toolsetFactory, s.boxBuilders, wire, wsPools[agents[i].GetWorkspaceId()])
		if err != nil {
			// The caller undoes the change that broke an agent. One that was
			// unavailable already is not its doing.
			if _, known := wasUnavailable[name]; known {
				logger.Error("agent is still unavailable", "agent", name, "workspace_id", agents[i].GetWorkspaceId(), "err", err)
				unavailable[name] = struct{}{}
				continue
			}
			_ = closeOwnedResources(logger, resources)
			return fmt.Errorf("rebuilding agent %q: %w", name, err)
		}
		registry[name] = a
		resources[name] = res
		protoRegistry[name] = &agents[i]
	}

	pluginConfigs, err := buildPluginConfigs(ctx, s.basePluginConfig, protoRegistry, providers, modelGroups, wire)
	if err != nil {
		_ = closeOwnedResources(logger, resources)
		return err
	}

	s.mu.Lock()

	for name, ag := range s.agents {
		if _, isProto := protoRegistry[name]; isProto {
			continue
		}
		if _, hasBuilder := s.agentBuilders[name]; hasBuilder {
			registry[name] = ag
		}
	}

	// The replaced agents and every model-overridden agent built against the
	// old generation lose their connections here. In-flight turns hold an
	// Acquire, so their connections close when the turn ends.
	retired := make(map[string]*internalagent.Resources, len(s.agentResources))
	for name, res := range s.agentResources {
		// A builder agent carried into the new registry keeps its agent and so
		// keeps its connections; every rebuilt or dropped agent's resources
		// are retired below.
		if _, kept := registry[name]; kept {
			if _, rebuilt := protoRegistry[name]; !rebuilt {
				resources[name] = res
				continue
			}
		}
		retired[name] = res
	}
	retiredOverrides := s.runtimeCache.reset()

	s.agents = registry
	s.agentsProto = protoRegistry
	s.agentResources = resources
	s.mcpRegistry = mcpRegistry
	s.remoteAgents = remoteAgentRegistry
	s.pluginConfigs = pluginConfigs
	s.unavailable = unavailable
	s.mu.Unlock()

	_ = closeOwnedResources(logger, retired)
	_ = closeOwnedResources(logger, retiredOverrides)

	logger.Info("runner service reloaded", "proto_agents", len(protoRegistry), "total_agents", len(registry))
	return nil
}

// Close releases the MCP connections the service's agents and its cached
// model-overridden agents hold. Turns still running keep their connections
// until they finish; after Close the service must not start new work.
func (s *Service) Close() error {
	s.mu.Lock()
	s.closed = true
	// Retired under the same lock that admits turns, so no turn can slip in
	// after this point, whatever it would be served by. The lease carries no
	// closers of its own, so retiring it here does no work under the lock.
	admissionErr := s.admissionLocked().Close()
	resources := s.agentResources
	overrides := s.runtimeCache.reset()
	s.agentResources = nil
	s.mu.Unlock()
	return errors.Join(
		admissionErr,
		closeOwnedResources(slog.Default(), resources),
		closeOwnedResources(slog.Default(), overrides),
	)
}

// admissionLocked returns the service-wide turn lease, creating it on first use
// so a zero-value Service (tests) still admits and refuses turns consistently.
// Callers must hold s.mu.
func (s *Service) admissionLocked() *internalagent.Resources {
	if s.admission == nil {
		s.admission = &internalagent.Resources{}
	}
	return s.admission
}

// admitTurn takes the service-wide lease a turn holds until it returns. The
// decision is made under s.mu, the lock Close takes to set closed and retire
// the lease, so admission and shutdown have exactly one linearization point:
// a turn that got the lease runs to completion, a turn that did not is refused.
//
// The lease is what makes this hold for builder agents too. They own no MCP
// resources, so their nil owner's Acquire always succeeds and cannot tell a
// live service from a closed one.
func (s *Service) admitTurn() (release func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, false
	}
	lease, acquired := s.admissionLocked().Acquire()
	if !acquired {
		return nil, false
	}
	return lease, true
}

// closeOwnedResources closes the resources of every named agent, logging each
// failure: a replacement or shutdown has to finish closing the rest even when
// one MCP server misbehaves.
func closeOwnedResources(logger *slog.Logger, resources map[string]*internalagent.Resources) error {
	if logger == nil {
		logger = slog.Default()
	}
	var errs []error
	for name, res := range resources {
		if res == nil {
			continue
		}
		if err := res.Close(); err != nil {
			logger.Error("closing agent MCP resources failed", "agent", name, "err", err)
			errs = append(errs, fmt.Errorf("agent %q: %w", name, err))
		}
	}
	return errors.Join(errs...)
}

// NewServiceForTest builds a Service whose registry contains only the given
// agent name → workspace_id entries. No ADK runtime is initialized — only the
// workspace lookup helpers are usable. Exposed for cross-package tests.
func NewServiceForTest(agents map[string]string) *Service {
	s := &Service{
		agents:      map[string]agent.Agent{},
		agentsProto: map[string]*agentsv1.Agent{},
	}
	for name, ws := range agents {
		s.agents[name] = nil
		s.agentsProto[name] = &agentsv1.Agent{Name: name, WorkspaceId: ws}
	}
	return s
}

// AgentNames returns all registered agent names. Callers exposing this list to
// tenant-scoped entry points (channels, A2A) must instead use
// AgentNamesForWorkspace to avoid leaking other workspaces' agents.
func (s *Service) AgentNames() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.agents))
	for name := range s.agents {
		names = append(names, name)
	}
	return names
}

// AgentNamesForWorkspace returns agent names whose proto config carries the
// given workspace_id. An empty workspaceID returns every registered agent
// (admin/system view).
func (s *Service) AgentNamesForWorkspace(workspaceID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.agentsProto))
	for name, p := range s.agentsProto {
		if workspaceID != "" && p.GetWorkspaceId() != workspaceID {
			continue
		}
		names = append(names, name)
	}
	return names
}

// HasAgent checks if an agent with the given name exists across all
// workspaces. Tenant-scoped callers should prefer HasAgentInWorkspace.
func (s *Service) HasAgent(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.agents[name]
	return ok
}

// HasAgentInWorkspace reports whether an agent with the given name exists and
// belongs to the given workspace_id. An empty workspaceID falls back to the
// global lookup (admin/system path).
func (s *Service) HasAgentInWorkspace(workspaceID, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.agents[name]; !ok {
		return false
	}
	if workspaceID == "" {
		return true
	}
	p, ok := s.agentsProto[name]
	if !ok {
		// Dynamically registered agents (no proto) currently have no workspace
		// binding — treat them as global and reject from a tenant context.
		return false
	}
	return p.GetWorkspaceId() == workspaceID
}

// ModelProviders returns the configured model providers.
func (s *Service) ModelProviders() []agentsv1.ModelProvider {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.providers
}

// GetAgentMeta returns the named agent's configured model, owning workspace
// and agent type in a single lookup. ok is false when the agent is unknown
// or has no proto config (dynamically registered agents). The lookup is by
// bare agent name: agent names are expected to be unique across workspaces
// in this iteration (see AGENTS.md), so the returned workspace is
// unambiguous.
func (s *Service) GetAgentMeta(name string) (model, workspaceID string, agentType agentsv1.AgentType, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pb, found := s.agentsProto[name]
	if !found {
		return "", "", agentsv1.AgentType_AGENT_TYPE_UNSPECIFIED, false
	}
	return pb.GetConfig().GetModel(), pb.GetWorkspaceId(), pb.GetType(), true
}

// GetAgentModel returns the model name configured for the named agent, or empty string.
func (s *Service) GetAgentModel(name string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	pb, ok := s.agentsProto[name]
	if !ok {
		return ""
	}
	return pb.GetConfig().GetModel()
}

// GetAgentStatus returns a status tree for the named agent, or nil if not found.
func (s *Service) GetAgentStatus(name string) *AgentStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	pb, ok := s.agentsProto[name]
	if !ok {
		return nil
	}
	mcpNamesByID := make(map[string]string, len(s.mcpRegistry))
	for i := range s.mcpRegistry {
		if id := s.mcpRegistry[i].GetId(); id != "" {
			mcpNamesByID[id] = s.mcpRegistry[i].GetName()
		}
	}
	pool := buildWorkspacePoolFromProtoRegistry(s.agentsProto, pb.GetWorkspaceId())
	return buildAgentStatusWithPool(pb, mcpNamesByID, pool)
}

func buildAgentStatusWithPool(pb *agentsv1.Agent, mcpNamesByID map[string]string, pool internalagent.AgentPool) *AgentStatus {
	st := &AgentStatus{
		Name:        pb.GetName(),
		Description: pb.GetDescription(),
	}
	seen := make(map[string]struct{})
	for _, srv := range pb.GetConfig().GetMcpServers() {
		st.MCPServers = append(st.MCPServers, srv.GetName())
		seen[srv.GetName()] = struct{}{}
	}
	for _, id := range pb.GetConfig().GetMcpServerIds() {
		name, ok := mcpNamesByID[id]
		if !ok {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		st.MCPServers = append(st.MCPServers, name)
		seen[name] = struct{}{}
	}
	for _, cid := range pb.GetChildAgentIds() {
		if child, ok := pool[cid]; ok {
			st.SubAgents = append(st.SubAgents, buildAgentStatusWithPool(child, mcpNamesByID, pool))
		}
	}
	return st
}

// buildWorkspacePools constructs per-workspace agent pools indexed by agent_id.
// Each workspace gets its own pool so that duplicate agent_ids in different
// workspaces cannot shadow each other.
func buildWorkspacePools(agents []agentsv1.Agent) map[string]internalagent.AgentPool {
	pools := make(map[string]internalagent.AgentPool)
	for i := range agents {
		ws := agents[i].GetWorkspaceId()
		id := agents[i].GetAgentId()
		if id == "" {
			continue
		}
		if pools[ws] == nil {
			pools[ws] = make(internalagent.AgentPool)
		}
		pools[ws][id] = &agents[i]
	}
	return pools
}

func buildWorkspacePoolFromProtoRegistry(protoRegistry map[string]*agentsv1.Agent, workspaceID string) internalagent.AgentPool {
	pool := make(internalagent.AgentPool)
	for _, pb := range protoRegistry {
		if pb.GetWorkspaceId() != workspaceID {
			continue
		}
		if id := pb.GetAgentId(); id != "" {
			pool[id] = pb
		}
	}
	return pool
}

// ClearSession deletes and recreates a session, effectively clearing its context.
func (s *Service) ClearSession(ctx context.Context, channelName, sessionID, userID string) error {
	// Delete the existing session (ignore not-found errors).
	_ = s.sessionSvc.Delete(ctx, &session.DeleteRequest{
		AppName:   channelName,
		UserID:    userID,
		SessionID: sessionID,
	})

	// Recreate an empty session with the same ID.
	_, err := s.sessionSvc.Create(ctx, &session.CreateRequest{
		AppName:   channelName,
		UserID:    userID,
		SessionID: sessionID,
	})
	return err
}

// GetSession retrieves the session for the given channel, session, and user.
func (s *Service) GetSession(ctx context.Context, channelName, sessionID, userID string) (session.Session, error) {
	resp, err := s.sessionSvc.Get(ctx, &session.GetRequest{
		AppName:   channelName,
		UserID:    userID,
		SessionID: sessionID,
	})
	if err != nil {
		return nil, err
	}
	return resp.Session, nil
}

func (s *Service) runtimeGenerationCurrent(generation uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runtimeCache.current(generation)
}

// buildOverriddenAgent creates (or returns cached) an agent with its model
// replaced, together with the resources that own its MCP connections. A false
// current result tells the caller to retry from a fresh runtime snapshot after
// a concurrent reload.
func (s *Service) buildOverriddenAgent(ctx context.Context, agentName, modelOverride string, expectedGeneration uint64) (agent.Agent, *internalagent.Resources, bool, error) {
	logger := log.FromContext(ctx)
	cacheKey := agentName + ":" + modelOverride
	s.mu.Lock()
	cached, cachedResources, cacheStatus := s.runtimeCache.overriddenAgent(expectedGeneration, cacheKey)
	if cacheStatus != runtimeCacheMiss {
		s.mu.Unlock()
		if cacheStatus == runtimeCacheHit {
			logger.Debug("using cached model-overridden agent",
				"agent", agentName,
				"model_override", modelOverride,
			)
			return cached, cachedResources, true, nil
		}
		return nil, nil, false, nil
	}
	pb, hasProto := s.agentsProto[agentName]
	builder, hasBuilder := s.agentBuilders[agentName]
	providers := s.providers
	mcpRegistry := s.mcpRegistry
	remoteAgents := s.remoteAgents
	deps := s.toolsetDeps
	daemonRegistry := s.daemonRegistry
	mcpHTTPFactory := s.mcpHTTPFactory
	boxBuilders := s.boxBuilders
	var pool internalagent.AgentPool
	if hasProto {
		pool = buildWorkspacePoolFromProtoRegistry(s.agentsProto, pb.GetWorkspaceId())
	}
	s.mu.Unlock()

	// Resolve for diagnostics and legacy builders. Proto construction must
	// retain the alias until it selects the provider: two providers can use
	// the same actual model ID with different credentials, endpoints or APIs.
	resolvedName, _ := internalagent.ResolveModelAlias(modelOverride, providers)
	logger.Info("building model-overridden agent",
		"agent", agentName,
		"model_override", modelOverride,
		"resolved_model", resolvedName,
	)

	var a agent.Agent
	var resources *internalagent.Resources
	var err error

	if hasProto {
		// Proto-based agent: clone proto and override model. Workflow agents
		// (loop/sequential/parallel) may have no config block at all.
		clone := proto.Clone(pb).(*agentsv1.Agent)
		if clone.Config == nil {
			clone.Config = &agentsv1.AgentConfig{}
		}
		clone.Config.Model = modelOverride
		a, resources, err = internalagent.NewFromProtoWithToolsetFactory(ctx, clone, providers, mcpRegistry, remoteAgents, daemonRegistry, mcpHTTPFactory, newToolsetFactory(deps), boxBuilders, s.modelGroupWire(), pool)
	} else if hasBuilder {
		if _, isGroup := modelgroup.ParseRef(modelOverride); isGroup {
			err = fmt.Errorf("model override %q: group refs require a workspace-configured agent, not built-in agent %q", modelOverride, agentName)
		} else {
			// Builder-based agent: rebuild with the resolved model.
			a, err = builder(ctx, resolvedName)
		}
	} else {
		err = fmt.Errorf("agent %q has no proto config or builder for model override", agentName)
	}

	if err != nil {
		// A failed proto build already closed what it opened; this covers a
		// constructor that reports both an agent and an error.
		_ = resources.Close()
		if !s.runtimeGenerationCurrent(expectedGeneration) {
			return nil, nil, false, nil
		}
		return nil, nil, true, err
	}

	s.mu.Lock()
	published, publishedResources, cacheStatus := s.runtimeCache.publishOverriddenAgent(expectedGeneration, cacheKey, a, resources)
	s.mu.Unlock()
	if cacheStatus == runtimeCacheStale {
		// A reload happened while building: this agent will never run, so its
		// connections must not survive the discarded build.
		_ = resources.Close()
		logger.Debug("discarding model-overridden agent built across runtime reload",
			"agent", agentName,
			"model_override", modelOverride,
			"generation", expectedGeneration,
		)
		return nil, nil, false, nil
	}
	if cacheStatus == runtimeCacheHit {
		// Another build published this key first; the cached one is in use.
		_ = resources.Close()
		return published, publishedResources, true, nil
	}

	logger.Info("model-overridden agent cached",
		"agent", agentName,
		"model_override", modelOverride,
		"resolved_model", resolvedName,
	)
	return published, publishedResources, true, nil
}

// getOrCreateRunner returns a runner for the given channel, agent, and model
// override. Runner construction happens outside the service lock; publication
// is fenced by the runtime generation captured with the Agent/plugin snapshot.
func (s *Service) getOrCreateRunner(ctx context.Context, channelName, agentName, modelOverride string, ag agent.Agent, expectedGeneration uint64) (*adkrunner.Runner, bool, error) {
	logger := log.FromContext(ctx)
	key := channelName + ":" + agentName + ":" + modelOverride

	s.mu.Lock()
	cached, cacheStatus := s.runtimeCache.runner(expectedGeneration, key)
	if cacheStatus != runtimeCacheMiss {
		s.mu.Unlock()
		if cacheStatus == runtimeCacheHit {
			logger.Debug("using cached ADK runner", "channel", channelName, "agent", agentName, "model_override", modelOverride)
			return cached, true, nil
		}
		return nil, false, nil
	}
	pluginConfig, ok := s.pluginConfigs[s.agentsProto[agentName].GetWorkspaceId()]
	if !ok { // a built-in agent, which has no workspace
		pluginConfig = s.basePluginConfig
	}
	sessionSvc := s.sessionSvc
	memorySvc := s.memorySvc
	artifactSvc := s.artifactSvc
	s.mu.Unlock()

	logger.Info("creating new ADK runner", "channel", channelName, "agent", agentName, "model_override", modelOverride)
	r, err := adkrunner.New(adkrunner.Config{
		AppName:         channelName,
		Agent:           ag,
		SessionService:  eventcommit.Service(a2ui.PersistCards(sessionSvc)),
		MemoryService:   memorySvc,
		ArtifactService: artifactSvc,
		PluginConfig:    pluginConfig,
	})
	if err != nil {
		if !s.runtimeGenerationCurrent(expectedGeneration) {
			return nil, false, nil
		}
		return nil, true, fmt.Errorf("creating runner for channel %q: %w", channelName, err)
	}

	s.mu.Lock()
	published, cacheStatus := s.runtimeCache.publishRunner(expectedGeneration, key, r)
	s.mu.Unlock()
	if cacheStatus == runtimeCacheStale {
		logger.Debug("discarding ADK runner built across runtime reload",
			"channel", channelName,
			"agent", agentName,
			"model_override", modelOverride,
			"generation", expectedGeneration,
		)
		return nil, false, nil
	}
	if cacheStatus == runtimeCacheHit {
		return published, true, nil
	}

	logger.Info("ADK runner created", "channel", channelName, "agent", agentName, "model_override", modelOverride)
	return published, true, nil
}

// EventCallback is called for each non-final event during agent execution.
// It receives the event and should not block for long.
type EventCallback func(evt *session.Event)

// TurnResult is the outcome of a single agent turn.
type TurnResult struct {
	// Output is the reply text for the turn. When a workflow pauses on a
	// Human Input node, the node's question is part of the output, so every
	// entry point delivers it as the turn's normal reply.
	Output string
	// EventCount is the number of events emitted by ADK for this turn.
	EventCount int
	// FinishReason and error fields retain the latest terminal model
	// diagnostics even when the model produced no user-visible text.
	FinishReason genai.FinishReason
	ErrorCode    string
	ErrorMessage string
	// OutputFromEvent reports that Output was rendered from Event.Output
	// because no final event contained user-visible text.
	OutputFromEvent bool
	// Pending lists the Interrupts this turn left unanswered, oldest first.
	// Empty for a turn that ran to completion.
	Pending []PendingInput
	// InvocationID is the ADK invocation the turn ran under. A workflow
	// resume reuses the paused invocation's ID.
	InvocationID string
}

// Interrupted reports whether the turn left the session with unanswered
// Interrupts — a workflow waiting on human input.
func (r *TurnResult) Interrupted() bool {
	return r != nil && len(r.Pending) > 0
}

// PendingInput is one unanswered Interrupt: a workflow paused on a Human
// Input node waiting for a reply. It aliases interrupt.Interrupt so the
// runner, cron and every caller observe the pending state the interrupt
// module derives, without a second copy of the type.
type PendingInput = interrupt.Interrupt

// Run executes an agent with the given context info and multimodal input parts.
// parts must contain at least one element (text and/or image parts).
// modelOverride, if non-empty, overrides the agent's configured model (resolved by alias or name).
// If onEvent is non-nil, it is called for each non-final event.
// If onCompaction is non-nil, it is called when context compaction is detected.
func (s *Service) Run(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent EventCallback, onCompaction CompactionCallback) (string, error) {
	turn, err := s.run(ctx, agentName, parts, modelOverride, ctxInfo, onEvent, onCompaction, agent.RunConfig{})
	return turn.Output, err
}

// RunSSE executes an agent with ADK server-sent-event streaming enabled.
func (s *Service) RunSSE(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent EventCallback, onCompaction CompactionCallback) (string, error) {
	turn, err := s.run(ctx, agentName, parts, modelOverride, ctxInfo, onEvent, onCompaction, agent.RunConfig{StreamingMode: agent.StreamingModeSSE})
	return turn.Output, err
}

// RunTurn executes an agent like Run but returns the structured turn result,
// letting Interrupt-aware callers (cron, tests) observe pending Interrupts.
func (s *Service) RunTurn(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent EventCallback, onCompaction CompactionCallback) (*TurnResult, error) {
	return s.run(ctx, agentName, parts, modelOverride, ctxInfo, onEvent, onCompaction, agent.RunConfig{})
}

// RunTurnSSE is RunTurn with ADK server-sent-event streaming enabled — the
// structured counterpart of RunSSE for callers on the streaming path (cron,
// automation) that need the Interrupt signal.
func (s *Service) RunTurnSSE(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent EventCallback, onCompaction CompactionCallback) (*TurnResult, error) {
	return s.run(ctx, agentName, parts, modelOverride, ctxInfo, onEvent, onCompaction, agent.RunConfig{StreamingMode: agent.StreamingModeSSE})
}

// run always returns a non-nil TurnResult so callers can read Output without
// a nil check even on error paths.
func (s *Service) run(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent EventCallback, onCompaction CompactionCallback, runConfig agent.RunConfig) (turn *TurnResult, runErr error) {
	turn = &TurnResult{}
	defer func() { s.notifyTurnListeners(ctxInfo, turn, runErr) }()
	output := &turn.Output
	startedAt := time.Now()
	channelName := ctxInfo.GetChannelName()
	sessionID := ctxInfo.GetSessionId()
	userID := ctxInfo.GetUserId()
	unlockSession, err := s.acquireSessionTurn(ctx, channelName, userID, sessionID)
	if err != nil {
		return turn, fmt.Errorf("waiting for session turn: %w", err)
	}
	defer unlockSession()

	var inv *agentsv1.Invocation
	if !invocationRecordingDisabled(ctx) {
		inv = s.startInvocation(ctx, agentName, parts, modelOverride, ctxInfo)
	}
	defer s.finishInvocation(ctx, inv, output, &runErr)
	if inv != nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		s.registerCancel(inv.GetId(), ctxInfo.GetWorkspaceId(), cancel)
		defer func() {
			s.deregisterCancel(inv.GetId())
			cancel()
		}()
	}

	logger := log.FromContext(ctx).With(
		"uuid", ctxInfo.GetUuid(),
		"channel", channelName,
		"agent", agentName,
		"session_id", sessionID,
		"user_id", userID,
		"source", ctxInfo.GetSource().String(),
		"workspace_id", ctxInfo.GetWorkspaceId(),
		"channel_type", ctxInfo.GetChannelType(),
		"chat_type", ctxInfo.GetChatType().String(),
	)
	ctx = log.WithLogger(ctx, logger)
	if wsID := ctxInfo.GetWorkspaceId(); wsID != "" {
		ctx = workspace.WithID(ctx, wsID)
	}
	ctx = agentfiletool.WithRuntimeContext(ctx, agentfiletool.RuntimeContext{
		WorkspaceID: ctxInfo.GetWorkspaceId(),
		AgentName:   agentName,
	})

	if len(parts) == 0 {
		return turn, fmt.Errorf("empty input: at least one part is required")
	}

	inputSummary := summarizeInputParts(parts)
	logger.Info("starting agent run",
		"parts_count", len(parts),
		"text_parts", inputSummary.textParts,
		"inline_data_parts", inputSummary.inlineDataParts,
		"file_data_parts", inputSummary.fileDataParts,
		"function_response_parts", inputSummary.functionResponseParts,
		"input_text_len", len(joinTextParts(parts)),
		"model_override", modelOverride,
		"streaming_mode", runConfig.StreamingMode,
		"metadata_keys", len(ctxInfo.GetMetadata()),
	)

	var r *adkrunner.Runner
	var agentProto *agentsv1.Agent
	var releaseResources func()
	for {
		s.mu.Lock()
		// Checked under the same lock that publishes the registry: once Close
		// has run, this turn must not start, however it would be served — an
		// agent whose resources are nil (builder agents, test agents) has no
		// Acquire to fail, so the guard cannot live only there.
		if s.closed {
			s.mu.Unlock()
			return turn, errRunnerServiceClosed
		}
		generation := s.runtimeCache.generation
		ag, ok := s.agents[agentName]
		resources := s.agentResources[agentName]
		agentProto = s.agentsProto[agentName]
		s.mu.Unlock()
		if !ok {
			if !s.runtimeGenerationCurrent(generation) {
				continue
			}
			return turn, fmt.Errorf("unknown agent: %q", agentName)
		}

		// Enforce the tenant boundary against the same generation used to build
		// the runner. A concurrent reload causes the whole lookup to retry.
		if wsID := ctxInfo.GetWorkspaceId(); wsID != "" {
			var agentWS string
			if agentProto != nil {
				agentWS = agentProto.GetWorkspaceId()
			}
			if agentWS != wsID {
				if !s.runtimeGenerationCurrent(generation) {
					continue
				}
				logger.Warn("agent workspace scope rejected",
					"agent_workspace_id", agentWS,
					"requested_workspace_id", wsID,
				)
				return turn, fmt.Errorf("agent %q not available in workspace %q", agentName, wsID)
			}
			logger.Debug("agent workspace scope accepted", "workspace_id", wsID)
		}

		// If model override is set, rebuild the agent with the overridden model.
		if modelOverride != "" {
			logger.Info("applying model override", "model_override", modelOverride)
			overriddenAg, overriddenResources, current, err := s.buildOverriddenAgent(ctx, agentName, modelOverride, generation)
			if err != nil {
				return turn, fmt.Errorf("building model-overridden agent: %w", err)
			}
			if !current {
				continue
			}
			ag = overriddenAg
			resources = overriddenResources
		}

		candidate, current, err := s.getOrCreateRunner(ctx, channelName, agentName, modelOverride, ag, generation)
		if err != nil {
			return turn, err
		}
		if !current {
			continue
		}

		// Hold the agent's MCP connections for the whole turn: a reload that
		// replaces this agent retires them but only the last release closes
		// them, so a session cannot vanish under a running turn.
		acquired, ok := resources.Acquire()
		if !ok {
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return turn, errRunnerServiceClosed
			}
			// The reload that retired these resources has already published
			// the replacement; snapshots are per generation, so retry.
			continue
		}

		// Admit the turn under the lock Close takes: either this turn holds the
		// service lease and Close lets it finish, or Close won the lock and the
		// turn is refused here — the agent lookup above cannot admit it on its
		// own, because those lookups run unlocked and a builder agent owns no
		// resources to fail Acquire.
		lease, admitted := s.admitTurn()
		if !admitted {
			acquired()
			return turn, errRunnerServiceClosed
		}

		releaseResources = func() {
			acquired()
			lease()
		}
		r = candidate
		break
	}
	defer releaseResources()

	logger.Debug("invoking ADK runner",
		"parts_count", len(parts),
		"model_override", modelOverride,
	)

	// Ensure session exists; create one if not found. The loaded session
	// and the input as sent are kept for Memory Recall and Capture.
	logger.Debug("checking ADK session")
	var priorSession session.Session
	userParts := parts
	if resp, err := s.sessionSvc.Get(ctx, &session.GetRequest{
		AppName:   channelName,
		UserID:    userID,
		SessionID: sessionID,
	}); err != nil && !errors.Is(err, session.ErrNotFound) {
		// Its history is there, only out of reach: do not start over.
		return turn, fmt.Errorf("loading session: %w", err)
	} else if err != nil {
		logger.Info("session not found, creating new session", "err", err)
		if _, err := s.sessionSvc.Create(ctx, &session.CreateRequest{
			AppName:   channelName,
			UserID:    userID,
			SessionID: sessionID,
		}); err != nil {
			return turn, fmt.Errorf("creating session: %w", err)
		}
		logger.Info("ADK session created")
	} else {
		logger.Debug("ADK session found")
		priorSession = resp.Session
		// Implicit resume: with an unanswered Interrupt on the session, this
		// message is the answer to the oldest one (ADR 0002). Gated to
		// workflow-bearing agents — a session may be reused with a different
		// agent_name, and a message meant for an unrelated agent must not be
		// rewrapped as the Interrupt's answer.
		if containsWorkflowAgent(agentProto) {
			if resumed, ok := interrupt.Resume(resp.Session, parts); ok {
				logger.Info("resuming workflow: this message answers the oldest pending Interrupt")
				parts = resumed
			}
		}
	}

	// Pin the invocation ID before the run starts. The trace ID Butter renders
	// into SessionEvent.trace_url is derived from it, and that link only
	// addresses a Langfuse trace when the invocation ADK is about to create
	// carries the pinned ID. A message answering a call already in the session
	// continues that call's invocation; anything else starts a new one.
	pinnedInvocationID := ""
	if continued := tracing.InvocationIDForMessage(priorSession, parts); continued != "" {
		logger.Debug("continuing invocation trace", "invocation_id", continued)
		ctx = tracing.WithInvocationID(ctx, continued)
		pinnedInvocationID = continued
	} else {
		ctx, pinnedInvocationID = tracing.StartInvocation(ctx)
		logger.Debug("starting invocation trace", "invocation_id", pinnedInvocationID)
	}

	// Store compaction callback in context for the notifier plugin.
	if onCompaction != nil {
		ctx = WithCompactionCallback(ctx, onCompaction)
	}

	// Memory Recall: once per turn, against the root agent's MemoryConfig.
	// The recalled block rides in ctx to the injection plugin.
	ctx, memTurn := s.memoryHooks.Begin(ctx, agentProto, ctxInfo, priorSession, userParts)

	effectiveModelRef := modelOverride
	if effectiveModelRef == "" && agentProto != nil && agentProto.GetConfig() != nil {
		effectiveModelRef = agentProto.GetConfig().GetModel()
	}
	ctx = contextWithTurnModelRef(ctx, effectiveModelRef)

	msg := &genai.Content{Parts: parts, Role: genai.RoleUser}

	ctx, stopTracking := eventcommit.Track(ctx)
	defer stopTracking()

	var result strings.Builder
	var latestEventOutput any
	var asked []PendingInput
	eventCount := 0
	for evt, err := range r.Run(ctx, userID, sessionID, msg, runConfig) {
		if err != nil {
			logger.Error("ADK runner event error",
				"event_count", eventCount,
				"err", err,
			)
			turn.Output = result.String()
			return turn, fmt.Errorf("runner error: %w", err)
		}
		eventCount++
		turn.EventCount = eventCount
		if turn.InvocationID == "" && evt.InvocationID != "" {
			turn.InvocationID = evt.InvocationID
			// The trace ID of this run was decided by the invocation ID pinned
			// above — minted for a new invocation, or reused from the paused call
			// this message answers. If ADK heads the invocation with a different ID
			// instead, the spans went to another trace and trace_url points at a
			// trace that does not exist — worth a warning rather than silence.
			if pinnedInvocationID != "" && evt.InvocationID != pinnedInvocationID {
				logger.Warn("invocation ID differs from the pinned one, Langfuse trace correlation is lost",
					"pinned_invocation_id", pinnedInvocationID,
					"invocation_id", evt.InvocationID,
				)
			}
		}
		if evt.FinishReason != "" && evt.FinishReason != genai.FinishReasonUnspecified {
			turn.FinishReason = evt.FinishReason
		}
		if evt.ErrorCode != "" {
			turn.ErrorCode = evt.ErrorCode
		}
		if evt.ErrorMessage != "" {
			turn.ErrorMessage = evt.ErrorMessage
		}
		if evt.Output != nil {
			latestEventOutput = evt.Output
		}
		summary := summarizeEvent(evt)
		logger.Info("agent run event",
			"event_count", eventCount,
			"event_id", evt.ID,
			"invocation_id", evt.InvocationID,
			"author", evt.Author,
			"branch", evt.Branch,
			"partial", evt.Partial,
			"final_response", evt.IsFinalResponse(),
			"text_parts", summary.textParts,
			"function_calls", summary.functionCalls,
			"function_responses", summary.functionResponses,
			"code_execution_results", summary.codeExecutionResults,
			"long_running_tools", len(evt.LongRunningToolIDs),
			"transfer_to_agent", evt.Actions.TransferToAgent,
			"escalate", evt.Actions.Escalate,
			"state_delta_keys", summary.stateDeltaKeys,
			"artifact_delta_keys", summary.artifactDeltaKeys,
			"finish_reason", evt.FinishReason,
			"error_code", evt.ErrorCode,
			"has_output", evt.Output != nil,
		)
		// Request-input events count as final responses (they end the agent
		// loop) but must still reach the callback: the dashboard chat stream
		// renders them as the workflow's question instead of swallowing them.
		// Long-running (frontend) tool calls are final the same way — the run
		// ends with the call pending — and the callback is the only place the
		// AG-UI adapter can see the call to hand it to the client.
		if onEvent != nil && (!evt.IsFinalResponse() || evt.RequestedInput != nil || len(evt.LongRunningToolIDs) > 0) {
			onEvent(evt)
		}
		// A request-input event pauses the workflow: record the Interrupt so
		// the question becomes the turn's reply. turn.Pending is re-derived
		// from session events after the run — asked collects only THIS
		// turn's questions so the reply does not repeat older ones.
		if req := evt.RequestedInput; req != nil {
			asked = append(asked, PendingInput{
				InterruptID: req.InterruptID,
				Question:    req.Message,
			})
			continue
		}
		if evt.IsFinalResponse() && evt.Content != nil {
			for _, part := range evt.Content.Parts {
				if part.Text != "" && !part.Thought {
					result.WriteString(part.Text)
				}
			}
		}
	}

	turn.Output = result.String()
	if turn.Output == "" && latestEventOutput != nil {
		turn.Output = RenderEventOutput(latestEventOutput)
		turn.OutputFromEvent = turn.Output != ""
	}
	for _, p := range asked {
		if turn.Output != "" && !strings.HasSuffix(turn.Output, "\n") {
			turn.Output += "\n"
		}
		turn.Output += p.Question
	}

	// Pending reflects everything the session is still waiting on — this
	// turn's questions plus any earlier unanswered ones (ADR 0002: session
	// events are the single source of truth). The re-scan costs a session
	// fetch, so it only runs for turns that touched an Interrupt: ones that
	// asked a question or carried a FunctionResponse (a resume). All other
	// turns cannot change the pending set they started with — none.
	if len(asked) > 0 || partsCarryFunctionResponse(parts) {
		if resp, err := s.sessionSvc.Get(ctx, &session.GetRequest{
			AppName:   channelName,
			UserID:    userID,
			SessionID: sessionID,
		}); err == nil {
			turn.Pending = interrupt.Pending(resp.Session)
		} else {
			turn.Pending = asked
		}
	}

	// Memory Capture runs in the background, off the reply path.
	s.memoryHooks.Finish(ctx, memTurn, ctxInfo, turn.InvocationID, nil)

	logger.Info("ADK runner completed",
		"event_count", eventCount,
		"pending_interrupts", len(turn.Pending),
		"response_len", len(turn.Output),
		"output_from_event", turn.OutputFromEvent,
		"finish_reason", turn.FinishReason,
		"error_code", turn.ErrorCode,
		"duration", time.Since(startedAt),
	)

	return turn, nil
}

func (s *Service) startInvocation(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo) *agentsv1.Invocation {
	rec := s.recorder()
	if rec == nil {
		return nil
	}
	id := ctxInfo.GetUuid()
	if id == "" {
		id = uuid.NewString()
	}
	// Snapshot the agent's immutable id and display name so the record stays
	// meaningful after renames; historical records without an agent_id keep
	// resolving through the legacy agent_name. Dynamically registered agents
	// (no proto, e.g. the system agent) have no identity — fall back to the
	// runtime name for display.
	agentID, displayName, ok := s.GetAgentIdentity(agentName)
	if !ok || displayName == "" {
		displayName = agentName
	}
	inv := &agentsv1.Invocation{
		Id:               id,
		AgentName:        agentName,
		AgentId:          agentID,
		AgentDisplayName: displayName,
		AppName:          ctxInfo.GetChannelName(),
		UserId:           ctxInfo.GetUserId(),
		SessionId:        ctxInfo.GetSessionId(),
		Status:           agentsv1.InvocationStatus_INVOCATION_STATUS_RUNNING,
		Input:            truncate(joinTextParts(parts), 4096),
		StartedAt:        timestamppb.New(time.Now().UTC()),
		ModelOverride:    modelOverride,
		Source:           ctxInfo.GetSource().String(),
		WorkspaceId:      ctxInfo.GetWorkspaceId(),
	}
	// Best-effort: failures are logged but do not block the run.
	if err := rec.Save(ctx, inv); err != nil {
		log.FromContext(ctx).Warn("failed to record invocation start", "err", err)
	}
	return inv
}

func (s *Service) finishInvocation(ctx context.Context, inv *agentsv1.Invocation, output *string, runErr *error) {
	if inv == nil {
		return
	}
	rec := s.recorder()
	if rec == nil {
		return
	}
	// The request context may already be canceled (client disconnect, user
	// cancel); detach so the terminal status is still persisted, otherwise the
	// invocation stays RUNNING forever.
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	now := time.Now().UTC()
	inv.FinishedAt = timestamppb.New(now)
	inv.LatencyMs = now.Sub(inv.GetStartedAt().AsTime()).Milliseconds()
	if runErr != nil && *runErr != nil {
		inv.Status = agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED
		inv.Error = truncate((*runErr).Error(), 4096)
	} else {
		inv.Status = agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED
	}
	if output != nil {
		inv.Output = truncate(*output, 4096)
	}
	finalize := invocationFinalizer(ctx)
	if finalize != nil {
		if err := finalize(saveCtx, inv); err != nil {
			*runErr = errors.Join(*runErr, ErrInvocationFinalization, err)
			return
		}
		if inv.Status == agentsv1.InvocationStatus_INVOCATION_STATUS_CANCELLED {
			*runErr = errors.Join(*runErr, context.Canceled)
			if output != nil {
				*output = ""
			}
		}
	}
	if err := rec.Save(saveCtx, inv); err != nil {
		log.FromContext(ctx).Warn("failed to record invocation completion", "err", err)
		if finalize != nil {
			*runErr = errors.Join(*runErr, ErrInvocationFinalization, err)
		}
	}
}

func joinTextParts(parts []*genai.Part) string {
	var b strings.Builder
	for _, p := range parts {
		if p == nil || p.Text == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(p.Text)
	}
	return b.String()
}

// truncate cuts s to at most max bytes on a rune boundary so the result stays
// valid UTF-8 (proto strings reject invalid UTF-8 when marshaled).
func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

type inputPartSummary struct {
	textParts             int
	inlineDataParts       int
	fileDataParts         int
	functionResponseParts int
}

func summarizeInputParts(parts []*genai.Part) inputPartSummary {
	var summary inputPartSummary
	for _, part := range parts {
		if part == nil {
			continue
		}
		switch {
		case part.Text != "":
			summary.textParts++
		case part.InlineData != nil:
			summary.inlineDataParts++
		case part.FileData != nil:
			summary.fileDataParts++
		case part.FunctionResponse != nil:
			summary.functionResponseParts++
		}
	}
	return summary
}

type eventSummary struct {
	textParts            int
	functionCalls        int
	functionResponses    int
	codeExecutionResults int
	stateDeltaKeys       int
	artifactDeltaKeys    int
}

func summarizeEvent(evt *session.Event) eventSummary {
	if evt == nil {
		return eventSummary{}
	}

	summary := eventSummary{
		stateDeltaKeys:    len(evt.Actions.StateDelta),
		artifactDeltaKeys: len(evt.Actions.ArtifactDelta),
	}
	if evt.Content == nil {
		return summary
	}

	for _, part := range evt.Content.Parts {
		if part == nil {
			continue
		}
		switch {
		case part.Text != "":
			summary.textParts++
		case part.FunctionCall != nil:
			summary.functionCalls++
		case part.FunctionResponse != nil:
			summary.functionResponses++
		case part.CodeExecutionResult != nil:
			summary.codeExecutionResults++
		}
	}

	return summary
}

// DeriveSessionID builds a session ID from Telegram update fields based on the session scope.
func DeriveSessionID(scope agentsv1.AgentSessionScope, chatID, userID int64) string {
	switch scope {
	case agentsv1.AgentSessionScope_AGENT_SESSION_SCOPE_USER:
		return fmt.Sprintf("user:%d", userID)
	case agentsv1.AgentSessionScope_AGENT_SESSION_SCOPE_CHAT:
		return fmt.Sprintf("chat:%d", chatID)
	default:
		return fmt.Sprintf("chat:%d", chatID)
	}
}
