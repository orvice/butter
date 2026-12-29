package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/openai/openai-go/v3/option"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/netguard"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// GroupLLMFactory returns a hot-reloadable group router. The runner owns rotation
// (Registry) and updates the SnapshotSource on ReloadProtoAgents; in-flight
// generations keep the snapshot captured at generation start inside modelgroup.GroupLLM.
type GroupLLMFactory interface {
	GroupLLM(workspaceID, groupID string) model.LLM
}

// ModelGroupWire supplies workspace-scoped group resolution when building agents.
type ModelGroupWire struct {
	Groups  []agentsv1.ModelGroup
	Factory GroupLLMFactory
}

// FindWorkspaceGroup returns the group with id in workspace, or nil.
func FindWorkspaceGroup(workspaceID, groupID string, groups []agentsv1.ModelGroup) *agentsv1.ModelGroup {
	for i := range groups {
		g := &groups[i]
		if g.GetWorkspaceId() != workspaceID {
			continue
		}
		if g.GetGroupId() == groupID {
			return g
		}
	}
	return nil
}

// GroupRefValid reports whether ref resolves to a group in the workspace.
func GroupRefValid(workspaceID, ref string, groups []agentsv1.ModelGroup) bool {
	groupID, ok := modelgroup.ParseRef(ref)
	if !ok {
		return false
	}
	return FindWorkspaceGroup(workspaceID, groupID, groups) != nil
}

// ProvidersForWorkspace returns providers belonging to workspaceID.
func ProvidersForWorkspace(all []agentsv1.ModelProvider, workspaceID string) []*agentsv1.ModelProvider {
	var out []*agentsv1.ModelProvider
	for i := range all {
		if all[i].GetWorkspaceId() == workspaceID {
			out = append(out, &all[i])
		}
	}
	return out
}

// ResolveAgentModel resolves the model of an agent among the providers of its
// workspace: another workspace's provider would lend it a foreign API key, and
// receive its conversations. Group refs require wire.
func ResolveAgentModel(ctx context.Context, modelRef, workspaceID string, allProviders []agentsv1.ModelProvider, wire *ModelGroupWire) (model.LLM, error) {
	groupID, isGroup := modelgroup.ParseRef(modelRef)
	if !isGroup {
		return ResolveModelPtr(ctx, modelRef, ProvidersForWorkspace(allProviders, workspaceID))
	}
	if wire == nil || wire.Factory == nil {
		return nil, fmt.Errorf("model group %q: runner group wiring is not configured", modelRef)
	}
	if FindWorkspaceGroup(workspaceID, groupID, wire.Groups) == nil {
		return nil, fmt.Errorf("model group %q not found in workspace %q", modelRef, workspaceID)
	}
	return wire.Factory.GroupLLM(workspaceID, groupID), nil
}

// BuildGroupSnapshot converts proto group + workspace providers to a modelgroup.Snapshot.
func BuildGroupSnapshot(ctx context.Context, g *agentsv1.ModelGroup, workspaceProviders []*agentsv1.ModelProvider) (modelgroup.Snapshot, error) {
	if g == nil {
		return modelgroup.Snapshot{}, fmt.Errorf("model group is nil")
	}
	byName := make(map[string]*agentsv1.ModelProvider, len(workspaceProviders))
	for _, p := range workspaceProviders {
		byName[p.GetName()] = p
	}

	members := make([]modelgroup.Member, 0, len(g.GetMembers()))
	for _, m := range g.GetMembers() {
		p, ok := byName[m.GetProvider()]
		if !ok {
			return modelgroup.Snapshot{}, fmt.Errorf("model group %q: provider %q not found in workspace %q", g.GetGroupId(), m.GetProvider(), g.GetWorkspaceId())
		}
		modelName, provider := resolveModelConfig(m.GetModel(), []*agentsv1.ModelProvider{p})
		if provider == nil {
			return modelgroup.Snapshot{}, fmt.Errorf("model group %q: model %q not found on provider %q", g.GetGroupId(), m.GetModel(), m.GetProvider())
		}
		llm, err := createGroupMemberFromProvider(ctx, modelName, provider)
		if err != nil {
			return modelgroup.Snapshot{}, fmt.Errorf("model group %q member %s/%s: %w", g.GetGroupId(), m.GetProvider(), m.GetModel(), err)
		}
		members = append(members, modelgroup.Member{
			Provider: m.GetProvider(),
			Model:    modelName,
			LLM:      llm,
		})
	}
	if len(members) == 0 {
		return modelgroup.Snapshot{}, fmt.Errorf("model group %q has no members", g.GetGroupId())
	}

	timeout := time.Duration(g.GetFirstOutputTimeoutSeconds()) * time.Second
	return modelgroup.Snapshot{
		WorkspaceID:        g.GetWorkspaceId(),
		GroupID:            g.GetGroupId(),
		Name:               g.GetName(),
		Members:            members,
		FirstOutputTimeout: modelgroup.DefaultFirstOutputTimeout(timeout),
	}, nil
}

// GroupContextWindowCapacity returns the effective context window for a group ref
// (min of known member capacities). Unknown members are skipped; all unknown uses fallback.
// Agent context_guard.max_tokens is applied separately by ContextGuard.
func GroupContextWindowCapacity(modelRef, workspaceID string, groups []agentsv1.ModelGroup, providers []agentsv1.ModelProvider, embeddedFallback func(modelID string) int) (int, error) {
	groupID, ok := modelgroup.ParseRef(modelRef)
	if !ok {
		return 0, fmt.Errorf("not a group ref")
	}
	g := FindWorkspaceGroup(workspaceID, groupID, groups)
	if g == nil {
		return 0, fmt.Errorf("model group %q not found in workspace %q", modelRef, workspaceID)
	}
	wsProviders := ProvidersForWorkspace(providers, workspaceID)
	cfgReg, err := newConfiguredCapacities(wsProviders)
	if err != nil {
		return 0, err
	}
	fallback := embeddedFallback
	if fallback == nil {
		fallback = func(string) int { return 0 }
	}

	minKnown := 0
	knownCount := 0
	for _, m := range g.GetMembers() {
		modelName, prov := resolveModelConfig(m.GetModel(), wsProviders)
		if prov == nil {
			continue
		}
		cap := cfgReg[modelName]
		if cap == 0 {
			cap = fallback(modelName)
		}
		if cap <= 0 {
			continue
		}
		knownCount++
		if knownCount == 1 || cap < minKnown {
			minKnown = cap
		}
	}
	if knownCount == 0 {
		// Match embeddedModelRegistry fallback (128k) via lookup on unknown ID.
		if cap := fallback("__modelgroup_unknown__"); cap > 0 {
			return cap, nil
		}
		return 128_000, nil
	}
	return minKnown, nil
}

func newConfiguredCapacities(providers []*agentsv1.ModelProvider) (map[string]int, error) {
	out := make(map[string]int)
	for _, p := range providers {
		for _, m := range p.GetModels() {
			if m.GetContextWindowTokens() == 0 {
				continue
			}
			modelID := m.GetName()
			cap := int(m.GetContextWindowTokens())
			if prev, ok := out[modelID]; ok && prev != cap {
				return nil, fmt.Errorf("model %q has conflicting context_window_tokens", modelID)
			}
			out[modelID] = cap
		}
	}
	return out, nil
}

func createGroupMemberFromProvider(ctx context.Context, modelName string, p *agentsv1.ModelProvider) (model.LLM, error) {
	if err := ValidateModelProviderAPI(p); err != nil {
		return nil, err
	}
	switch p.GetType() {
	case "gemini":
		attempts := int32(1)
		cfg := &genai.ClientConfig{
			HTTPOptions: genai.HTTPOptions{
				RetryOptions: &genai.HTTPRetryOptions{Attempts: &attempts},
			},
		}
		if key := p.GetApiKey(); key != "" {
			cfg.APIKey = key
		}
		if base := p.GetBaseUrl(); base != "" {
			cfg.HTTPOptions.BaseURL = base
			cfg.HTTPClient = netguard.Client(0)
		}
		return gemini.NewModel(ctx, modelName, cfg)
	case "openai":
		api := openaimodel.API(p.GetOpenaiApi())
		if api == "" {
			api = openaimodel.APIChatCompletions
		}
		return openaimodel.NewModel(ctx, modelName, &openaimodel.ClientConfig{
			APIKey:     p.GetApiKey(),
			BaseURL:    p.GetBaseUrl(),
			HTTPClient: netguard.Client(0),
			API:        api,
			Options:    []option.RequestOption{option.WithMaxRetries(0)},
		})
	default:
		return nil, fmt.Errorf("unknown provider type %q for model %q", p.GetType(), modelName)
	}
}
