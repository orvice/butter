package application

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/genai"

	internalagent "go.orx.me/apps/butter/internal/agent"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	"go.orx.me/apps/butter/internal/repo/auth"
	butterboxrepo "go.orx.me/apps/butter/internal/repo/butterbox"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/invocation"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/runtime/runner"
	"go.orx.me/apps/butter/internal/storagequota"
	"go.orx.me/apps/butter/internal/transport/connectx"
	"go.orx.me/apps/butter/internal/userinput"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// agentRunner is the subset of *runner.Service the agent service depends
// on; tests substitute a fake implementation.
type agentRunner interface {
	IsReservedAgentName(name string) bool
	Run(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent runner.EventCallback, onCompaction runner.CompactionCallback) (string, error)
	RunSSE(ctx context.Context, agentName string, parts []*genai.Part, modelOverride string, ctxInfo *agentsv1.ContextInfo, onEvent runner.EventCallback, onCompaction runner.CompactionCallback) (string, error)
	CancelInvocation(id, workspaceID string) bool
	ResolveAgentRef(workspaceID, agentID string) (string, bool)
	GetAgentIdentity(workspaceID, name string) (agentID, displayName string, ok bool)
}

// resolveAgentRunnerRef maps a request's agent_id to the registered runtime
// agent name. agent_id is the sole agent reference on every interface
// (issue #213 contract step); an unknown id is NotFound.
func resolveAgentRunnerRef(r interface {
	ResolveAgentRef(workspaceID, agentID string) (string, bool)
}, workspaceID, agentID string) (string, error) {
	if agentID == "" {
		return "", connectx.RequiredArgument("agent_id")
	}
	name, ok := r.ResolveAgentRef(workspaceID, agentID)
	if !ok {
		return "", connectx.NotFound(fmt.Sprintf("agent %q not found", agentID))
	}
	return name, nil
}

type AgentServiceServer struct {
	// telegramGuard blocks removing an agent a Telegram Destination routes to.
	telegramGuard *TelegramReferenceGuard
	// linearGuard blocks removing an agent a Linear App routes to.
	linearGuard *LinearReferenceGuard
	// planeGuard blocks removing an agent a Plane App routes to.
	planeGuard *PlaneReferenceGuard

	repo           configrepo.AgentRepository
	images         *storagequota.Checker
	modelGroups    configrepo.ModelGroupRepository
	butterBoxRepo  butterboxrepo.Repository
	runtime        ConfigRuntime
	runnerSvc      agentRunner
	invRepo        invocation.Repository
	wsRepo         workspacerepo.Repository
	opRepo         agentoprepo.Repository
	content        agentContentCoordinator
	aguiRuns       AGUIRunStopper
	cutoverSources *AgentCutoverSources
	sessionAuth    sessionAuthorizer
}

func NewAgentServiceServer(repo configrepo.AgentRepository) *AgentServiceServer {
	return &AgentServiceServer{repo: repo}
}

// SetModelGroupRepo wires workspace model groups for group: config.model validation.
func (s *AgentServiceServer) SetModelGroupRepo(repo configrepo.ModelGroupRepository) {
	s.modelGroups = repo
}

// sessionAuthorizer applies the session access policy (satisfied by
// *SessionServiceServer): to a turn on a session that may not exist yet,
// and to the invocations of a session.
type sessionAuthorizer interface {
	AuthorizeTurn(ctx context.Context, appName, userID, sessionID string) error
	// AuthorizeInvocation answers NotFound for an invocation (given by its
	// own app, user and workspace) whose session the caller may not reach.
	AuthorizeInvocation(ctx context.Context, appName, userID, workspaceID string) error
	// InvocationScope says which of the request workspace's invocations the
	// caller may list.
	InvocationScope(ctx context.Context) (invocationScope, error)
}

// SetSessionAuthorizer wires the session access policy StreamAgent and
// InvokeAgent apply before running a turn, and the invocation RPCs apply
// to the invocations they return or cancel.
func (s *AgentServiceServer) SetSessionAuthorizer(a sessionAuthorizer) {
	s.sessionAuth = a
}

// authorizeTurn applies the session access policy to a turn: the turn runs
// with the session's whole history, so it needs the access ReplySession
// needs. Unwired, it admits only global admins.
func (s *AgentServiceServer) authorizeTurn(ctx context.Context, appName, userID, sessionID string) error {
	if s.sessionAuth == nil {
		if auth.IsAdmin(ctx) {
			return nil
		}
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("session access policy not available"))
	}
	return s.sessionAuth.AuthorizeTurn(ctx, appName, userID, sessionID)
}

// SetOperationRepo wires the durable Agent lifecycle operation store used by
// the create/save/delete/restore Sagas (issue #218).
func (s *AgentServiceServer) SetOperationRepo(repo agentoprepo.Repository) {
	s.opRepo = repo
}

// SetContentCoordinator wires the Agent Content write/publish seam (satisfied
// by *RepoBindingServiceServer) used by the lifecycle Sagas.
func (s *AgentServiceServer) SetContentCoordinator(c agentContentCoordinator) {
	s.content = c
}

// coordinator builds the Saga coordinator from the wired dependencies, or
// returns nil when lifecycle Sagas are unavailable (ops repo / content seam
// not wired) so callers fall back to the single-step path.
func (s *AgentServiceServer) coordinator() *agentOperationCoordinator {
	if s.opRepo == nil || s.content == nil {
		return nil
	}
	return newAgentOperationCoordinator(s.repo, s.opRepo, s.content, s.reloadRuntime)
}

func (s *AgentServiceServer) SetRuntime(runtime ConfigRuntime) {
	s.runtime = runtime
}

// SetRunnerService wires the runner so InvokeAgent can execute agents.
// A nil *runner.Service is ignored so the nil checks in the RPC methods
// keep working against the interface-typed field.
func (s *AgentServiceServer) SetRunnerService(svc *runner.Service) {
	if svc == nil {
		return
	}
	s.runnerSvc = svc
}

// SetImageCheck has a message with images ask first whether there is room for them.
func (s *AgentServiceServer) SetImageCheck(images *storagequota.Checker) { s.images = images }

// SetInvocationRepo wires the invocation repository used by
// ListAgentInvocations.
func (s *AgentServiceServer) SetInvocationRepo(repo invocation.Repository) {
	s.invRepo = repo
}

// SetTelegramGuard wires the Telegram reference guard after bootstrap.
func (s *AgentServiceServer) SetTelegramGuard(guard *TelegramReferenceGuard) {
	s.telegramGuard = guard
}

// SetLinearGuard wires the Linear App reference guard after bootstrap.
func (s *AgentServiceServer) SetLinearGuard(guard *LinearReferenceGuard) {
	s.linearGuard = guard
}

// SetPlaneGuard wires the Plane App reference guard after bootstrap.
func (s *AgentServiceServer) SetPlaneGuard(guard *PlaneReferenceGuard) {
	s.planeGuard = guard
}

// SetWorkspaceRepo wires the workspace repository used for role-based
// authorization of owner/admin-gated RPCs.
func (s *AgentServiceServer) SetWorkspaceRepo(repo workspacerepo.Repository) {
	s.wsRepo = repo
}

// SetButterBoxRepo wires the ButterBox repository used to verify that a PI or
// CURSOR agent references an existing box at write time (ADR-0011).
func (s *AgentServiceServer) SetButterBoxRepo(repo butterboxrepo.Repository) {
	s.butterBoxRepo = repo
}

// butterBoxRef reports the ButterBox a box-backed agent (PI, CURSOR) binds,
// together with its kind and config field path. ok is false for every other
// agent type or a box-backed agent without its config block.
func butterBoxRef(a *agentsv1.Agent) (kind, field, boxID string, ok bool) {
	switch a.GetType() {
	case agentsv1.AgentType_AGENT_TYPE_PI:
		if pi := a.GetConfig().GetPi(); pi != nil {
			return "pi", "config.pi.butterbox_id", strings.TrimSpace(pi.GetButterboxId()), true
		}
	case agentsv1.AgentType_AGENT_TYPE_CURSOR:
		if c := a.GetConfig().GetCursor(); c != nil {
			return "cursor", "config.cursor.butterbox_id", strings.TrimSpace(c.GetButterboxId()), true
		}
	}
	return "", "", "", false
}

// canonicalizeButterBoxRef trims the stored box reference of a box-backed
// agent in place.
func canonicalizeButterBoxRef(a *agentsv1.Agent) {
	switch a.GetType() {
	case agentsv1.AgentType_AGENT_TYPE_PI:
		if pi := a.GetConfig().GetPi(); pi != nil {
			pi.ButterboxId = strings.TrimSpace(pi.GetButterboxId())
		}
	case agentsv1.AgentType_AGENT_TYPE_CURSOR:
		if c := a.GetConfig().GetCursor(); c != nil {
			c.ButterboxId = strings.TrimSpace(c.GetButterboxId())
		}
	}
}

// validateBoxAgentWrite canonicalizes a box-backed agent's (PI, CURSOR)
// binding, runs pure config validation, and verifies that the referenced
// ButterBox is usable for this write. Disabling a box blocks new bindings but
// does not break agents that were already bound to it.
func (s *AgentServiceServer) validateBoxAgentWrite(ctx context.Context, wsID string, agent *agentsv1.Agent) error {
	canonicalizeButterBoxRef(agent)
	if err := internalagent.ValidatePiAgent(agent); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateCursorAgent(agent); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	kind, field, boxID, ok := butterBoxRef(agent)
	if !ok || s.butterBoxRepo == nil {
		return nil
	}
	box, err := s.butterBoxRepo.Get(ctx, wsID, boxID)
	if err != nil {
		if errors.Is(err, butterboxrepo.ErrNotFound) {
			return connectx.InvalidArgument(field,
				fmt.Sprintf("butterbox %q not found in this workspace; register it via ButterBoxService first", boxID))
		}
		return connectx.InternalWith(err)
	}
	if box.GetEnabled() {
		return nil
	}

	// Existing bindings remain valid after an operator disables the box. The
	// current row is also compared canonically so a legacy spaced ID can be
	// repaired by the next write without being mistaken for a repoint.
	if agent.GetAgentId() != "" {
		current, getErr := s.repo.GetAgent(ctx, wsID, agent.GetAgentId())
		switch {
		case getErr == nil:
			if curKind, _, curBox, curOK := butterBoxRef(current); curOK && curKind == kind && curBox == boxID {
				return nil
			}
		case !errors.Is(getErr, configrepo.ErrNotFound):
			return connectx.InternalWith(getErr)
		}
	}
	return connectx.InvalidArgument(field,
		fmt.Sprintf("butterbox %q is disabled and cannot accept new %s agent bindings; enable it or choose another box", boxID, kind))
}

func (s *AgentServiceServer) validateAgentModelWrite(ctx context.Context, wsID string, agent *agentsv1.Agent) error {
	if !agentTypeRequiresPrompt(agent.GetType()) {
		return nil
	}
	model := strings.TrimSpace(agent.GetConfig().GetModel())
	if model == "" {
		return nil
	}
	return ValidateWorkspaceGroupModelRef(ctx, wsID, model, "config.model", s.modelGroups)
}

func (s *AgentServiceServer) validateTurnModelOverride(ctx context.Context, wsID, ref string) error {
	return ValidateWorkspaceGroupModelRef(ctx, wsID, ref, "model_override", s.modelGroups)
}

// overlayActiveContent replaces description/instruction/global_instruction on
// agents whose content is Git-owned. When the workspace has no binding or no
// published Active Revision the agents pass through unchanged. A published
// revision whose exact snapshot is unavailable is an error, never a DB fallback.
func (s *AgentServiceServer) overlayActiveContent(ctx context.Context, wsID string, agents ...*agentsv1.Agent) error {
	if s.content == nil {
		return nil
	}
	snap, err := s.content.GetActiveSnapshot(ctx, wsID)
	if err != nil {
		return err
	}
	if snap == nil || len(snap.Entries) == 0 {
		return nil
	}
	for _, a := range agents {
		agentID := a.GetAgentId()
		if agentID == "" {
			continue
		}
		c, ok := snap.Entries[agentID]
		if !ok {
			continue
		}
		a.Description = c.Description
		if a.Config == nil {
			a.Config = &agentsv1.AgentConfig{}
		}
		a.Config.Instruction = c.Instruction
		a.Config.GlobalInstruction = c.GlobalInstruction
	}
	return nil
}

func (s *AgentServiceServer) ListAgents(ctx context.Context, req *connect.Request[agentsv1.ListAgentsRequest]) (*connect.Response[agentsv1.ListAgentsResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	agents, err := s.repo.ListAgents(ctx, wsID)
	if err != nil {
		return nil, toConnectError(err)
	}

	if err := s.overlayActiveContent(ctx, wsID, agents...); err != nil {
		return nil, connectx.InternalWith(err)
	}

	sort.SliceStable(agents, func(i, j int) bool {
		return agents[i].GetName() < agents[j].GetName()
	})

	total := int32(len(agents))
	pageSize := req.Msg.GetPageSize()
	if pageSize <= 0 {
		pageSize = 50
	}
	if pageSize > 200 {
		pageSize = 200
	}
	offset := 0
	if token := req.Msg.GetPageToken(); token != "" {
		if raw, err := base64.StdEncoding.DecodeString(token); err == nil {
			if n, err := strconv.Atoi(string(raw)); err == nil && n >= 0 {
				offset = n
			}
		}
	}
	if offset >= len(agents) {
		return connect.NewResponse(&agentsv1.ListAgentsResponse{Total: total}), nil
	}
	end := offset + int(pageSize)
	if end > len(agents) {
		end = len(agents)
	}
	next := ""
	if end < len(agents) {
		next = base64.StdEncoding.EncodeToString([]byte(strconv.Itoa(end)))
	}
	return connect.NewResponse(&agentsv1.ListAgentsResponse{
		Agents:        agents[offset:end],
		NextPageToken: next,
		Total:         total,
	}), nil
}

func (s *AgentServiceServer) ReloadAgents(ctx context.Context, _ *connect.Request[agentsv1.ReloadAgentsRequest]) (*connect.Response[agentsv1.ReloadAgentsResponse], error) {
	logger := log.FromContext(ctx)
	if s.runtime == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("config runtime not wired"))
	}
	logger.Info("reloading agent runtime")
	if err := s.runtime.ReloadRunner(ctx); err != nil {
		logger.Error("reload agent runtime failed", "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("agent runtime reloaded")
	return connect.NewResponse(&agentsv1.ReloadAgentsResponse{ReloadedAt: timestamppb.New(time.Now().UTC())}), nil
}

func (s *AgentServiceServer) GetAgent(ctx context.Context, req *connect.Request[agentsv1.GetAgentRequest]) (*connect.Response[agentsv1.GetAgentResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	aid := req.Msg.GetAgentId()
	if aid == "" {
		return nil, connectx.RequiredArgument("agent_id")
	}
	a, err := s.repo.GetAgent(ctx, wsID, aid)
	if err != nil {
		return nil, toConnectError(err)
	}
	if err := s.overlayActiveContent(ctx, wsID, a); err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.GetAgentResponse{Agent: a}), nil
}

func (s *AgentServiceServer) CreateAgent(ctx context.Context, req *connect.Request[agentsv1.CreateAgentRequest]) (*connect.Response[agentsv1.CreateAgentResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	agent := proto.Clone(req.Msg.GetAgent()).(*agentsv1.Agent)
	name := agent.GetName()
	if s.runnerSvc != nil && s.runnerSvc.IsReservedAgentName(name) {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("agent name %q is reserved by a built-in agent", name))
	}
	if err := internalagent.ValidateContextGuard(agent); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMemoryConfig(agent); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMCPCodeMode(agent); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMCPToolSearch(agent); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateResultCardConfig(agent); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateWorkflowAgent(agent); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.validateBoxAgentWrite(ctx, wsID, agent); err != nil {
		return nil, err
	}
	if err := s.validateAgentModelWrite(ctx, wsID, agent); err != nil {
		return nil, err
	}

	// Every new agent is created with an immutable agent_id and composes
	// children via ID references — the embedded sub_agents write path is
	// gone.
	if agent.GetAgentId() == "" {
		return nil, connectx.RequiredArgument("agent_id")
	}
	if len(agent.GetSubAgents()) > 0 {
		return nil, connectx.InvalidArgument("sub_agents",
			"is no longer writable; create child agents and reference them via child_agent_ids")
	}
	if err := internalagent.ValidateAgentID(agent.GetAgentId()); err != nil {
		return nil, connectx.InvalidArgument("agent_id", err.Error())
	}
	agent.LifecycleStatus = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_ACTIVE
	agent.WorkspaceId = wsID
	if len(agent.GetChildAgentIds()) > 0 {
		pool, err := s.repo.ListAgents(ctx, wsID)
		if err != nil {
			return nil, toConnectError(err)
		}
		if err := internalagent.ValidateAgentRelationships(agent, pool); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	logger := log.FromContext(ctx)
	coord := s.coordinator()
	bound := false
	if coord != nil {
		bound, err = s.content.HasBinding(ctx, wsID)
		if err != nil {
			return nil, connectx.InternalWith(err)
		}
		if bound {
			if err := s.requireOwnerOrAdmin(ctx, wsID); err != nil {
				return nil, err
			}
			initial := req.Msg.GetInitialContent()
			if agentTypeRequiresPrompt(agent.GetType()) && strings.TrimSpace(initial.GetPrompt()) == "" {
				return nil, connectx.RequiredArgument("initial_content.prompt")
			}
			reqJSON, err := createOperationRequestJSON(agent, initial)
			if err != nil {
				return nil, connectx.InternalWith(err)
			}
			created, op, vErrs, found, err := coord.resumeExisting(ctx, wsID, req.Msg.GetOperationId(),
				agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_CREATE, agent.GetAgentId(), reqJSON, 0, "")
			if found {
				if err != nil {
					return nil, operationError(err, op)
				}
				if len(vErrs) > 0 {
					return nil, operationError(contentValidationError(vErrs), op)
				}
				return connect.NewResponse(&agentsv1.CreateAgentResponse{Agent: created, Operation: op, AgentIdReused: s.agentIDReused(ctx, wsID, agent.GetAgentId())}), nil
			}
		}
	}

	// Pre-flight ID check for friendlier diagnostics; the unique
	// (workspace_id, agent_id) index still closes the race on insert.
	existing, err := s.repo.GetAgent(ctx, wsID, agent.GetAgentId())
	switch {
	case err == nil:
		// A DELETED tombstone keeps its ID reserved; steer the caller to
		// RestoreAgent rather than reporting a bare conflict (issue #218).
		if existing.GetLifecycleStatus() == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED {
			return nil, connect.NewError(connect.CodeFailedPrecondition,
				fmt.Errorf("agent_id %q belongs to a deleted agent; use RestoreAgent to reactivate it", agent.GetAgentId()))
		}
		return nil, connect.NewError(connect.CodeAlreadyExists,
			fmt.Errorf("agent_id %q is already in use in this workspace", agent.GetAgentId()))
	case !errors.Is(err, configrepo.ErrNotFound):
		return nil, toConnectError(err)
	}

	// Git-bound workspace with a Saga coordinator: create through the durable
	// lifecycle Saga (PROVISIONING → commit content → publish → ACTIVE).
	if coord != nil {
		if bound {
			// Before there is an operation: one that is refused would stay forever,
			// and could be retried when the ID has long been taken by another agent.
			if err := s.repo.RoomForAgent(ctx, wsID); err != nil {
				return nil, toConnectError(err)
			}
			initial := req.Msg.GetInitialContent()
			logger.Info("creating bound agent via saga", "workspace_id", wsID, "agent", agent.GetName())
			created, op, vErrs, err := coord.RunCreate(ctx, wsID, agent, initial, req.Msg.GetOperationId())
			if err != nil {
				return nil, operationError(err, op)
			}
			if len(vErrs) > 0 {
				return nil, operationError(contentValidationError(vErrs), op)
			}
			return connect.NewResponse(&agentsv1.CreateAgentResponse{Agent: created, Operation: op, AgentIdReused: s.agentIDReused(ctx, wsID, agent.GetAgentId())}), nil
		}
	}

	logger.Info("creating agent", "workspace_id", wsID, "agent", agent.GetName(), "type", agent.GetType().String())
	a, err := mutateWithRuntime(
		func() (*agentsv1.Agent, error) {
			return s.repo.CreateAgent(ctx, wsID, agent)
		},
		func() error {
			return s.reloadRuntime(ctx)
		},
		func() error {
			if err := s.repo.DeleteAgent(ctx, wsID, agent.GetAgentId()); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logFailure(ctx, "create agent failed", err, "workspace_id", wsID, "agent", agent.GetName())
		return nil, toConnectError(err)
	}
	logger.Info("agent created", "workspace_id", wsID, "agent", a.GetName(), "type", a.GetType().String())
	return connect.NewResponse(&agentsv1.CreateAgentResponse{Agent: a, AgentIdReused: s.agentIDReused(ctx, wsID, a.GetAgentId())}), nil
}

// agentIDReused reports whether the ID of a new agent was that of another one. The
// agent exists by now, so without an answer the client is only not told.
func (s *AgentServiceServer) agentIDReused(ctx context.Context, workspaceID, agentID string) bool {
	reused, err := s.repo.AgentIDPurged(ctx, workspaceID, agentID)
	if err != nil {
		log.FromContext(ctx).Warn("could not find out whether an agent ID was used before", "workspace_id", workspaceID, "agent_id", agentID, "err", err)
	}
	return reused
}

func (s *AgentServiceServer) UpdateAgent(ctx context.Context, req *connect.Request[agentsv1.UpdateAgentRequest]) (*connect.Response[agentsv1.UpdateAgentResponse], error) {
	a, err := s.updateAgent(ctx, req.Msg.GetAgent(), nil)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.UpdateAgentResponse{Agent: a}), nil
}

// UpdateAgentIfVersion is UpdateAgent for a caller that changed an agent it
// read with GetAgent: it aborts when the agent is no longer at that version. It
// also refuses what UpdateAgent leaves out without an error, which are changes
// of a deleted agent and of content that the workspace's Git repository owns.
func (s *AgentServiceServer) UpdateAgentIfVersion(ctx context.Context, agent *agentsv1.Agent, version int64) (*agentsv1.Agent, error) {
	return s.updateAgent(ctx, agent, &version)
}

func (s *AgentServiceServer) updateAgent(ctx context.Context, agent *agentsv1.Agent, expectedVersion *int64) (*agentsv1.Agent, error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	update := proto.Clone(agent).(*agentsv1.Agent)
	if err := internalagent.ValidateContextGuard(update); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMemoryConfig(update); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMCPCodeMode(update); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMCPToolSearch(update); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateResultCardConfig(update); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateWorkflowAgent(update); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.validateBoxAgentWrite(ctx, wsID, update); err != nil {
		return nil, err
	}
	if err := s.validateAgentModelWrite(ctx, wsID, update); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	// agent_id is the only lookup key (issue #241); the runtime name is
	// server-controlled and never selects the record.
	if agent.GetAgentId() == "" {
		return nil, connectx.RequiredArgument("agent.agent_id")
	}
	prev, err := s.repo.GetAgent(ctx, wsID, agent.GetAgentId())
	if err != nil {
		return nil, toConnectError(err)
	}
	if expectedVersion != nil {
		if prev.GetVersion() != *expectedVersion {
			return nil, errAgentVersionChanged()
		}
		if prev.GetLifecycleStatus() == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED {
			return nil, connect.NewError(connect.CodeFailedPrecondition,
				errors.New("agent is deleted; restore it before updating it"))
		}
	}

	update.Name = prev.GetName()
	update.LifecycleStatus = prev.GetLifecycleStatus()
	update.LegacyName = prev.GetLegacyName()
	update.CreatedAt = prev.GetCreatedAt()
	update.DeletedAt = prev.GetDeletedAt()
	if s.content != nil {
		// Content is only read-only through this API once it is Git-owned (bound
		// AND an Active Revision published). A bound-but-not-yet-onboarded
		// workspace stays database-owned, so its content remains editable here —
		// which is also what lets an operator fix content and re-run a failed
		// EXPORT_CURRENT onboarding through the normal API (#219).
		gitOwned, bindErr := s.content.IsContentGitOwned(ctx, wsID)
		if bindErr != nil {
			return nil, connectx.InternalWith(bindErr)
		}
		if gitOwned {
			if _, snapshotErr := s.content.GetActiveSnapshot(ctx, wsID); snapshotErr != nil {
				return nil, connectx.InternalWith(snapshotErr)
			}
			if expectedVersion != nil {
				shown := proto.Clone(prev).(*agentsv1.Agent)
				if err := s.overlayActiveContent(ctx, wsID, shown); err != nil {
					return nil, connectx.InternalWith(err)
				}
				if !equalAgentContent(update, shown) {
					return nil, connect.NewError(connect.CodeFailedPrecondition,
						errors.New("description, instruction and global_instruction come from the workspace's Git repository; change them there"))
				}
			}
			update.Description = prev.GetDescription()
			if update.Config == nil && prev.GetConfig() != nil {
				update.Config = &agentsv1.AgentConfig{}
			}
			if update.Config != nil {
				update.Config.Instruction = prev.GetConfig().GetInstruction()
				update.Config.GlobalInstruction = prev.GetConfig().GetGlobalInstruction()
			}
		}
	}

	// Embedded sub_agents are read-only legacy state: a historical record
	// round-trips unchanged, but the embedded tree cannot be mutated.
	if !equalSubAgents(update.GetSubAgents(), prev.GetSubAgents()) {
		return nil, connectx.InvalidArgument("sub_agents",
			"is no longer writable; compose via child_agent_ids")
	}

	if len(update.GetChildAgentIds()) > 0 {
		pool, err := s.repo.ListAgents(ctx, wsID)
		if err != nil {
			return nil, toConnectError(err)
		}
		update.WorkspaceId = wsID
		for i, a := range pool {
			if a.GetAgentId() == update.GetAgentId() {
				pool[i] = update
				break
			}
		}
		if err := internalagent.ValidateAgentRelationships(update, pool); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	logger.Info("updating agent", "workspace_id", wsID, "agent", update.GetName())

	var applied *agentsv1.Agent
	a, err := mutateWithRuntime(
		func() (*agentsv1.Agent, error) {
			var applyErr error
			applied, applyErr = s.repo.UpdateAgentCAS(ctx, wsID, update, prev.GetVersion())
			return applied, applyErr
		},
		func() error {
			return s.reloadRuntime(ctx)
		},
		func() error {
			expected := prev.GetVersion() + 1
			if applied != nil {
				expected = applied.GetVersion()
			}
			if _, err := s.repo.UpdateAgentCAS(ctx, wsID, proto.Clone(prev).(*agentsv1.Agent), expected); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("update agent failed", "workspace_id", wsID, "agent", agent.GetName(), "err", err)
		if errors.Is(err, configrepo.ErrVersionConflict) {
			return nil, errAgentVersionChanged()
		}
		return nil, toConnectError(err)
	}
	logger.Info("agent updated", "workspace_id", wsID, "agent", a.GetName())
	if err := s.overlayActiveContent(ctx, wsID, a); err != nil {
		return nil, connectx.InternalWith(err)
	}
	return a, nil
}

func errAgentVersionChanged() *connect.Error {
	return connect.NewError(connect.CodeAborted,
		errors.New("agent version changed since it was read; re-read and retry"))
}

// equalAgentContent compares the fields that a Git-bound workspace keeps in its
// repository.
func equalAgentContent(a, b *agentsv1.Agent) bool {
	return a.GetDescription() == b.GetDescription() &&
		a.GetConfig().GetInstruction() == b.GetConfig().GetInstruction() &&
		a.GetConfig().GetGlobalInstruction() == b.GetConfig().GetGlobalInstruction()
}

func (s *AgentServiceServer) DeleteAgent(ctx context.Context, req *connect.Request[agentsv1.DeleteAgentRequest]) (*connect.Response[agentsv1.DeleteAgentResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)

	aid := req.Msg.GetAgentId()
	if aid == "" {
		return nil, connectx.RequiredArgument("agent_id")
	}
	prev, err := s.repo.GetAgent(ctx, wsID, aid)
	if err != nil {
		return nil, toConnectError(err)
	}
	agentName := prev.GetName()
	// A Telegram Destination that routes to this agent would silently stop
	// working; block the delete and name the destinations instead (#264).
	if err := s.telegramGuard.CheckAgentRemovable(ctx, wsID, prev.GetAgentId()); err != nil {
		return nil, err
	}
	// Likewise for a Linear App: its delegated issues would never be
	// answered (ADR-0015).
	if err := s.linearGuard.CheckAgentRemovable(ctx, wsID, prev.GetAgentId()); err != nil {
		return nil, err
	}
	// And for a Plane App (spec #487, ticket #497): a registration whose
	// Agent disappeared would silently never answer.
	if err := s.planeGuard.CheckAgentRemovable(ctx, wsID, prev.GetAgentId()); err != nil {
		return nil, err
	}
	coord := s.coordinator()
	if coord != nil && req.Msg.GetOperationId() != "" {
		reqJSON, jsonErr := deleteOperationRequestJSON(prev)
		if jsonErr != nil {
			return nil, connectx.InternalWith(jsonErr)
		}
		_, op, _, found, resumeErr := coord.resumeExisting(ctx, wsID, req.Msg.GetOperationId(),
			agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_DELETE, prev.GetAgentId(), reqJSON, 0, "")
		if found {
			if resumeErr != nil {
				return nil, operationError(resumeErr, op)
			}
			return connect.NewResponse(&agentsv1.DeleteAgentResponse{Operation: op}), nil
		}
	}

	if agentID := prev.GetAgentId(); agentID != "" {
		pool, err := s.repo.ListAgents(ctx, wsID)
		if err != nil {
			return nil, toConnectError(err)
		}
		if err := internalagent.ValidateNoOrphanedReferences(agentID, pool); err != nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, err)
		}
	}

	// Already a tombstone: deleting again is a no-op (idempotent).
	if prev.GetLifecycleStatus() == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED {
		return connect.NewResponse(&agentsv1.DeleteAgentResponse{}), nil
	}

	logger.Info("deleting (tombstoning) agent", "workspace_id", wsID, "agent", agentName)

	// Soft delete: with a Saga coordinator the delete is a durable TOMBSTONE
	// operation that flips lifecycle to DELETED while retaining the Agent ID
	// and any Git content (issue #218). Restore reactivates the same entity.
	if coord != nil {
		op, err := coord.RunDelete(ctx, wsID, prev, req.Msg.GetOperationId())
		if err != nil {
			logger.Error("tombstone agent failed", "workspace_id", wsID, "agent", agentName, "err", err)
			return nil, operationError(err, op)
		}
		logger.Info("agent tombstoned", "workspace_id", wsID, "agent", agentName)
		return connect.NewResponse(&agentsv1.DeleteAgentResponse{Operation: op}), nil
	}

	// No coordinator (unbound / legacy wiring): tombstone directly via the
	// single-step mutation seam.
	tombstone := proto.Clone(prev).(*agentsv1.Agent)
	tombstone.LifecycleStatus = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED
	tombstone.DeletedAt = timestamppb.New(time.Now())
	var applied *agentsv1.Agent
	_, err = mutateWithRuntime(
		func() (*agentsv1.Agent, error) {
			var applyErr error
			applied, applyErr = s.repo.UpdateAgentCAS(ctx, wsID, tombstone, prev.GetVersion())
			return applied, applyErr
		},
		func() error {
			return s.reloadRuntime(ctx)
		},
		func() error {
			expected := prev.GetVersion() + 1
			if applied != nil {
				expected = applied.GetVersion()
			}
			if _, err := s.repo.UpdateAgentCAS(ctx, wsID, proto.Clone(prev).(*agentsv1.Agent), expected); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("delete agent failed", "workspace_id", wsID, "agent", agentName, "err", err)
		if errors.Is(err, configrepo.ErrVersionConflict) {
			return nil, connect.NewError(connect.CodeAborted,
				errors.New("agent version changed since it was read; re-read and retry"))
		}
		return nil, toConnectError(err)
	}
	purgeDeletedAgents(ctx, s.repo, wsID)
	logger.Info("agent tombstoned", "workspace_id", wsID, "agent", agentName)
	return connect.NewResponse(&agentsv1.DeleteAgentResponse{}), nil
}

func (s *AgentServiceServer) InvokeAgent(ctx context.Context, req *connect.Request[agentsv1.InvokeAgentRequest]) (*connect.Response[agentsv1.InvokeAgentResponse], error) {
	if s.runnerSvc == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("runner service not available"))
	}
	if req.Msg.GetInput() == "" {
		return nil, connectx.RequiredArgument("input")
	}
	// The same cap as a text part, so the runner and session storage never
	// take a larger single input.
	if len(req.Msg.GetInput()) > userinput.MaxTextBytes {
		return nil, connectx.InvalidArgument("input",
			"exceeds maximum allowed size of "+strconv.Itoa(userinput.MaxTextBytes)+" bytes")
	}

	appName := req.Msg.GetAppName()
	if appName == "" {
		appName = "api"
	}
	userID := turnUserID(ctx, req.Msg.GetUserId())
	sessionID := req.Msg.GetSessionId()
	if sessionID == "" {
		sessionID = "invoke-" + uuid.NewString()
	}

	// An empty workspace on ctxInfo makes the runner treat the call as a
	// system path and skip the tenant boundary check, so non-admin callers
	// must always carry a validated workspace.
	wsID, hasWorkspace := workspace.FromContext(ctx)
	if !hasWorkspace && !auth.IsAdmin(ctx) {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("workspace required (set X-Workspace-ID header)"))
	}
	agentName, err := resolveAgentRunnerRef(s.runnerSvc, wsID, req.Msg.GetAgentId())
	if err != nil {
		return nil, err
	}
	if err := s.authorizeTurn(ctx, appName, userID, sessionID); err != nil {
		return nil, err
	}
	if err := s.validateTurnModelOverride(ctx, wsID, req.Msg.GetModelOverride()); err != nil {
		return nil, err
	}
	ctxInfo := &agentsv1.ContextInfo{
		Uuid:        uuid.NewString(),
		SessionId:   sessionID,
		UserId:      userID,
		ChannelName: appName,
		Source:      agentsv1.ContextSource_CONTEXT_SOURCE_API,
		WorkspaceId: wsID,
	}

	logger := log.FromContext(ctx)
	logger.Info("invoking agent",
		"workspace_id", wsID,
		"agent", agentName,
		"agent_id", req.Msg.GetAgentId(),
		"app_name", appName,
		"user_id", userID,
		"session_id", sessionID,
		"model_override", req.Msg.GetModelOverride(),
		"input_len", len(req.Msg.GetInput()),
	)
	parts := []*genai.Part{{Text: req.Msg.GetInput()}}
	start := time.Now()
	response, err := s.runnerSvc.Run(ctx, agentName, parts, req.Msg.GetModelOverride(), ctxInfo, nil, nil)
	if err != nil {
		logFailure(ctx, "agent invocation failed", err,
			"workspace_id", wsID,
			"agent", agentName,
			"session_id", sessionID,
			"elapsed_ms", time.Since(start).Milliseconds(),
		)
		return nil, turnError(err)
	}
	logger.Info("agent invocation completed",
		"workspace_id", wsID,
		"agent", agentName,
		"session_id", sessionID,
		"elapsed_ms", time.Since(start).Milliseconds(),
	)
	return connect.NewResponse(&agentsv1.InvokeAgentResponse{SessionId: sessionID, Response: response}), nil
}

func (s *AgentServiceServer) ListAgentInvocations(ctx context.Context, req *connect.Request[agentsv1.ListAgentInvocationsRequest]) (*connect.Response[agentsv1.ListAgentInvocationsResponse], error) {
	if s.invRepo == nil {
		return connect.NewResponse(&agentsv1.ListAgentInvocationsResponse{}), nil
	}
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	// Only the invocations whose sessions the caller may reach, narrowed in
	// the store so the page and the total answer for what they may see.
	filter := invocation.ListFilter{
		WorkspaceID: wsID,
		AgentID:     req.Msg.GetAgentId(),
		AgentName:   req.Msg.GetAgentName(),
		SessionID:   req.Msg.GetSessionId(),
	}
	if s.sessionAuth == nil {
		if !auth.IsAdmin(ctx) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("session access policy not available"))
		}
	} else {
		scope, err := s.sessionAuth.InvocationScope(ctx)
		if err != nil {
			return nil, err
		}
		if !scope.all {
			filter.UserID, filter.OrAppPrefixes = scope.userID, scope.appPrefixes
		}
	}
	invs, next, total, err := s.invRepo.List(ctx, filter, req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.ListAgentInvocationsResponse{
		Invocations:   invs,
		NextPageToken: next,
		Total:         total,
	}), nil
}

func (s *AgentServiceServer) CancelAgentInvocation(ctx context.Context, req *connect.Request[agentsv1.CancelAgentInvocationRequest]) (*connect.Response[agentsv1.CancelAgentInvocationResponse], error) {
	if s.runnerSvc == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("runner service not available"))
	}
	if req.Msg.GetInvocationId() == "" {
		return nil, connectx.RequiredArgument("invocation_id")
	}
	// Scope the cancel to the caller's workspace; admins without a workspace
	// header keep the global (system) cancel path.
	wsID, hasWorkspace := workspace.FromContext(ctx)
	if !hasWorkspace && !auth.IsAdmin(ctx) {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("workspace required (set X-Workspace-ID header)"))
	}

	// The invocation's session decides who may cancel it, so an invocation
	// the store does not hold is not the caller's to cancel; only a global
	// admin keeps the runner path for one.
	var inv *agentsv1.Invocation
	if s.invRepo == nil {
		if !auth.IsAdmin(ctx) {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("invocation repository not available"))
		}
	} else {
		stored, err := getInvocation(ctx, s.invRepo, wsID, req.Msg.GetInvocationId())
		switch {
		case err == nil:
			if err := s.authorizeInvocationAccess(ctx, wsID, stored); err != nil {
				return nil, err
			}
			inv = stored
		case errors.Is(err, invocation.ErrNotFound):
			if !auth.IsAdmin(ctx) {
				return nil, connectx.NotFound("invocation not found")
			}
		default:
			return nil, connectx.InternalWith(err)
		}
	}

	var cancelled bool
	if inv != nil && inv.GetSource() == invocation.SourceAGUIDetached {
		// A Detached AG-UI run owns its record and is stopped through the
		// AG-UI Stop, which reaches it on any Pod. The runner never
		// registered it, and would reach only this Pod anyway.
		stopped, err := s.stopAGUIRun(ctx, inv)
		if err != nil {
			return nil, err
		}
		cancelled = stopped
	} else {
		cancelled = s.runnerSvc.CancelInvocation(req.Msg.GetInvocationId(), wsID)
	}
	log.FromContext(ctx).Info("cancel agent invocation requested",
		"invocation_id", req.Msg.GetInvocationId(),
		"workspace_id", wsID,
		"cancelled", cancelled,
	)
	return connect.NewResponse(&agentsv1.CancelAgentInvocationResponse{Cancelled: cancelled}), nil
}

// AGUIRunStopper stops a Detached AG-UI run on any Pod (ADR-0016 decision
// 4). *httpHandler.AGUIHandler implements it.
type AGUIRunStopper interface {
	// StopInvocation asks the run with this Invocation, on the thread of
	// this user and session, to stop while it runs; never a later run on the
	// thread. stopped reports whether the Stop was accepted.
	StopInvocation(ctx context.Context, workspaceID, userID, sessionID, invocationID string) (stopped bool, err error)
}

// SetAGUIRunStopper wires the AG-UI Stop, which CancelAgentInvocation uses
// for AG-UI-owned Invocations.
func (s *AgentServiceServer) SetAGUIRunStopper(stopper AGUIRunStopper) {
	s.aguiRuns = stopper
}

// stopAGUIRun stops the Detached AG-UI run an AG-UI-owned Invocation records.
// The Stop is accepted at once; the run ends CANCELLED as soon as it has
// cancelled its turn, on whichever Pod runs it.
func (s *AgentServiceServer) stopAGUIRun(ctx context.Context, inv *agentsv1.Invocation) (bool, error) {
	if s.aguiRuns == nil {
		return false, connect.NewError(connect.CodeFailedPrecondition, errors.New("AG-UI runs cannot be stopped here: the AG-UI Stop is not available"))
	}
	stopped, err := s.aguiRuns.StopInvocation(ctx, inv.GetWorkspaceId(), inv.GetUserId(), inv.GetSessionId(), inv.GetId())
	if err != nil {
		log.FromContext(ctx).Error("stopping the AG-UI run failed", "invocation_id", inv.GetId(), "err", err)
		return false, connect.NewError(connect.CodeUnavailable, errors.New("the AG-UI run could not be stopped; retry later"))
	}
	return stopped, nil
}

func (s *AgentServiceServer) GetAgentRuntimeStatus(ctx context.Context, req *connect.Request[agentsv1.GetAgentRuntimeStatusRequest]) (*connect.Response[agentsv1.GetAgentRuntimeStatusResponse], error) {
	aid := req.Msg.GetAgentId()
	if aid == "" {
		return nil, connectx.RequiredArgument("agent_id")
	}
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	a, err := s.repo.GetAgent(ctx, wsID, aid)
	if err != nil {
		return nil, toConnectError(err)
	}
	target := statusTarget{name: a.GetName(), agentID: aid}
	statuses, err := s.runtimeStatuses(ctx, wsID, []statusTarget{target})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.GetAgentRuntimeStatusResponse{Status: statuses[0]}), nil
}

func (s *AgentServiceServer) ListAgentRuntimeStatuses(ctx context.Context, req *connect.Request[agentsv1.ListAgentRuntimeStatusesRequest]) (*connect.Response[agentsv1.ListAgentRuntimeStatusesResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	agents, err := s.repo.ListAgents(ctx, wsID)
	if err != nil {
		return nil, toConnectError(err)
	}
	if len(req.Msg.GetNames()) > 0 {
		return nil, connectx.InvalidArgument("names",
			"is no longer supported; filter by agent_ids")
	}
	byID := make(map[string]*agentsv1.Agent, len(agents))
	for _, a := range agents {
		if id := a.GetAgentId(); id != "" {
			byID[id] = a
		}
	}

	var targets []statusTarget
	if len(req.Msg.GetAgentIds()) > 0 {
		for _, id := range req.Msg.GetAgentIds() {
			a, ok := byID[id]
			if !ok {
				return nil, connectx.NotFound(fmt.Sprintf("agent %q not found", id))
			}
			targets = append(targets, statusTarget{name: a.GetName(), agentID: id})
		}
	} else {
		for _, a := range agents {
			targets = append(targets, statusTarget{name: a.GetName(), agentID: a.GetAgentId()})
		}
	}
	statuses, err := s.runtimeStatuses(ctx, wsID, targets)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.ListAgentRuntimeStatusesResponse{Statuses: statuses}), nil
}

// statusTarget names one agent whose runtime status is being derived: the
// runtime (legacy) name keys the invocation summaries, the agent_id is echoed
// on the status row so clients can key rows by the immutable identifier.
type statusTarget struct {
	name    string
	agentID string
}

// runtimeStatuses derives AgentRuntimeStatus for the target agents from a
// single invocation repo query. Agents with no invocations (or when the repo
// is not wired) are reported as IDLE. The result preserves the target order.
func (s *AgentServiceServer) runtimeStatuses(ctx context.Context, workspaceID string, targets []statusTarget) ([]*agentsv1.AgentRuntimeStatus, error) {
	out := make([]*agentsv1.AgentRuntimeStatus, len(targets))
	names := make([]string, len(targets))
	for i, t := range targets {
		names[i] = t.name
		out[i] = &agentsv1.AgentRuntimeStatus{
			Name:    t.name,
			AgentId: t.agentID,
			State:   agentsv1.AgentRuntimeState_AGENT_RUNTIME_STATE_IDLE,
		}
	}
	if s.invRepo == nil || len(names) == 0 {
		return out, nil
	}
	summaries, err := s.invRepo.StatusSummaries(ctx, workspaceID, names)
	if err != nil {
		return nil, connectx.InternalWith(fmt.Errorf("query invocation status: %w", err))
	}
	for _, status := range out {
		sum, ok := summaries[status.GetName()]
		if !ok || sum.Latest == nil {
			continue
		}
		latest := sum.Latest
		status.LastInvocationId = latest.GetId()
		if ts := latest.GetFinishedAt(); ts != nil {
			status.LastRunAt = ts
		} else if ts := latest.GetStartedAt(); ts != nil {
			status.LastRunAt = ts
		}
		switch latest.GetStatus() {
		case agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED:
			status.State = agentsv1.AgentRuntimeState_AGENT_RUNTIME_STATE_FAILED
		case agentsv1.InvocationStatus_INVOCATION_STATUS_RUNNING:
			status.State = agentsv1.AgentRuntimeState_AGENT_RUNTIME_STATE_RUNNING
		default:
			status.State = agentsv1.AgentRuntimeState_AGENT_RUNTIME_STATE_IDLE
		}
		status.InFlight = sum.Running
		if status.InFlight > 0 {
			status.State = agentsv1.AgentRuntimeState_AGENT_RUNTIME_STATE_RUNNING
		}
	}
	return out, nil
}

// AssignAgentID is retired (issue #241): the Agent ID rollout is complete and
// the repository no longer resolves Agents by name, so there is nothing left
// to assign an ID to. The RPC is kept only so stale clients get a precise
// error instead of a routing failure.
func (s *AgentServiceServer) AssignAgentID(context.Context, *connect.Request[agentsv1.AssignAgentIDRequest]) (*connect.Response[agentsv1.AssignAgentIDResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented,
		errors.New("AssignAgentID is retired: every agent carries an immutable agent_id assigned at creation (issue #241)"))
}

// GetMigrationReadiness is retired (issue #241). VerifyAgentIDCutover is the
// post-cutover diagnostic surface.
func (s *AgentServiceServer) GetMigrationReadiness(context.Context, *connect.Request[agentsv1.GetMigrationReadinessRequest]) (*connect.Response[agentsv1.GetMigrationReadinessResponse], error) {
	return nil, connect.NewError(connect.CodeUnimplemented,
		errors.New("GetMigrationReadiness is retired: use VerifyAgentIDCutover (issue #241)"))
}

// MigrateAgentsV2 is retired (issue #241): the V2 migration observation
// window is closed and embedded sub_agents are no longer expandable.
func (s *AgentServiceServer) MigrateAgentsV2(context.Context, *connect.Request[agentsv1.MigrateAgentsV2Request]) (*connect.Response[agentsv1.MigrateAgentsV2Response], error) {
	return nil, connect.NewError(connect.CodeUnimplemented,
		errors.New("MigrateAgentsV2 is retired: use VerifyAgentIDCutover (issue #241)"))
}

// ── Agent lifecycle Saga RPCs (issue #218) ───────────────────────────────────

// agentTypeRequiresPrompt reports whether an agent type requires a non-empty
// prompt (LLM agents; UNSPECIFIED defaults to LLM).
func agentTypeRequiresPrompt(t agentsv1.AgentType) bool {
	return t == agentsv1.AgentType_AGENT_TYPE_LLM || t == agentsv1.AgentType_AGENT_TYPE_UNSPECIFIED
}

// contentValidationError wraps content validation messages as a
// FailedPrecondition Connect error.
func contentValidationError(vErrs []string) error {
	return connect.NewError(connect.CodeFailedPrecondition,
		fmt.Errorf("agent content invalid: %s", strings.Join(vErrs, "; ")))
}

func operationError(err error, op *agentsv1.AgentOperation) *connect.Error {
	cerr := toConnectError(err)
	if op == nil {
		return cerr
	}
	detail, detailErr := connect.NewErrorDetail(op)
	if detailErr == nil {
		cerr.AddDetail(detail)
	}
	return cerr
}

func (s *AgentServiceServer) requireCoordinator() (*agentOperationCoordinator, error) {
	coord := s.coordinator()
	if coord == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("agent lifecycle operations are not available (no repository binding configured)"))
	}
	return coord, nil
}

// UpdateAgentConfiguration is the composite-save command: it coordinates an
// operational config patch (DB) with Agent Content changes (Git) under one
// durable operation, with optimistic concurrency on the agent version.
func (s *AgentServiceServer) UpdateAgentConfiguration(ctx context.Context, req *connect.Request[agentsv1.UpdateAgentConfigurationRequest]) (*connect.Response[agentsv1.UpdateAgentConfigurationResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.requireOwnerOrAdmin(ctx, wsID); err != nil {
		return nil, err
	}
	patch := proto.Clone(req.Msg.GetAgentPatch()).(*agentsv1.Agent)
	if patch.GetAgentId() == "" {
		return nil, connectx.RequiredArgument("agent_patch.agent_id")
	}
	if err := internalagent.ValidateContextGuard(patch); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMemoryConfig(patch); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMCPCodeMode(patch); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateMCPToolSearch(patch); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateResultCardConfig(patch); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := internalagent.ValidateWorkflowAgent(patch); err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := s.validateBoxAgentWrite(ctx, wsID, patch); err != nil {
		return nil, err
	}
	if err := s.validateAgentModelWrite(ctx, wsID, patch); err != nil {
		return nil, err
	}
	coord, err := s.requireCoordinator()
	if err != nil {
		return nil, err
	}
	reqJSON, err := updateOperationRequestJSON(patch, req.Msg.GetContentChanges(), req.Msg.GetExpectedAgentVersion(), req.Msg.GetBaseCommitSha())
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	agent, op, vErrs, found, err := coord.resumeExisting(ctx, wsID, req.Msg.GetOperationId(),
		agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_UPDATE_CONFIGURATION, patch.GetAgentId(), reqJSON,
		req.Msg.GetExpectedAgentVersion(), req.Msg.GetBaseCommitSha())
	if found {
		if err != nil {
			return nil, operationError(err, op)
		}
		return connect.NewResponse(&agentsv1.UpdateAgentConfigurationResponse{
			Agent: agent, Operation: op, ValidationErrors: vErrs,
		}), nil
	}
	prev, err := s.repo.GetAgent(ctx, wsID, patch.GetAgentId())
	if err != nil {
		return nil, operationError(err, op)
	}
	if prev.GetLifecycleStatus() == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("agent is deleted; restore it before updating its configuration"))
	}
	// Fast-fail on a stale version before doing any Git work; the DB patch step
	// re-checks atomically via UpdateAgentCAS.
	if prev.GetVersion() != req.Msg.GetExpectedAgentVersion() {
		return nil, connect.NewError(connect.CodeAborted,
			fmt.Errorf("agent version changed since it was read (have %d, expected %d); re-read and retry",
				prev.GetVersion(), req.Msg.GetExpectedAgentVersion()))
	}
	if len(patch.GetChildAgentIds()) > 0 {
		pool, err := s.repo.ListAgents(ctx, wsID)
		if err != nil {
			return nil, toConnectError(err)
		}
		check := proto.Clone(patch).(*agentsv1.Agent)
		check.Name = prev.GetName()
		check.WorkspaceId = wsID
		if err := internalagent.ValidateAgentRelationships(check, pool); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}

	agent, op, vErrs, err = coord.RunUpdateConfiguration(ctx, wsID, prev, patch,
		req.Msg.GetContentChanges(), req.Msg.GetExpectedAgentVersion(), req.Msg.GetBaseCommitSha(), req.Msg.GetOperationId())
	if err != nil {
		return nil, operationError(err, op)
	}
	return connect.NewResponse(&agentsv1.UpdateAgentConfigurationResponse{
		Agent: agent, Operation: op, ValidationErrors: vErrs,
	}), nil
}

// RestoreAgent reactivates a tombstoned agent from its retained configuration
// and Agent Content.
func (s *AgentServiceServer) RestoreAgent(ctx context.Context, req *connect.Request[agentsv1.RestoreAgentRequest]) (*connect.Response[agentsv1.RestoreAgentResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.requireOwnerOrAdmin(ctx, wsID); err != nil {
		return nil, err
	}
	if req.Msg.GetAgentId() == "" {
		return nil, connectx.RequiredArgument("agent_id")
	}
	coord, err := s.requireCoordinator()
	if err != nil {
		return nil, err
	}
	reqJSON, err := restoreOperationRequestJSON(req.Msg.GetAgentId())
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	agent, op, vErrs, found, err := coord.resumeExisting(ctx, wsID, req.Msg.GetOperationId(),
		agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_RESTORE, req.Msg.GetAgentId(), reqJSON, 0, "")
	if found {
		if err != nil {
			return nil, operationError(err, op)
		}
		return connect.NewResponse(&agentsv1.RestoreAgentResponse{
			Agent: agent, Operation: op, ValidationErrors: vErrs,
		}), nil
	}
	prev, err := s.repo.GetAgent(ctx, wsID, req.Msg.GetAgentId())
	if err != nil {
		return nil, operationError(err, op)
	}
	if prev.GetLifecycleStatus() != agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			errors.New("agent is not deleted; nothing to restore"))
	}
	if err := s.repo.RoomForAgent(ctx, wsID); err != nil { // as in CreateAgent
		return nil, toConnectError(err)
	}
	agent, op, vErrs, err = coord.RunRestore(ctx, wsID, prev, req.Msg.GetOperationId())
	if err != nil {
		return nil, operationError(err, op)
	}
	return connect.NewResponse(&agentsv1.RestoreAgentResponse{
		Agent: agent, Operation: op, ValidationErrors: vErrs,
	}), nil
}

// GetAgentOperation returns a durable lifecycle operation record.
func (s *AgentServiceServer) GetAgentOperation(ctx context.Context, req *connect.Request[agentsv1.GetAgentOperationRequest]) (*connect.Response[agentsv1.GetAgentOperationResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if s.opRepo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("agent operations are not available"))
	}
	op, err := s.opRepo.Get(ctx, wsID, req.Msg.GetOperationId())
	if err != nil {
		if errors.Is(err, agentoprepo.ErrNotFound) {
			return nil, connectx.NotFound("operation not found")
		}
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.GetAgentOperationResponse{Operation: op}), nil
}

// ListAgentOperations lists lifecycle operations in the workspace.
func (s *AgentServiceServer) ListAgentOperations(ctx context.Context, req *connect.Request[agentsv1.ListAgentOperationsRequest]) (*connect.Response[agentsv1.ListAgentOperationsResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if s.opRepo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("agent operations are not available"))
	}
	ops, next, err := s.opRepo.List(ctx, wsID, req.Msg.GetStatus(), req.Msg.GetPageSize(), req.Msg.GetPageToken())
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.ListAgentOperationsResponse{Operations: ops, NextPageToken: next}), nil
}

// RetryAgentOperation resumes a FAILED lifecycle operation.
func (s *AgentServiceServer) RetryAgentOperation(ctx context.Context, req *connect.Request[agentsv1.RetryAgentOperationRequest]) (*connect.Response[agentsv1.RetryAgentOperationResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.requireOwnerOrAdmin(ctx, wsID); err != nil {
		return nil, err
	}
	coord, err := s.requireCoordinator()
	if err != nil {
		return nil, err
	}
	agent, op, vErrs, err := coord.Retry(ctx, wsID, req.Msg.GetOperationId())
	if err != nil {
		return nil, operationError(err, op)
	}
	created := op.GetType() == agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_CREATE && agent != nil
	return connect.NewResponse(&agentsv1.RetryAgentOperationResponse{
		Agent: agent, Operation: op, ValidationErrors: vErrs,
		AgentIdReused: created && s.agentIDReused(ctx, wsID, agent.GetAgentId()),
	}), nil
}

// requireOwnerOrAdmin checks that the caller is a global admin or holds
// the "owner" or "admin" role in the workspace.
func (s *AgentServiceServer) requireOwnerOrAdmin(ctx context.Context, workspaceID string) error {
	if auth.IsAdmin(ctx) {
		return nil
	}
	if s.wsRepo == nil {
		return connect.NewError(connect.CodeFailedPrecondition,
			errors.New("workspace store not available"))
	}
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	member, err := s.wsRepo.GetMember(ctx, workspaceID, user.GetId())
	if err != nil {
		if errors.Is(err, workspacerepo.ErrNotFound) {
			return connect.NewError(connect.CodePermissionDenied, errors.New("insufficient workspace role"))
		}
		return connectx.InternalWith(err)
	}
	role := member.GetRole()
	if role == "owner" || role == "admin" {
		return nil
	}
	return connect.NewError(connect.CodePermissionDenied, errors.New("insufficient workspace role"))
}

func (s *AgentServiceServer) reloadRuntime(ctx context.Context) error {
	if s.runtime == nil {
		return nil
	}
	if err := s.runtime.ReloadRunner(ctx); err != nil {
		return toConnectError(err)
	}
	return nil
}
