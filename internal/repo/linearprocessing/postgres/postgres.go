// Package postgres implements linearprocessing.Repository backed by
// PostgreSQL. A claim reads the record, decides and writes it under a row lock.
package postgres

import (
	"context"
	stdsql "database/sql"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entrecord "go.orx.me/apps/butter/internal/ent/linearprocessingrecord"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/linearprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements linearprocessing.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ linearprocessing.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// CleanupTasks are the janitor's work on records: each has its own expiry.
func CleanupTasks() []postgres.CleanupTask {
	return []postgres.CleanupTask{postgres.DeleteWhere("expired linear processing records", "linear_processing_records", `expires_at <= now()`)}
}

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func recordError(id string, err error) error {
	if ent.IsNotFound(err) {
		err = linearprocessing.ErrNotFound
	}
	return fmt.Errorf("linear processing record %q: %w", id, err)
}

func decode(row *ent.LinearProcessingRecord) (*agentsv1.LinearProcessingRecord, error) {
	record := &agentsv1.LinearProcessingRecord{}
	if err := postgres.DecodeSpec(row.Spec, record); err != nil {
		return nil, fmt.Errorf("unmarshal linear processing record %q: %w", row.ID, err)
	}
	return record, nil
}

func encode(record *agentsv1.LinearProcessingRecord) ([]byte, error) {
	spec, err := postgres.EncodeSpec(record)
	if err != nil {
		return nil, fmt.Errorf("marshal linear processing record %q: %w", record.GetId(), err)
	}
	return spec, nil
}

func leased(row *ent.LinearProcessingRecord, at time.Time) bool {
	return row.LeaseToken != "" && row.LeaseExpiresAt != nil && row.LeaseExpiresAt.After(at)
}

// create stores the first claim of a delivery. It reports false if the delivery
// has a record already.
func (s *Store) create(ctx context.Context, record *agentsv1.LinearProcessingRecord, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.LinearProcessingRecord, bool, error) {
	stored := proto.Clone(record).(*agentsv1.LinearProcessingRecord)
	if stored.GetId() == "" {
		stored.Id = uuid.NewString()
	}
	if stored.GetInvocationId() == "" {
		stored.InvocationId = uuid.NewString()
	}
	expiresAt := claimedAt.Add(linearprocessing.RetentionPeriod)
	stored.Attempts = 1
	stored.CreatedAt = timestamppb.New(claimedAt)
	stored.UpdatedAt = timestamppb.New(claimedAt)
	stored.ExpiresAt = timestamppb.New(expiresAt)
	spec, err := encode(stored)
	if err != nil {
		return nil, false, err
	}
	err = s.client.LinearProcessingRecord.Create().
		SetID(stored.GetId()).SetWorkspaceID(stored.GetWorkspaceId()).
		SetAppID(stored.GetAppId()).SetDeliveryID(stored.GetDeliveryId()).SetAgentSessionID(stored.GetAgentSessionId()).
		SetStatus(int32(stored.GetStatus())).SetCreatedAt(claimedAt).SetExpiresAt(expiresAt).SetSpec(spec).
		SetLeaseToken(leaseToken).SetLeaseExpiresAt(leaseExpiresAt).
		OnConflictColumns(entrecord.FieldAppID, entrecord.FieldDeliveryID).DoNothing().
		Exec(ctx)
	if errors.Is(err, stdsql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("create linear processing record: %w", err)
	}
	return stored, true, nil
}

// claim updates one record under a row lock. fn changes the record and says
// whether the caller takes the lease; without it the record has none.
func (s *Store) claim(ctx context.Context, id string, where func(*ent.LinearProcessingRecordQuery), leaseToken string, claimedAt, leaseExpiresAt time.Time, fn func(*agentsv1.LinearProcessingRecord) bool) (*agentsv1.LinearProcessingRecord, error) {
	var record *agentsv1.LinearProcessingRecord
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		query := tx.LinearProcessingRecord.Query().ForUpdate()
		where(query)
		row, err := query.Only(ctx)
		if err != nil {
			return recordError(id, err)
		}
		if record, err = decode(row); err != nil {
			return err
		}
		if leased(row, claimedAt) {
			return linearprocessing.ErrInProgress
		}
		take := fn(record)
		record.UpdatedAt = timestamppb.New(claimedAt)
		spec, err := encode(record)
		if err != nil {
			return err
		}
		update := row.Update().SetStatus(int32(record.GetStatus())).SetSpec(spec)
		if take {
			update.SetLeaseToken(leaseToken).SetLeaseExpiresAt(leaseExpiresAt)
		} else {
			update.SetLeaseToken("").ClearLeaseExpiresAt()
		}
		if err := update.Exec(ctx); err != nil {
			return recordError(row.ID, err)
		}
		return nil
	})
	return record, err
}

func (s *Store) Claim(ctx context.Context, record *agentsv1.LinearProcessingRecord, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.LinearProcessingRecord, linearprocessing.ClaimAction, error) {
	stored, created, err := s.create(ctx, record, leaseToken, claimedAt, leaseExpiresAt)
	if err != nil {
		return nil, linearprocessing.ClaimAcknowledge, err
	}
	if created {
		return stored, linearprocessing.ClaimRunAgent, nil
	}
	action := linearprocessing.ClaimAcknowledge
	stored, err = s.claim(ctx, record.GetAppId()+"/"+record.GetDeliveryId(), func(q *ent.LinearProcessingRecordQuery) {
		q.Where(entrecord.AppID(record.GetAppId()), entrecord.DeliveryID(record.GetDeliveryId()))
	}, leaseToken, claimedAt, leaseExpiresAt, func(existing *agentsv1.LinearProcessingRecord) bool {
		action = linearprocessing.RecoveryAction(existing)
		linearprocessing.MarkInterruptedUncertain(existing)
		if action == linearprocessing.ClaimAcknowledge {
			return false
		}
		existing.Attempts++
		return true
	})
	if errors.Is(err, linearprocessing.ErrInProgress) {
		return stored, linearprocessing.ClaimAcknowledge, err
	}
	if err != nil {
		return nil, linearprocessing.ClaimAcknowledge, err
	}
	return stored, action, nil
}

func (s *Store) ClaimForResend(ctx context.Context, workspaceID, id, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.LinearProcessingRecord, error) {
	stored, err := s.claim(ctx, id, func(q *ent.LinearProcessingRecordQuery) {
		q.Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID))
	}, leaseToken, claimedAt, leaseExpiresAt, func(existing *agentsv1.LinearProcessingRecord) bool {
		existing.Attempts++
		return true
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// replace stores record as changed now. It reports false if nothing matches.
func replace(ctx context.Context, update *ent.LinearProcessingRecordUpdate, record *agentsv1.LinearProcessingRecord) (*agentsv1.LinearProcessingRecord, bool, error) {
	stored := proto.Clone(record).(*agentsv1.LinearProcessingRecord)
	stored.UpdatedAt = timestamppb.New(postgres.Now())
	spec, err := encode(stored)
	if err != nil {
		return nil, false, err
	}
	n, err := update.Where(entrecord.ID(record.GetId())).SetStatus(int32(record.GetStatus())).SetSpec(spec).Save(ctx)
	if err != nil {
		return nil, false, recordError(record.GetId(), err)
	}
	return stored, n > 0, nil
}

// held selects the record whose lease the token holds. A record without a lease
// has an empty token, which holds nothing.
func (s *Store) held(leaseToken string) *ent.LinearProcessingRecordUpdate {
	return s.client.LinearProcessingRecord.Update().Where(entrecord.LeaseToken(leaseToken), entrecord.LeaseTokenNEQ(""))
}

func (s *Store) UpdateClaimed(ctx context.Context, record *agentsv1.LinearProcessingRecord, leaseToken string) (*agentsv1.LinearProcessingRecord, error) {
	stored, ok, err := replace(ctx, s.held(leaseToken), record)
	if err == nil && !ok {
		err = linearprocessing.ErrLeaseLost
	}
	if err != nil {
		return nil, err
	}
	return stored, nil
}

func (s *Store) Update(ctx context.Context, record *agentsv1.LinearProcessingRecord) (*agentsv1.LinearProcessingRecord, error) {
	stored, ok, err := replace(ctx, s.client.LinearProcessingRecord.Update(), record)
	if err == nil && !ok {
		err = recordError(record.GetId(), linearprocessing.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return stored, nil
}

func changeLease(ctx context.Context, update *ent.LinearProcessingRecordUpdate, workspaceID, id string) error {
	n, err := update.Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID)).Save(ctx)
	if err != nil {
		return recordError(id, err)
	}
	if n == 0 {
		return linearprocessing.ErrLeaseLost
	}
	return nil
}

func (s *Store) RenewClaim(ctx context.Context, workspaceID, id, leaseToken string, leaseExpiresAt time.Time) error {
	return changeLease(ctx, s.held(leaseToken).SetLeaseExpiresAt(leaseExpiresAt), workspaceID, id)
}

func (s *Store) ReleaseClaim(ctx context.Context, workspaceID, id, leaseToken string) error {
	return changeLease(ctx, s.held(leaseToken).SetLeaseToken("").ClearLeaseExpiresAt(), workspaceID, id)
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.LinearProcessingRecord, error) {
	row, err := s.client.LinearProcessingRecord.Query().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), entrecord.ExpiresAtGT(time.Now())).
		Only(ctx)
	if err != nil {
		return nil, recordError(id, err)
	}
	return decode(row)
}

func (s *Store) List(ctx context.Context, filter linearprocessing.Filter) ([]*agentsv1.LinearProcessingRecord, error) {
	query := s.client.LinearProcessingRecord.Query().
		Where(entrecord.WorkspaceID(filter.WorkspaceID), entrecord.ExpiresAtGT(time.Now())).
		Order(entrecord.ByCreatedAt(sql.OrderDesc()), entrecord.ByID(sql.OrderDesc()))
	if filter.AppID != "" {
		query.Where(entrecord.AppID(filter.AppID))
	}
	if filter.AgentSessionID != "" {
		query.Where(entrecord.AgentSessionID(filter.AgentSessionID))
	}
	if filter.Status != agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_UNSPECIFIED {
		query.Where(entrecord.Status(int32(filter.Status)))
	}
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
