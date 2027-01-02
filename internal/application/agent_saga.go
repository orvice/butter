package application

import (
	"context"
	"errors"
	"fmt"
	"time"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// agentOperationCoordinator deletes and restores agents (issue #218). Each is a
// durable operation that writes the database and reloads the runner, and persists
// its steps, so that a failure is visible and a retry resumes it idempotently.
type agentOperationCoordinator struct {
	agents                 configrepo.AgentRepository
	ops                    agentoprepo.Repository
	reload                 func(ctx context.Context) error
	now                    func() time.Time
	leaseDuration          time.Duration
	leaseHeartbeatInterval time.Duration
}

const agentOperationLeaseDuration = 15 * time.Minute

func newAgentOperationCoordinator(agents configrepo.AgentRepository, ops agentoprepo.Repository, reload func(context.Context) error) *agentOperationCoordinator {
	return &agentOperationCoordinator{
		agents:                 agents,
		ops:                    ops,
		reload:                 reload,
		now:                    time.Now,
		leaseDuration:          agentOperationLeaseDuration,
		leaseHeartbeatInterval: agentOperationLeaseDuration / 3,
	}
}

func (c *agentOperationCoordinator) nowTS() *timestamppb.Timestamp {
	return timestamppb.New(c.now())
}

// ── step plumbing ───────────────────────────────────────────────────────────

type sagaStep struct {
	kind agentsv1.AgentOperationStepKind
	fn   func(ctx context.Context) error
}

// execute runs the ordered steps, persisting operation state across each
// transition. Steps already recorded SUCCEEDED are skipped (idempotent
// resume). The persist context is detached from the caller so a client
// disconnect cannot corrupt the durable record.
func (c *agentOperationCoordinator) execute(ctx context.Context, op *agentsv1.AgentOperation, steps []sagaStep) error {
	pctx := context.WithoutCancel(ctx)
	logger := log.FromContext(ctx)
	ws := op.GetWorkspaceId()
	claimedAt := c.now()
	leaseToken := uuid.NewString()
	claimed, err := c.ops.Claim(pctx, ws, op.GetId(), leaseToken, claimedAt, claimedAt.Add(c.leaseDuration))
	if errors.Is(err, agentoprepo.ErrInProgress) || errors.Is(err, agentoprepo.ErrCompleted) {
		if claimed == nil {
			claimed, err = c.ops.Get(pctx, ws, op.GetId())
			if err != nil {
				return connectx.InternalWith(err)
			}
		}
		replaceOperation(op, claimed)
		return nil
	}
	if err != nil {
		return connectx.InternalWith(fmt.Errorf("claim operation: %w", err))
	}
	replaceOperation(op, claimed)
	stepCtx, stopHeartbeat, heartbeatErr := c.startLeaseHeartbeat(ctx, pctx, ws, op.GetId(), leaseToken)
	defer stopHeartbeat()
	save := func() error {
		if err := c.ops.SaveClaimed(pctx, ws, leaseToken, op); err != nil {
			if errors.Is(err, agentoprepo.ErrLeaseLost) {
				if latest, getErr := c.ops.Get(pctx, ws, op.GetId()); getErr == nil {
					replaceOperation(op, latest)
				}
				return connect.NewError(connect.CodeAborted,
					fmt.Errorf("%w: reload the operation", agentoprepo.ErrLeaseLost))
			}
			return err
		}
		return nil
	}

	for _, st := range steps {
		if err := heartbeatErr(); err != nil {
			return err
		}
		rec := findOrAddStep(op, st.kind)
		if rec.GetStatus() == agentsv1.AgentOperationStepStatus_AGENT_OPERATION_STEP_STATUS_SUCCEEDED {
			continue
		}
		rec.Status = agentsv1.AgentOperationStepStatus_AGENT_OPERATION_STEP_STATUS_PENDING
		rec.AttemptCount++
		rec.StartedAt = c.nowTS()
		rec.Error = ""
		op.UpdatedAt = c.nowTS()
		if err := save(); err != nil {
			return connectx.InternalWith(fmt.Errorf("persist step start: %w", err))
		}

		err := st.fn(stepCtx)
		if leaseErr := heartbeatErr(); leaseErr != nil {
			return leaseErr
		}
		rec.FinishedAt = c.nowTS()
		if err != nil {
			rec.Status = agentsv1.AgentOperationStepStatus_AGENT_OPERATION_STEP_STATUS_FAILED
			rec.Error = err.Error()
			op.Status = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_FAILED
			op.Error = fmt.Sprintf("%s: %s", st.kind.String(), err.Error())
			op.UpdatedAt = c.nowTS()
			if sErr := save(); sErr != nil {
				logger.Error("failed to persist step failure", "operation_id", op.GetId(), "step", st.kind.String(), "err", sErr)
				return connectx.InternalWith(fmt.Errorf("step %s failed: %v; persist failure: %w", st.kind.String(), err, sErr))
			}
			logger.Error("agent lifecycle step failed", "operation_id", op.GetId(), "step", st.kind.String(), "err", err)
			return err
		}
		rec.Status = agentsv1.AgentOperationStepStatus_AGENT_OPERATION_STEP_STATUS_SUCCEEDED
		op.UpdatedAt = c.nowTS()
		if sErr := save(); sErr != nil {
			logger.Error("failed to persist step success", "operation_id", op.GetId(), "step", st.kind.String(), "err", sErr)
			return connectx.InternalWith(fmt.Errorf("persist step success: %w", sErr))
		}
	}

	op.Status = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED
	op.Error = ""
	op.UpdatedAt = c.nowTS()
	if err := save(); err != nil {
		return connectx.InternalWith(fmt.Errorf("persist operation: %w", err))
	}
	return nil
}

func (c *agentOperationCoordinator) startLeaseHeartbeat(ctx, persistCtx context.Context, workspaceID, operationID, leaseToken string) (context.Context, context.CancelFunc, func() error) {
	stepCtx, cancelStep := context.WithCancel(ctx)
	heartbeatCtx, cancelHeartbeat := context.WithCancel(persistCtx)
	errCh := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(c.leaseHeartbeatInterval)
		defer ticker.Stop()
		for {
			select {
			case <-heartbeatCtx.Done():
				return
			case <-ticker.C:
				expiresAt := c.now().Add(c.leaseDuration)
				if err := c.ops.RenewLease(heartbeatCtx, workspaceID, operationID, leaseToken, expiresAt); err != nil {
					err = connect.NewError(connect.CodeAborted, fmt.Errorf("renew operation lease: %w", err))
					errCh <- err
					cancelStep()
					return
				}
			}
		}
	}()
	var leaseErr error
	readErr := func() error {
		if leaseErr != nil {
			return leaseErr
		}
		select {
		case leaseErr = <-errCh:
		default:
		}
		return leaseErr
	}
	stop := func() {
		cancelHeartbeat()
		cancelStep()
		<-done
	}
	return stepCtx, stop, readErr
}

func replaceOperation(dst, src *agentsv1.AgentOperation) {
	proto.Reset(dst)
	proto.Merge(dst, src)
}

func findOrAddStep(op *agentsv1.AgentOperation, kind agentsv1.AgentOperationStepKind) *agentsv1.AgentOperationStep {
	for _, s := range op.GetSteps() {
		if s.GetKind() == kind {
			return s
		}
	}
	s := &agentsv1.AgentOperationStep{Kind: kind, Status: agentsv1.AgentOperationStepStatus_AGENT_OPERATION_STEP_STATUS_PENDING}
	op.Steps = append(op.Steps, s)
	return s
}

// getOrCreate loads an existing operation by ID (idempotent resume) or creates
// a new PENDING one. An empty opID always creates a fresh operation.
func (c *agentOperationCoordinator) getOrCreate(ctx context.Context, ws, opID string, typ agentsv1.AgentOperationType, agent *agentsv1.Agent, requestJSON string) (*agentsv1.AgentOperation, error) {
	if opID != "" {
		existing, err := c.ops.Get(ctx, ws, opID)
		if err == nil {
			if err := validateOperationIdentity(existing, typ, agent.GetAgentId(), requestJSON); err != nil {
				return nil, err
			}
			return existing, nil
		}
		if !errors.Is(err, agentoprepo.ErrNotFound) {
			return nil, connectx.InternalWith(err)
		}
	} else {
		opID = uuid.NewString()
	}
	op := &agentsv1.AgentOperation{
		Id:          opID,
		WorkspaceId: ws,
		AgentId:     agent.GetAgentId(),
		AgentName:   agent.GetName(),
		Type:        typ,
		Status:      agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_PENDING,
		RequestJson: requestJSON,
		CreatedAt:   c.nowTS(),
		UpdatedAt:   c.nowTS(),
	}
	if err := c.ops.Create(context.WithoutCancel(ctx), ws, op); err != nil {
		if !errors.Is(err, agentoprepo.ErrAlreadyExists) {
			return nil, connectx.InternalWith(err)
		}
		existing, getErr := c.ops.Get(ctx, ws, opID)
		if getErr != nil {
			return nil, connectx.InternalWith(getErr)
		}
		if identityErr := validateOperationIdentity(existing, typ, agent.GetAgentId(), requestJSON); identityErr != nil {
			return nil, identityErr
		}
		return existing, nil
	}
	return op, nil
}

func validateOperationIdentity(op *agentsv1.AgentOperation, typ agentsv1.AgentOperationType, agentID, requestJSON string) error {
	if op.GetType() != typ || op.GetAgentId() != agentID || op.GetRequestJson() != requestJSON {
		return connect.NewError(connect.CodeInvalidArgument,
			fmt.Errorf("operation %q is already bound to a different request", op.GetId()))
	}
	return nil
}

func (c *agentOperationCoordinator) resumeExisting(ctx context.Context, ws, opID string, typ agentsv1.AgentOperationType, agentID, requestJSON string) (*agentsv1.Agent, *agentsv1.AgentOperation, bool, error) {
	if opID == "" {
		return nil, nil, false, nil
	}
	op, err := c.ops.Get(ctx, ws, opID)
	if errors.Is(err, agentoprepo.ErrNotFound) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, connectx.InternalWith(err)
	}
	if err := validateOperationIdentity(op, typ, agentID, requestJSON); err != nil {
		return nil, op, true, err
	}
	if op.GetStatus() == agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING ||
		op.GetStatus() == agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED {
		agent, _ := c.agents.GetAgent(ctx, ws, op.GetAgentId())
		return agent, op, true, nil
	}
	agent, op, err := c.Retry(ctx, ws, opID)
	return agent, op, true, err
}

// setLifecycle flips an agent's lifecycle_status via the mutateWithRuntime seam
// (#183): write then reload, rolling the write back if the reload fails. It is
// idempotent (a no-op when the agent is already at target). The agent is
// located by its immutable agent_id.
func (c *agentOperationCoordinator) setLifecycle(ctx context.Context, ws, agentID string, target agentsv1.AgentLifecycleStatus) error {
	for attempt := 0; attempt < 5; attempt++ {
		prev, err := c.agents.GetAgent(ctx, ws, agentID)
		if err != nil {
			return err
		}
		if prev.GetLifecycleStatus() == target {
			return nil
		}
		updated := proto.Clone(prev).(*agentsv1.Agent)
		updated.LifecycleStatus = target
		updated.UpdatedAt = c.nowTS()
		if target == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED {
			updated.DeletedAt = c.nowTS()
		} else {
			updated.DeletedAt = nil
		}
		// However a deleted agent comes back, it counts again: when it is restored,
		// and when that is retried.
		update := c.agents.UpdateAgentCAS
		if configrepo.IsDeleted(prev) {
			update = c.agents.RestoreAgentCAS
		}
		stored, err := update(ctx, ws, updated, prev.GetVersion())
		if errors.Is(err, configrepo.ErrVersionConflict) {
			continue
		}
		if err != nil {
			return err
		}
		if err := c.reload(ctx); err != nil {
			if _, rollbackErr := c.agents.UpdateAgentCAS(ctx, ws, prev, stored.GetVersion()); rollbackErr != nil {
				return connectx.InternalWith(fmt.Errorf("reload runtime: %w; lifecycle rollback failed: %v", err, rollbackErr))
			}
			if rollbackReloadErr := c.reload(ctx); rollbackReloadErr != nil {
				return connectx.InternalWith(fmt.Errorf("reload runtime: %w; rollback reload failed: %v", err, rollbackReloadErr))
			}
			return err
		}
		return nil
	}
	return connect.NewError(connect.CodeAborted,
		errors.New("agent version kept changing while updating lifecycle; retry the operation"))
}

// ── Delete (tombstone) ─────────────────────────────────────────────────────────

// RunDelete tombstones an agent: a single step flips lifecycle to DELETED and
// reloads the runner. The Agent ID stays reserved.
func (c *agentOperationCoordinator) RunDelete(ctx context.Context, ws string, agent *agentsv1.Agent, opID string) (*agentsv1.AgentOperation, error) {
	reqJSON, err := deleteOperationRequestJSON(agent)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	op, err := c.getOrCreate(ctx, ws, opID, agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_DELETE, agent, reqJSON)
	if err != nil {
		return nil, err
	}
	return op, c.execute(ctx, op, c.deleteSteps(ws, agent.GetAgentId()))
}

func (c *agentOperationCoordinator) deleteSteps(ws, agentID string) []sagaStep {
	return []sagaStep{
		{
			kind: agentsv1.AgentOperationStepKind_AGENT_OPERATION_STEP_KIND_TOMBSTONE,
			fn: func(ctx context.Context) error {
				agent, err := c.agents.GetAgent(ctx, ws, agentID)
				if err != nil {
					return err
				}
				if configrepo.IsDeleted(agent) {
					return nil // by another operation, or by this one before it was cut short
				}
				if err := c.setLifecycle(ctx, ws, agentID, agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETING); err != nil {
					return err
				}
				if err := c.setLifecycle(ctx, ws, agentID, agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED); err != nil {
					return err
				}
				purgeDeletedAgents(ctx, c.agents, ws)
				return nil
			},
		},
	}
}

// purgeDeletedAgents makes room for the agent that was just deleted. That agent is
// deleted whatever comes of it, and a later deletion, or the janitor, goes on.
func purgeDeletedAgents(ctx context.Context, agents configrepo.AgentRepository, workspaceID string) {
	purged, err := agents.PurgeDeletedAgents(context.WithoutCancel(ctx), workspaceID)
	if err != nil {
		log.FromContext(ctx).Warn("deleted agents could not be purged", "workspace_id", workspaceID, "err", err)
	} else if len(purged) > 0 {
		log.FromContext(ctx).Info("purged deleted agents", "workspace_id", workspaceID, "agent_ids", purged)
	}
}

// ── Restore ────────────────────────────────────────────────────────────────────

// RunRestore reactivates a tombstoned agent: lifecycle DELETED→ACTIVE.
func (c *agentOperationCoordinator) RunRestore(ctx context.Context, ws string, agent *agentsv1.Agent, opID string) (*agentsv1.Agent, *agentsv1.AgentOperation, error) {
	reqJSON, err := restoreOperationRequestJSON(agent.GetAgentId())
	if err != nil {
		return nil, nil, connectx.InternalWith(err)
	}
	op, err := c.getOrCreate(ctx, ws, opID, agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_RESTORE, agent, reqJSON)
	if err != nil {
		return nil, nil, err
	}
	if err := c.execute(ctx, op, c.restoreSteps(ws, agent.GetAgentId())); err != nil {
		return nil, op, err
	}
	final, _ := c.agents.GetAgent(ctx, ws, agent.GetAgentId())
	return final, op, nil
}

func (c *agentOperationCoordinator) restoreSteps(ws, agentID string) []sagaStep {
	return []sagaStep{
		{
			kind: agentsv1.AgentOperationStepKind_AGENT_OPERATION_STEP_KIND_RESTORE_DB,
			fn: func(ctx context.Context) error {
				return c.setLifecycle(ctx, ws, agentID, agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_ACTIVE)
			},
		},
	}
}

// ── Retry ──────────────────────────────────────────────────────────────────────

// Retry resumes a FAILED operation from its first unfinished step. Steps already
// SUCCEEDED are skipped.
func (c *agentOperationCoordinator) Retry(ctx context.Context, ws, opID string) (*agentsv1.Agent, *agentsv1.AgentOperation, error) {
	op, err := c.ops.Get(ctx, ws, opID)
	if err != nil {
		if errors.Is(err, agentoprepo.ErrNotFound) {
			return nil, nil, connectx.NotFound("operation not found")
		}
		return nil, nil, connectx.InternalWith(err)
	}
	if op.GetStatus() != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED {
		var steps []sagaStep
		switch op.GetType() {
		case agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_DELETE:
			steps = c.deleteSteps(ws, op.GetAgentId())
		case agentsv1.AgentOperationType_AGENT_OPERATION_TYPE_RESTORE:
			steps = c.restoreSteps(ws, op.GetAgentId())
		default:
			return nil, op, connectx.InvalidArgument("operation", "is not retryable")
		}
		if err := c.execute(ctx, op, steps); err != nil {
			return nil, op, err
		}
	}
	agent, _ := c.agents.GetAgent(ctx, ws, op.GetAgentId())
	return agent, op, nil
}

func marshalJSON(m proto.Message) (string, error) {
	b, err := protojson.Marshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func deleteOperationRequestJSON(agent *agentsv1.Agent) (string, error) {
	return marshalJSON(&agentsv1.DeleteAgentRequest{Name: agent.GetName(), AgentId: agent.GetAgentId()})
}

func restoreOperationRequestJSON(agentID string) (string, error) {
	return marshalJSON(&agentsv1.RestoreAgentRequest{AgentId: agentID})
}
