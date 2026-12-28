// Package postgres implements agentop.Repository backed by PostgreSQL.
//
// Claiming is a conditional update, never a read-then-write: two Pods
// retrying one operation must converge on one executor, and a lease
// comparison made in Go would let both win. The update's predicate is the
// whole decision — a status a claim may take over and a lease that already
// lapsed — so a stale executor's write matches nothing. When it matches
// nothing, one read explains why (missing, finished, or still leased).
package postgres

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entop "go.orx.me/apps/butter/internal/ent/agentoperation"
	"go.orx.me/apps/butter/internal/ent/predicate"
	pg "go.orx.me/apps/butter/internal/postgres"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	statusRunning   = "AGENT_OPERATION_STATUS_RUNNING"
	statusSucceeded = "AGENT_OPERATION_STATUS_SUCCEEDED"
)

// Store implements agentop.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ agentoprepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func toProto(row *ent.AgentOperation) (*agentsv1.AgentOperation, error) {
	op := &agentsv1.AgentOperation{}
	if err := pg.DecodeSpec(row.Spec, op); err != nil {
		return nil, fmt.Errorf("unmarshal agent operation: %w", err)
	}
	op.Id = row.OperationID
	op.WorkspaceId = row.WorkspaceID
	return op, nil
}

// Create inserts a new operation. A duplicate workspace-scoped ID is
// ErrAlreadyExists, decided by the unique index rather than a prior read.
func (s *Store) Create(ctx context.Context, workspaceID string, op *agentsv1.AgentOperation) error {
	if op.GetWorkspaceId() != workspaceID {
		return fmt.Errorf("workspace mismatch: operation belongs to %q, create requested for %q", op.GetWorkspaceId(), workspaceID)
	}
	spec, err := pg.EncodeSpec(op)
	if err != nil {
		return fmt.Errorf("marshal agent operation: %w", err)
	}
	created := time.Now().UTC()
	if ts := op.GetCreatedAt(); ts != nil {
		created = ts.AsTime()
	}
	err = s.client.AgentOperation.Create().
		SetWorkspaceID(workspaceID).
		SetOperationID(op.GetId()).
		SetAgentID(op.GetAgentId()).
		SetType(op.GetType().String()).
		SetStatus(op.GetStatus().String()).
		SetCreatedAt(created).
		SetRevision(1).
		SetSpec(spec).
		Exec(ctx)
	if _, ok := pg.UniqueViolation(err); ok {
		return agentoprepo.ErrAlreadyExists
	}
	if err != nil {
		return fmt.Errorf("create agent operation: %w", err)
	}
	return nil
}

// Claim moves a PENDING/FAILED (or expired RUNNING) operation to RUNNING and
// hands the caller its lease in one statement, then reads the row back so the
// caller gets the state it just wrote.
func (s *Store) Claim(ctx context.Context, workspaceID, id, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.AgentOperation, error) {
	for attempt := 0; attempt < 5; attempt++ {
		row, err := s.client.AgentOperation.Query().
			Where(entop.WorkspaceID(workspaceID), entop.OperationID(id)).
			Only(ctx)
		if ent.IsNotFound(err) {
			return nil, agentoprepo.ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("read agent operation for claim: %w", err)
		}
		switch row.Status {
		case statusSucceeded:
			op, err := toProto(row)
			if err != nil {
				return nil, err
			}
			return op, agentoprepo.ErrCompleted
		case statusRunning:
			if live(row, claimedAt, leaseExpiresAt.Sub(claimedAt)) {
				op, err := toProto(row)
				if err != nil {
					return nil, err
				}
				return op, agentoprepo.ErrInProgress
			}
		}
		op, err := toProto(row)
		if err != nil {
			return nil, err
		}
		op.AttemptCount++
		op.Status = agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_RUNNING
		op.Error = ""
		op.UpdatedAt = timestamppb.New(claimedAt)
		spec, err := pg.EncodeSpec(op)
		if err != nil {
			return nil, fmt.Errorf("marshal agent operation: %w", err)
		}
		// The revision is the fence: every write bumps it, so of two racers
		// only the one that saw the same revision can match. A RUNNING row is
		// taken over only when its lease lapsed — and a RUNNING row with no
		// lease at all is one an older version left behind, so the update
		// refuses it outright rather than relying on the read above.
		n, err := s.client.AgentOperation.Update().
			Where(
				entop.ID(row.ID),
				entop.Revision(row.Revision),
				entop.StatusNEQ(statusSucceeded),
				entop.Or(
					entop.StatusNEQ(statusRunning),
					entop.And(entop.LeaseExpiresAtNotNil(), entop.LeaseExpiresAtLTE(claimedAt)),
				),
			).
			SetStatus(statusRunning).
			SetLeaseToken(leaseToken).
			SetLeaseExpiresAt(leaseExpiresAt).
			AddRevision(1).
			SetSpec(spec).
			Save(ctx)
		if err != nil {
			return nil, fmt.Errorf("claim agent operation: %w", err)
		}
		if n == 1 {
			return op, nil
		}
	}
	return nil, agentoprepo.ErrInProgress
}

// live reports whether a RUNNING row's lease still holds at claimedAt. A
// RUNNING row with no lease is one an older version left behind; its age
// stands in for the lease it never recorded.
func live(row *ent.AgentOperation, claimedAt time.Time, leaseLength time.Duration) bool {
	if row.LeaseExpiresAt != nil {
		return row.LeaseExpiresAt.After(claimedAt)
	}
	op := &agentsv1.AgentOperation{}
	if err := pg.DecodeSpec(row.Spec, op); err != nil {
		return false
	}
	if ts := op.GetUpdatedAt(); ts != nil && leaseLength > 0 {
		return ts.AsTime().Add(leaseLength).After(claimedAt)
	}
	return false
}

// RenewLease extends a live lease. Only its own holder matches, so an
// executor whose lease was replaced learns it lost the operation.
func (s *Store) RenewLease(ctx context.Context, workspaceID, id, leaseToken string, leaseExpiresAt time.Time) error {
	n, err := s.client.AgentOperation.Update().
		Where(
			entop.WorkspaceID(workspaceID),
			entop.OperationID(id),
			entop.LeaseToken(leaseToken),
			entop.Status(statusRunning),
		).
		SetLeaseExpiresAt(leaseExpiresAt).
		AddRevision(1).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("renew agent operation lease: %w", err)
	}
	if n == 0 {
		return agentoprepo.ErrLeaseLost
	}
	return nil
}

// SaveClaimed persists progress only while leaseToken still owns the
// operation, so a replaced executor cannot overwrite its successor's progress.
func (s *Store) SaveClaimed(ctx context.Context, workspaceID, leaseToken string, op *agentsv1.AgentOperation) error {
	if op.GetWorkspaceId() != workspaceID {
		return fmt.Errorf("workspace mismatch: operation belongs to %q, save requested for %q", op.GetWorkspaceId(), workspaceID)
	}
	spec, err := pg.EncodeSpec(op)
	if err != nil {
		return fmt.Errorf("marshal agent operation: %w", err)
	}
	n, err := s.client.AgentOperation.Update().
		Where(
			entop.WorkspaceID(workspaceID),
			entop.OperationID(op.GetId()),
			entop.LeaseToken(leaseToken),
		).
		SetAgentID(op.GetAgentId()).
		SetType(op.GetType().String()).
		SetStatus(op.GetStatus().String()).
		AddRevision(1).
		SetSpec(spec).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("save claimed agent operation: %w", err)
	}
	if n == 0 {
		return agentoprepo.ErrLeaseLost
	}
	return nil
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.AgentOperation, error) {
	row, err := s.client.AgentOperation.Query().
		Where(entop.WorkspaceID(workspaceID), entop.OperationID(id)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, agentoprepo.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get agent operation: %w", err)
	}
	return toProto(row)
}

// List returns the workspace's operations newest first, with the shared
// offset-token pagination.
func (s *Store) List(ctx context.Context, workspaceID string, status agentsv1.AgentOperationStatus, pageSize int32, pageToken string) ([]*agentsv1.AgentOperation, string, error) {
	where := []predicate.AgentOperation{entop.WorkspaceID(workspaceID)}
	if status != agentsv1.AgentOperationStatus_AGENT_OPERATION_STATUS_UNSPECIFIED {
		where = append(where, entop.Status(status.String()))
	}
	size := agentoprepo.ClampPageSize(pageSize)
	offset := agentoprepo.DecodePageToken(pageToken)
	rows, err := s.client.AgentOperation.Query().
		Where(where...).
		Order(entop.ByCreatedAt(sql.OrderDesc()), entop.ByOperationID(sql.OrderDesc())).
		Offset(offset).
		Limit(int(size) + 1).
		All(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("list agent operations: %w", err)
	}
	out := make([]*agentsv1.AgentOperation, 0, len(rows))
	for _, row := range rows {
		op, err := toProto(row)
		if err != nil {
			return nil, "", err
		}
		out = append(out, op)
	}
	next := ""
	if len(out) > int(size) {
		out = out[:size]
		next = agentoprepo.EncodePageToken(offset + len(out))
	}
	return out, next, nil
}
