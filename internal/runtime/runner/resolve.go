package runner

import (
	"fmt"

	"google.golang.org/adk/v2/agent"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// agentKey is what the registry knows an agent by: its workspace and its name,
// which is unique in the workspace. Two workspaces can have agents of the same
// name.
type agentKey string

func newAgentKey(workspaceID, name string) agentKey {
	return agentKey(workspaceID + "/" + name)
}

func keyOf(a *agentsv1.Agent) agentKey { return newAgentKey(a.GetWorkspaceId(), a.GetName()) }

// builtInKey is the key of an agent that belongs to Butter itself, such as the
// system agent, and to no workspace.
func builtInKey(name string) agentKey { return agentKey(name) }

// lookupAgent finds the agent a turn is for. Callers hold s.mu.
//
// Without a workspace, which is the path of global admins and of Butter itself,
// it is a built-in agent, or the only one of all workspaces with this name.
func (s *Service) lookupAgent(workspaceID, name string) (agentKey, error) {
	if workspaceID != "" {
		key := newAgentKey(workspaceID, name)
		if _, ok := s.agents[key]; !ok {
			return "", fmt.Errorf("agent %q not available in workspace %q", name, workspaceID)
		}
		return key, nil
	}
	if key := builtInKey(name); s.has(key) {
		return key, nil
	}
	return s.only(func(a *agentsv1.Agent) bool { return a.GetName() == name }, name)
}

func (s *Service) has(key agentKey) bool {
	_, ok := s.agents[key]
	return ok
}

// only returns the one agent of all workspaces that matches.
func (s *Service) only(matches func(*agentsv1.Agent) bool, ref string) (agentKey, error) {
	var found agentKey
	for key, a := range s.agentsProto {
		if !matches(a) || !s.has(key) {
			continue
		}
		if found != "" {
			return "", fmt.Errorf("several workspaces have an agent %q: name the workspace", ref)
		}
		found = key
	}
	if found == "" {
		return "", fmt.Errorf("unknown agent: %q", ref)
	}
	return found, nil
}

// ResolveAgentRef returns the name of the agent with this immutable agent_id.
// Together with the same workspace, the name addresses the agent in every other
// method. There is no lookup by name (issue #213 contract step): a caller
// holding a stale or wrong id can never accidentally hit an agent by name.
//
// An empty workspaceID is the admin/system path. It finds a built-in agent, whose
// name doubles as its agent_id, or an agent whose id no other workspace uses.
func (s *Service) ResolveAgentRef(workspaceID, agentID string) (string, bool) {
	if agentID == "" {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if workspaceID == "" && s.has(builtInKey(agentID)) {
		return agentID, true
	}
	key, err := s.only(func(a *agentsv1.Agent) bool {
		return a.GetAgentId() == agentID && (workspaceID == "" || a.GetWorkspaceId() == workspaceID)
	}, agentID)
	if err != nil {
		return "", false
	}
	return s.agentsProto[key].GetName(), true
}

// SupportsModelOverride reports whether the referenced Agent accepts a Butter
// model override. Box-backed agents (Pi, Cursor) own model selection on their
// ButterBox, so policy-driven entry points expose no Butter model candidates
// while one is active.
func (s *Service) SupportsModelOverride(workspaceID, agentID string) (bool, bool) {
	name, ok := s.ResolveAgentRef(workspaceID, agentID)
	if !ok {
		return false, false
	}
	_, _, agentType, hasProto := s.GetAgentMeta(workspaceID, name)
	if !hasProto {
		// Built-in Agents have no proto type and retain their existing override
		// behavior on the system path.
		return true, true
	}
	switch agentType {
	case agentsv1.AgentType_AGENT_TYPE_PI, agentsv1.AgentType_AGENT_TYPE_CURSOR:
		return false, true
	default:
		return true, true
	}
}

// HasAgentIDInWorkspace reports whether an agent with the given agent_id is
// registered and belongs to the given workspace. An empty workspaceID is the
// admin/system path.
func (s *Service) HasAgentIDInWorkspace(workspaceID, agentID string) bool {
	_, ok := s.ResolveAgentRef(workspaceID, agentID)
	return ok
}

// GetAgentIdentity returns the named agent's immutable agent_id and its
// human-readable display name (falling back to the agent name). Built-in
// agents (no proto config, e.g. the system agent) report their name as both
// id and display name, since their name is their stable identifier. ok is
// false only when the agent is not registered at all.
func (s *Service) GetAgentIdentity(workspaceID, name string) (agentID, displayName string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.lookupAgent(workspaceID, name)
	if err != nil {
		return "", "", false
	}
	p, found := s.agentsProto[key]
	if !found {
		return name, name, true
	}
	displayName = p.GetDisplayName()
	if displayName == "" {
		displayName = p.GetName()
	}
	return p.GetAgentId(), displayName, true
}

// NewServiceForTestAgents builds a Service whose registry contains the given
// proto agents. No ADK runtime is initialized — only the lookup and
// resolution helpers are usable. Exposed for cross-package tests.
func NewServiceForTestAgents(agents ...*agentsv1.Agent) *Service {
	s := &Service{
		agents:      map[agentKey]agent.Agent{},
		agentsProto: map[agentKey]*agentsv1.Agent{},
	}
	for _, a := range agents {
		s.agents[keyOf(a)] = nil
		s.agentsProto[keyOf(a)] = a
	}
	return s
}

// SupportsPromptBatching reports whether joining several user prompts preserves
// this agent's turn semantics. Workflow-bearing trees consume one FIFO answer
// per turn; entry points must keep those answers as separate turns.
func (s *Service) SupportsPromptBatching(workspaceID, agentID string) bool {
	name, ok := s.ResolveAgentRef(workspaceID, agentID)
	if !ok {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key, err := s.lookupAgent(workspaceID, name)
	if err != nil {
		return false
	}
	root := s.agentsProto[key]
	return !containsWorkflowAgentWithPool(root, buildWorkspacePoolFromProtoRegistry(s.agentsProto, root.GetWorkspaceId()))
}
