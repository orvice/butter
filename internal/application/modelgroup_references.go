package application

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/modelgroup"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const maxListedModelGroupReferences = 20

// ModelGroupAgentLister lists agents in a workspace (every agent record, incl. sub-agents).
type ModelGroupAgentLister interface {
	ListAgents(ctx context.Context, workspaceID string) ([]*agentsv1.Agent, error)
}

// ModelGroupAutomationLister lists automation definitions in a workspace.
type ModelGroupAutomationLister interface {
	List(ctx context.Context, workspaceID string) ([]*agentsv1.Automation, error)
}

// ModelGroupTelegramLister lists Telegram destinations in a workspace.
type ModelGroupTelegramLister interface {
	ListDestinations(ctx context.Context, workspaceID, key string) ([]*agentsv1.TelegramDestination, error)
}

// ModelGroupMembershipLister lists model groups in a workspace.
type ModelGroupMembershipLister interface {
	ListModelGroups(ctx context.Context, workspaceID string) ([]*agentsv1.ModelGroup, error)
}

// ModelGroupReferenceGuard blocks deleting a model group or changing providers in
// ways that would invalidate group membership while references still exist.
type ModelGroupReferenceGuard struct {
	agents      ModelGroupAgentLister
	automations ModelGroupAutomationLister
	telegram    ModelGroupTelegramLister
	groups      ModelGroupMembershipLister
}

func NewModelGroupReferenceGuard(
	agents ModelGroupAgentLister,
	groups ModelGroupMembershipLister,
	automations ModelGroupAutomationLister,
	telegram ModelGroupTelegramLister,
) *ModelGroupReferenceGuard {
	return &ModelGroupReferenceGuard{
		agents:      agents,
		groups:      groups,
		automations: automations,
		telegram:    telegram,
	}
}

// CheckGroupDeletable returns FailedPrecondition when any saved group:<id> reference
// exists in the same workspace.
func (g *ModelGroupReferenceGuard) CheckGroupDeletable(ctx context.Context, workspaceID, groupID string) error {
	if g == nil || strings.TrimSpace(groupID) == "" {
		return nil
	}
	ref := modelgroup.Ref(groupID)
	var refs []string

	if g.agents != nil {
		agents, err := g.agents.ListAgents(ctx, workspaceID)
		if err != nil {
			return connectx.InternalWith(err)
		}
		for _, agent := range agents {
			if agent.GetConfig().GetModel() == ref {
				refs = append(refs, formatAgentReference(agent))
			}
		}
	}

	if g.automations != nil {
		automations, err := g.automations.List(ctx, workspaceID)
		if err != nil {
			return connectx.InternalWith(err)
		}
		for _, automation := range automations {
			for _, step := range automation.GetSteps() {
				invoke := step.GetInvokeAgent()
				if invoke == nil {
					continue
				}
				if invoke.GetModelOverride() == ref {
					refs = append(refs, fmt.Sprintf("automation %q", automation.GetName()))
					break
				}
			}
		}
	}

	if g.telegram != nil {
		destinations, err := g.telegram.ListDestinations(ctx, workspaceID, "")
		if err != nil {
			return connectx.InternalWith(err)
		}
		for _, dest := range destinations {
			config := dest.GetConfig()
			if config.GetModel() == ref || slices.Contains(config.GetSelectableModels(), ref) {
				refs = append(refs, fmt.Sprintf("telegram destination %q", dest.GetId()))
			}
		}
	}

	if len(refs) == 0 {
		return nil
	}
	slices.Sort(refs)
	return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf(
		"model group %q is still referenced: %s", groupID, formatBoundedReferenceList(refs)))
}

// CheckProviderDeletable returns FailedPrecondition when deleting the provider would
// invalidate any model group member in the workspace.
func (g *ModelGroupReferenceGuard) CheckProviderDeletable(ctx context.Context, workspaceID string, provider *agentsv1.ModelProvider) error {
	if g == nil || provider == nil {
		return nil
	}
	return g.checkMembershipBlocked(ctx, workspaceID, provider.GetName(), modelNamesOf(provider))
}

// CheckProviderUpdateRemovable returns FailedPrecondition when the provider update would
// drop model names or rename the provider such that a group member would no longer resolve.
func (g *ModelGroupReferenceGuard) CheckProviderUpdateRemovable(ctx context.Context, workspaceID string, prev, next *agentsv1.ModelProvider) error {
	if g == nil || prev == nil || next == nil {
		return nil
	}
	providerName := prev.GetName()
	if nextName := strings.TrimSpace(next.GetName()); nextName != "" && nextName != providerName {
		return g.checkMembershipBlocked(ctx, workspaceID, providerName, modelNamesOf(prev))
	}
	removed := RemovedModelNames(prev, next)
	if len(removed) == 0 {
		return nil
	}
	return g.checkMembershipBlocked(ctx, workspaceID, providerName, removed)
}

func (g *ModelGroupReferenceGuard) checkMembershipBlocked(ctx context.Context, workspaceID, providerName string, affectedModels []string) error {
	if g == nil || g.groups == nil || strings.TrimSpace(providerName) == "" {
		return nil
	}
	if len(affectedModels) == 0 {
		return nil
	}
	modelSet := make(map[string]struct{}, len(affectedModels))
	for _, name := range affectedModels {
		modelSet[name] = struct{}{}
	}

	groups, err := g.groups.ListModelGroups(ctx, workspaceID)
	if err != nil {
		return connectx.InternalWith(err)
	}
	var blocked []string
	for _, group := range groups {
		for _, member := range group.GetMembers() {
			if member.GetProvider() != providerName {
				continue
			}
			if _, ok := modelSet[member.GetModel()]; ok {
				blocked = append(blocked, group.GetName())
				break
			}
		}
	}
	if len(blocked) == 0 {
		return nil
	}
	slices.Sort(blocked)
	return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf(
		"change would invalidate model groups: %s", formatBoundedReferenceList(blocked)))
}

// validateModelProviderReservedModelNames rejects aliases or actual model names that
// begin with the reserved group reference prefix.
func validateModelProviderReservedModelNames(mp *agentsv1.ModelProvider) error {
	if mp == nil {
		return nil
	}
	for i, model := range mp.GetModels() {
		fieldBase := fmt.Sprintf("model_provider.models[%d]", i)
		if model == nil {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(model.GetAlias()), modelgroup.RefPrefix) {
			return connectx.InvalidArgument(fieldBase+".alias",
				fmt.Sprintf("must not begin with %q", modelgroup.RefPrefix))
		}
		if strings.HasPrefix(strings.TrimSpace(model.GetName()), modelgroup.RefPrefix) {
			return connectx.InvalidArgument(fieldBase+".name",
				fmt.Sprintf("must not begin with %q", modelgroup.RefPrefix))
		}
	}
	return nil
}

// ModelNamesOf lists every actual model name a provider exposes.
func ModelNamesOf(provider *agentsv1.ModelProvider) []string {
	var names []string
	for _, model := range provider.GetModels() {
		if name := strings.TrimSpace(model.GetName()); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// RemovedModelNames returns model names present in prev but absent from next.
func RemovedModelNames(prev, next *agentsv1.ModelProvider) []string {
	remaining := make(map[string]struct{})
	for _, name := range ModelNamesOf(next) {
		remaining[name] = struct{}{}
	}
	var removed []string
	for _, name := range ModelNamesOf(prev) {
		if _, ok := remaining[name]; !ok {
			removed = append(removed, name)
		}
	}
	return removed
}

func modelNamesOf(provider *agentsv1.ModelProvider) []string {
	return ModelNamesOf(provider)
}

func formatAgentReference(agent *agentsv1.Agent) string {
	if id := strings.TrimSpace(agent.GetAgentId()); id != "" {
		return fmt.Sprintf("agent %q (%s)", agent.GetName(), id)
	}
	return fmt.Sprintf("agent %q", agent.GetName())
}

func formatBoundedReferenceList(items []string) string {
	if len(items) <= maxListedModelGroupReferences {
		return strings.Join(items, ", ")
	}
	visible := items[:maxListedModelGroupReferences]
	return strings.Join(visible, ", ") + fmt.Sprintf(" ... and %d more", len(items)-maxListedModelGroupReferences)
}
