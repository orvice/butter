// Package postgres implements linearprocessing.Repository backed by
// PostgreSQL.
//
// A unique (app_id, delivery_id) index is what makes redelivery safe: two
// workers claiming the same Linear redelivery converge on one record instead
// of each running the Agent. Claims and updates are conditional updates fenced
// on the lease token, so a stale owner cannot overwrite a new recovery run.
// Records carry their retention deadline; reads filter it and the janitor
// deletes what passed.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/ent/predicate"
	entrecord "go.orx.me/apps/butter/internal/ent/linearprocessingrecord"
	pg "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/linearprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements linearprocessing.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ linearprocessing.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

// CleanupTasks are the janitor's work on processing records: those whose
// retention passed are deleted.
func CleanupTasks() []pg.CleanupTask {
	return []pg.CleanupTask{pg.DeleteWhere("expired linear processing records",
		"linear_processing_records", "expires_at <= now()")}
}

// unexpired hides records the janitor has not deleted yet.
func unexpired() predicate.LinearProcessingRecord {
	return entrecord.ExpiresAtGT(time.Now())
}

func decode(row *ent.LinearProcessingRecord) (*agentsv1.LinearProcessingRecord, error) {
	record := &agentsv1.LinearProcessingRecord{}
	if err := pg.DecodeSpec(row.Spec, record); err != nil {
		return nil, fmt.Errorf("unmarshal linear processing record %q: %w", row.ID, err)
	}
	record.Id = row.ID
	return record, nil
}

func cloneRecord(record *agentsv1.LinearProcessingRecord) *agentsv1.LinearProcessingRecord {
	return proto.Clone(record).(*agentsv1.LinearProcessingRecord)
}

func leaseHeld(row *ent.LinearProcessingRecord, now time.Time) bool {
	return row.LeaseToken != "" && row.LeaseExpiresAt != nil && row.LeaseExpiresAt.After(now)
}

// errDuplicate marks an insert that lost to another worker.
var errDuplicate = errors.New("duplicate linear processing record")

// Claim creates or re-claims the record of one accepted delivery, keyed by
// (app ID, delivery ID), and derives the only safe action for its persisted
// state.
func (s *Store) Claim(ctx context.Context, record *agentsv1.LinearProcessingRecord, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.LinearProcessingRecord, linearprocessing.ClaimAction, error) {
	for attempt := 0; attempt < 5; attempt++ {
		row, err := s.client.LinearProcessingRecord.Query().
			Where(entrecord.AppID(record.GetAppId()), entrecord.DeliveryID(record.GetDeliveryId())).
			Only(ctx)
		switch {
		case err == nil:
			if leaseHeld(row, claimedAt) {
				stored, _ := decode(row)
				return stored, linearprocessing.ClaimAcknowledge, linearprocessing.ErrInProgress
			}
			stored, err := decode(row)
			if err != nil {
				return nil, linearprocessing.ClaimAcknowledge, err
			}
			action := linearprocessing.RecoveryAction(stored)
			linearprocessing.MarkInterruptedUncertain(stored)
			if action != linearprocessing.ClaimAcknowledge {
				stored.Attempts++
			}
			stored.UpdatedAt = timestamppb.New(claimedAt)
			spec, err := pg.EncodeSpec(stored)
			if err != nil {
				return nil, linearprocessing.ClaimAcknowledge, err
			}
			update := s.client.LinearProcessingRecord.Update().
				Where(
					entrecord.ID(row.ID),
					entrecord.LeaseToken(row.LeaseToken),
					entrecord.Or(entrecord.LeaseExpiresAtIsNil(), entrecord.LeaseExpiresAtLTE(claimedAt)),
					entrecord.ExpiresAt(row.ExpiresAt),
				).
				SetStatus(int32(stored.GetStatus())).
				SetSpec(spec)
			if action != linearprocessing.ClaimAcknowledge {
				update.SetLeaseToken(leaseToken).SetLeaseExpiresAt(leaseExpiresAt)
			} else {
				update.SetLeaseToken("").ClearLeaseExpiresAt()
			}
			n, err := update.Save(ctx)
			if err != nil {
				return nil, linearprocessing.ClaimAcknowledge, fmt.Errorf("claim linear processing record: %w", err)
			}
			if n == 1 {
				return stored, action, nil
			}
		case ent.IsNotFound(err):
			stored, createErr := s.create(ctx, record, leaseToken, claimedAt, leaseExpiresAt)
			if errors.Is(createErr, errDuplicate) {
				continue // lost the insert race; re-read the winner
			}
			if createErr != nil {
				return nil, linearprocessing.ClaimAcknowledge, createErr
			}
			return stored, linearprocessing.ClaimRunAgent, nil
		default:
			return nil, linearprocessing.ClaimAcknowledge, fmt.Errorf("read linear processing record: %w", err)
		}
	}
	return nil, linearprocessing.ClaimAcknowledge, linearprocessing.ErrInProgress
}

func (s *Store) create(ctx context.Context, record *agentsv1.LinearProcessingRecord, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.LinearProcessingRecord, error) {
	stored := cloneRecord(record)
	if stored.GetId() == "" {
		stored.Id = uuid.NewString()
	}
	if stored.GetInvocationId() == "" {
		stored.InvocationId = uuid.NewString()
	}
	stored.Attempts = 1
	stored.CreatedAt = timestamppb.New(claimedAt)
	stored.UpdatedAt = timestamppb.New(claimedAt)
	stored.ExpiresAt = timestamppb.New(claimedAt.Add(linearprocessing.RetentionPeriod))
	spec, err := pg.EncodeSpec(stored)
	if err != nil {
		return nil, err
	}
	err = s.client.LinearProcessingRecord.Create().
		SetID(stored.GetId()).
		SetWorkspaceID(stored.GetWorkspaceId()).
		SetAppID(stored.GetAppId()).
		SetDeliveryID(stored.GetDeliveryId()).
		SetAgentSessionID(stored.GetAgentSessionId()).
		SetStatus(int32(stored.GetStatus())).
		SetCreatedAt(claimedAt).
		SetExpiresAt(stored.GetExpiresAt().AsTime()).
		SetLeaseToken(leaseToken).
		SetLeaseExpiresAt(leaseExpiresAt).
		SetSpec(spec).
		Exec(ctx)
	if _, ok := pg.UniqueViolation(err); ok {
		return nil, errDuplicate
	}
	if err != nil {
		return nil, fmt.Errorf("create linear processing record: %w", err)
	}
	return stored, nil
}

// ClaimForResend exclusively leases an existing record for an operator resend.
func (s *Store) ClaimForResend(ctx context.Context, workspaceID, id, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.LinearProcessingRecord, error) {
	for attempt := 0; attempt < 5; attempt++ {
		row, err := s.client.LinearProcessingRecord.Query().
			Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), unexpired()).
			Only(ctx)
		if ent.IsNotFound(err) {
			return nil, fmt.Errorf("linear processing record %q: %w", id, linearprocessing.ErrNotFound)
		}
		if err != nil {
			return nil, fmt.Errorf("read linear processing record for resend: %w", err)
		}
		if leaseHeld(row, claimedAt) {
			return nil, linearprocessing.ErrInProgress
		}
		record, err := decode(row)
		if err != nil {
			return nil, err
		}
		record.Attempts++
		record.UpdatedAt = timestamppb.New(claimedAt)
		spec, err := pg.EncodeSpec(record)
		if err != nil {
			return nil, err
		}
		n, err := s.client.LinearProcessingRecord.Update().
			Where(
				entrecord.ID(row.ID),
				entrecord.LeaseToken(row.LeaseToken),
				entrecord.Or(entrecord.LeaseExpiresAtIsNil(), entrecord.LeaseExpiresAtLTE(claimedAt)),
				entrecord.ExpiresAt(row.ExpiresAt),
			).
			SetSpec(spec).
			SetLeaseToken(leaseToken).
			SetLeaseExpiresAt(leaseExpiresAt).
			Save(ctx)
		if err != nil {
			return nil, fmt.Errorf("claim linear processing record for resend: %w", err)
		}
		if n == 1 {
			return record, nil
		}
	}
	return nil, linearprocessing.ErrInProgress
}

// UpdateClaimed replaces mutable state only while leaseToken owns the record.
func (s *Store) UpdateClaimed(ctx context.Context, record *agentsv1.LinearProcessingRecord, leaseToken string) (*agentsv1.LinearProcessingRecord, error) {
	stored := cloneRecord(record)
	stored.UpdatedAt = timestamppb.New(time.Now().UTC())
	spec, err := pg.EncodeSpec(stored)
	if err != nil {
		return nil, err
	}
	n, err := s.client.LinearProcessingRecord.Update().
		Where(entrecord.ID(stored.GetId()), entrecord.LeaseToken(leaseToken), unexpired()).
		SetStatus(int32(stored.GetStatus())).
		SetSpec(spec).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update claimed linear processing record %q: %w", stored.GetId(), err)
	}
	if n == 0 {
		return nil, linearprocessing.ErrLeaseLost
	}
	return stored, nil
}

// Update replaces mutable state without a lease. It is for records the session
// lease already serializes, such as queued follow-ups.
func (s *Store) Update(ctx context.Context, record *agentsv1.LinearProcessingRecord) (*agentsv1.LinearProcessingRecord, error) {
	stored := cloneRecord(record)
	stored.UpdatedAt = timestamppb.New(time.Now().UTC())
	spec, err := pg.EncodeSpec(stored)
	if err != nil {
		return nil, err
	}
	n, err := s.client.LinearProcessingRecord.Update().
		Where(entrecord.ID(stored.GetId()), entrecord.WorkspaceID(stored.GetWorkspaceId()), unexpired()).
		SetStatus(int32(stored.GetStatus())).
		SetSpec(spec).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update linear processing record %q: %w", stored.GetId(), err)
	}
	if n == 0 {
		return nil, fmt.Errorf("linear processing record %q: %w", stored.GetId(), linearprocessing.ErrNotFound)
	}
	return stored, nil
}

func (s *Store) RenewClaim(ctx context.Context, workspaceID, id, leaseToken string, leaseExpiresAt time.Time) error {
	n, err := s.client.LinearProcessingRecord.Update().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), entrecord.LeaseToken(leaseToken), unexpired()).
		SetLeaseExpiresAt(leaseExpiresAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("renew linear processing claim %q: %w", id, err)
	}
	if n == 0 {
		return linearprocessing.ErrLeaseLost
	}
	return nil
}

func (s *Store) ReleaseClaim(ctx context.Context, workspaceID, id, leaseToken string) error {
	n, err := s.client.LinearProcessingRecord.Update().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), entrecord.LeaseToken(leaseToken)).
		SetLeaseToken("").
		ClearLeaseExpiresAt().
		Save(ctx)
	if err != nil {
		return fmt.Errorf("release linear processing claim %q: %w", id, err)
	}
	if n == 0 {
		return linearprocessing.ErrLeaseLost
	}
	return nil
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.LinearProcessingRecord, error) {
	row, err := s.client.LinearProcessingRecord.Query().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), unexpired()).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, fmt.Errorf("linear processing record %q: %w", id, linearprocessing.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("read linear processing record %q: %w", id, err)
	}
	return decode(row)
}

// List returns records newest first.
func (s *Store) List(ctx context.Context, filter linearprocessing.Filter) ([]*agentsv1.LinearProcessingRecord, error) {
	where := []predicate.LinearProcessingRecord{entrecord.WorkspaceID(filter.WorkspaceID), unexpired()}
	if filter.AppID != "" {
		where = append(where, entrecord.AppID(filter.AppID))
	}
	if filter.AgentSessionID != "" {
		where = append(where, entrecord.AgentSessionID(filter.AgentSessionID))
	}
	if filter.Status != agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_UNSPECIFIED {
		where = append(where, entrecord.Status(int32(filter.Status)))
	}
	query := s.client.LinearProcessingRecord.Query().
		Where(where...).
		Order(entrecord.ByCreatedAt(sql.OrderDesc()), entrecord.ByID(sql.OrderDesc()))
	if filter.Limit > 0 {
		query.Limit(filter.Limit)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list linear processing records: %w", err)
	}
	out := make([]*agentsv1.LinearProcessingRecord, 0, len(rows))
	for _, row := range rows {
		record, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, nil
}
