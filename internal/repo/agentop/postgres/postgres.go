// Package postgres implements agentop.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entop "go.orx.me/apps/butter/internal/ent/agentoperation"
	"go.orx.me/apps/butter/internal/postgres"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements agentop.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ agentoprepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

func decode(row *ent.AgentOperation) (*agentsv1.AgentOperation, error) {
	op := &agentsv1.AgentOperation{}
	if err := postgres.DecodeSpec(row.Spec, op); err != nil {
		return nil, fmt.Errorf("unmarshal agent operation %q: %w", row.OperationID, err)
	}
	return op, nil
}

func encode(op *agentsv1.AgentOperation) ([]byte, error) {
	spec, err := postgres.EncodeSpec(op)
	if err != nil {
		return nil, fmt.Errorf("marshal agent operation %q: %w", op.GetId(), err)
	}
	return spec, nil
}

func (s *Store) Create(ctx context.Context, workspaceID string, op *agentsv1.AgentOperation) error {
	if op.GetWorkspaceId() != workspaceID {
		return fmt.Errorf("workspace mismatch: operation belongs to %q, create requested for %q", op.GetWorkspaceId(), workspaceID)
	}
	spec, err := encode(op)
	if err != nil {
		return err
	}
	err = s.client.AgentOperation.Create().
		SetWorkspaceID(workspaceID).SetOperationID(op.GetId()).SetAgentID(op.GetAgentId()).SetStatus(int32(op.GetStatus())).
		SetCreatedAt(op.GetCreatedAt().AsTime()).SetSpec(spec).
		Exec(ctx)
	if _, dup := postgres.UniqueViolation(err); dup {
		return agentoprepo.ErrAlreadyExists
	}
	if err != nil {
		return fmt.Errorf("create agent operation: %w", err)
	}
	return nil
}

func (s *Store) DeleteForAgent(ctx context.Context, workspaceID, agentID string) error {
	if _, err := s.client.AgentOperation.Delete().Where(entop.WorkspaceID(workspaceID), entop.AgentID(agentID)).Exec(ctx); err != nil {
		return fmt.Errorf("delete the operations of agent %q: %w", agentID, err)
	}
	return nil
}

func (s *Store) Claim(ctx context.Context, workspaceID, id, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.AgentOperation, error) {
	var op *agentsv1.AgentOperation
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		row, err := tx.AgentOperation.Query().Where(entop.WorkspaceID(workspaceID), entop.OperationID(id)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return agentoprepo.ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get agent operation for claim: %w", err)
		}
		if op, err = decode(row); err != nil {
			return err
		}
		switch op.GetStatus() {
		case agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_SUCCEEDED:
			return agentoprepo.ErrCompleted
		case agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING:
			var activeUntil time.Time
			if row.LeaseExpiresAt != nil {
				activeUntil = *row.LeaseExpiresAt
			} else if op.GetUpdatedAt() != nil {
				activeUntil = op.GetUpdatedAt().AsTime().Add(leaseExpiresAt.Sub(claimedAt))
			}
			if activeUntil.After(claimedAt) {
				return agentoprepo.ErrInProgress
			}
		}
		op.AttemptCount++
		op.Status = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING
		op.Error = ""
		op.UpdatedAt = timestamppb.New(claimedAt)
		spec, err := encode(op)
		if err != nil {
			return err
		}
		if err := row.Update().SetStatus(int32(op.GetStatus())).SetSpec(spec).SetLeaseToken(leaseToken).SetLeaseExpiresAt(leaseExpiresAt).Exec(ctx); err != nil {
			return fmt.Errorf("claim agent operation: %w", err)
		}
		return nil
	})
	return op, err
}

// held updates the operation if the token holds its lease. An operation without
// a lease has an empty token, which holds nothing.
func (s *Store) held(ctx context.Context, workspaceID, id, leaseToken string, change func(*ent.AgentOperationUpdate)) error {
	update := s.client.AgentOperation.Update().
		Where(entop.WorkspaceID(workspaceID), entop.OperationID(id), entop.LeaseToken(leaseToken), entop.LeaseTokenNEQ(""))
	change(update)
	n, err := update.Save(ctx)
	if err != nil {
		return fmt.Errorf("update claimed agent operation: %w", err)
	}
	if n == 0 {
		return agentoprepo.ErrLeaseLost
	}
	return nil
}

func (s *Store) RenewLease(ctx context.Context, workspaceID, id, leaseToken string, leaseExpiresAt time.Time) error {
	return s.held(ctx, workspaceID, id, leaseToken, func(u *ent.AgentOperationUpdate) { u.SetLeaseExpiresAt(leaseExpiresAt) })
}

func (s *Store) SaveClaimed(ctx context.Context, workspaceID, leaseToken string, op *agentsv1.AgentOperation) error {
	if op.GetWorkspaceId() != workspaceID {
		return fmt.Errorf("workspace mismatch: operation belongs to %q, save requested for %q", op.GetWorkspaceId(), workspaceID)
	}
	spec, err := encode(op)
	if err != nil {
		return err
	}
	return s.held(ctx, workspaceID, op.GetId(), leaseToken, func(u *ent.AgentOperationUpdate) {
		u.SetStatus(int32(op.GetStatus())).SetCreatedAt(op.GetCreatedAt().AsTime()).SetSpec(spec)
	})
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.AgentOperation, error) {
	row, err := s.client.AgentOperation.Query().Where(entop.WorkspaceID(workspaceID), entop.OperationID(id)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, agentoprepo.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get agent operation: %w", err)
	}
	return decode(row)
}

func (s *Store) List(ctx context.Context, workspaceID string, status agentsv1.AgentOperationStatus, pageSize int32, pageToken string) ([]*agentsv1.AgentOperation, string, error) {
	size := int(agentoprepo.ClampPageSize(pageSize))
	offset := agentoprepo.DecodePageToken(pageToken)
	query := s.client.AgentOperation.Query().
		Where(entop.WorkspaceID(workspaceID)).
		Order(entop.ByCreatedAt(sql.OrderDesc()), entop.ByOperationID(sql.OrderDesc())).
		Offset(offset).Limit(size + 1)
	if status != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED {
		query.Where(entop.Status(int32(status)))
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("list agent operations: %w", err)
	}
	next := ""
	if len(rows) > size {
		rows = rows[:size]
		next = agentoprepo.EncodePageToken(offset + size)
	}
	out := make([]*agentsv1.AgentOperation, 0, len(rows))
	for _, row := range rows {
		op, err := decode(row)
		if err != nil {
			return nil, "", err
		}
		out = append(out, op)
	}
	return out, next, nil
}
