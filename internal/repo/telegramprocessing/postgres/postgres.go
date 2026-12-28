// Package postgres implements telegramprocessing.Repository backed by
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
	entrecord "go.orx.me/apps/butter/internal/ent/telegramprocessingrecord"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/telegramprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements telegramprocessing.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ telegramprocessing.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// CleanupTasks are the janitor's work on records: each has its own expiry.
func CleanupTasks() []postgres.CleanupTask {
	return []postgres.CleanupTask{postgres.DeleteWhere("expired telegram processing records", "telegram_processing_records", `expires_at <= now()`)}
}

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func recordError(id string, err error) error {
	if ent.IsNotFound(err) {
		err = telegramprocessing.ErrNotFound
	}
	return fmt.Errorf("telegram processing record %q: %w", id, err)
}

func decode(row *ent.TelegramProcessingRecord) (*agentsv1.TelegramProcessingRecord, error) {
	record := &agentsv1.TelegramProcessingRecord{}
	if err := postgres.DecodeSpec(row.Spec, record); err != nil {
		return nil, fmt.Errorf("unmarshal telegram processing record %q: %w", row.ID, err)
	}
	return record, nil
}

func encode(record *agentsv1.TelegramProcessingRecord) ([]byte, error) {
	spec, err := postgres.EncodeSpec(record)
	if err != nil {
		return nil, fmt.Errorf("marshal telegram processing record %q: %w", record.GetId(), err)
	}
	return spec, nil
}

func leased(row *ent.TelegramProcessingRecord, at time.Time) bool {
	return row.LeaseToken != "" && row.LeaseExpiresAt != nil && row.LeaseExpiresAt.After(at)
}

// create stores the first claim of an update. It reports false if the update has
// a record already.
func (s *Store) create(ctx context.Context, record *agentsv1.TelegramProcessingRecord, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.TelegramProcessingRecord, bool, error) {
	stored := proto.Clone(record).(*agentsv1.TelegramProcessingRecord)
	if stored.GetId() == "" {
		stored.Id = uuid.NewString()
	}
	if stored.GetInvocationId() == "" {
		stored.InvocationId = uuid.NewString()
	}
	expiresAt := claimedAt.Add(telegramprocessing.RetentionPeriod)
	stored.Attempts = 1
	stored.CreatedAt = timestamppb.New(claimedAt)
	stored.UpdatedAt = timestamppb.New(claimedAt)
	stored.ExpiresAt = timestamppb.New(expiresAt)
	spec, err := encode(stored)
	if err != nil {
		return nil, false, err
	}
	err = s.client.TelegramProcessingRecord.Create().
		SetID(stored.GetId()).SetWorkspaceID(stored.GetWorkspaceId()).
		SetChannelID(stored.GetChannelId()).SetUpdateID(stored.GetUpdateId()).SetDestinationID(stored.GetDestinationId()).
		SetStatus(int32(stored.GetStatus())).SetCreatedAt(claimedAt).SetExpiresAt(expiresAt).SetSpec(spec).
		SetLeaseToken(leaseToken).SetLeaseExpiresAt(leaseExpiresAt).
		OnConflictColumns(entrecord.FieldChannelID, entrecord.FieldUpdateID).DoNothing().
		Exec(ctx)
	if errors.Is(err, stdsql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("create telegram processing record: %w", err)
	}
	return stored, true, nil
}

// claim updates one record under a row lock. fn changes the record and says
// whether the caller takes the lease; without it the record has none.
func (s *Store) claim(ctx context.Context, id string, where func(*ent.TelegramProcessingRecordQuery), leaseToken string, claimedAt, leaseExpiresAt time.Time, fn func(*agentsv1.TelegramProcessingRecord) bool) (*agentsv1.TelegramProcessingRecord, error) {
	var record *agentsv1.TelegramProcessingRecord
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		query := tx.TelegramProcessingRecord.Query().ForUpdate()
		where(query)
		row, err := query.Only(ctx)
		if err != nil {
			return recordError(id, err)
		}
		if record, err = decode(row); err != nil {
			return err
		}
		if leased(row, claimedAt) {
			return telegramprocessing.ErrInProgress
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

func (s *Store) Claim(ctx context.Context, record *agentsv1.TelegramProcessingRecord, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.TelegramProcessingRecord, telegramprocessing.ClaimAction, error) {
	stored, created, err := s.create(ctx, record, leaseToken, claimedAt, leaseExpiresAt)
	if err != nil {
		return nil, telegramprocessing.ClaimAcknowledge, err
	}
	if created {
		return stored, telegramprocessing.ClaimRunAgent, nil
	}
	action := telegramprocessing.ClaimAcknowledge
	stored, err = s.claim(ctx, fmt.Sprintf("%s/%d", record.GetChannelId(), record.GetUpdateId()), func(q *ent.TelegramProcessingRecordQuery) {
		q.Where(entrecord.ChannelID(record.GetChannelId()), entrecord.UpdateID(record.GetUpdateId()))
	}, leaseToken, claimedAt, leaseExpiresAt, func(existing *agentsv1.TelegramProcessingRecord) bool {
		action = telegramprocessing.RecoveryAction(existing)
		telegramprocessing.MarkInterruptedUncertain(existing)
		if action == telegramprocessing.ClaimAcknowledge {
			return false
		}
		existing.Attempts++
		return true
	})
	if errors.Is(err, telegramprocessing.ErrInProgress) {
		return stored, telegramprocessing.ClaimAcknowledge, err
	}
	if err != nil {
		return nil, telegramprocessing.ClaimAcknowledge, err
	}
	return stored, action, nil
}

func (s *Store) ClaimDelivery(ctx context.Context, workspaceID, id, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.TelegramProcessingRecord, error) {
	stored, err := s.claim(ctx, id, func(q *ent.TelegramProcessingRecordQuery) {
		q.Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID))
	}, leaseToken, claimedAt, leaseExpiresAt, func(existing *agentsv1.TelegramProcessingRecord) bool {
		existing.Attempts++
		return true
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

// replace stores record as changed now. It reports false if nothing matches.
func replace(ctx context.Context, update *ent.TelegramProcessingRecordUpdate, record *agentsv1.TelegramProcessingRecord) (*agentsv1.TelegramProcessingRecord, bool, error) {
	stored := proto.Clone(record).(*agentsv1.TelegramProcessingRecord)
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
func (s *Store) held(leaseToken string) *ent.TelegramProcessingRecordUpdate {
	return s.client.TelegramProcessingRecord.Update().Where(entrecord.LeaseToken(leaseToken), entrecord.LeaseTokenNEQ(""))
}

func (s *Store) UpdateClaimed(ctx context.Context, record *agentsv1.TelegramProcessingRecord, leaseToken string) (*agentsv1.TelegramProcessingRecord, error) {
	stored, ok, err := replace(ctx, s.held(leaseToken), record)
	if err == nil && !ok {
		err = telegramprocessing.ErrLeaseLost
	}
	if err != nil {
		return nil, err
	}
	return stored, nil
}

func (s *Store) Update(ctx context.Context, record *agentsv1.TelegramProcessingRecord) (*agentsv1.TelegramProcessingRecord, error) {
	stored, ok, err := replace(ctx, s.client.TelegramProcessingRecord.Update(), record)
	if err == nil && !ok {
		err = recordError(record.GetId(), telegramprocessing.ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	return stored, nil
}

func changeLease(ctx context.Context, update *ent.TelegramProcessingRecordUpdate, workspaceID, id string) error {
	n, err := update.Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID)).Save(ctx)
	if err != nil {
		return recordError(id, err)
	}
	if n == 0 {
		return telegramprocessing.ErrLeaseLost
	}
	return nil
}

func (s *Store) RenewClaim(ctx context.Context, workspaceID, id, leaseToken string, leaseExpiresAt time.Time) error {
	return changeLease(ctx, s.held(leaseToken).SetLeaseExpiresAt(leaseExpiresAt), workspaceID, id)
}

func (s *Store) ReleaseClaim(ctx context.Context, workspaceID, id, leaseToken string) error {
	return changeLease(ctx, s.held(leaseToken).SetLeaseToken("").ClearLeaseExpiresAt(), workspaceID, id)
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.TelegramProcessingRecord, error) {
	row, err := s.client.TelegramProcessingRecord.Query().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), entrecord.ExpiresAtGT(time.Now())).
		Only(ctx)
	if err != nil {
		return nil, recordError(id, err)
	}
	return decode(row)
}

func (s *Store) List(ctx context.Context, filter telegramprocessing.Filter) ([]*agentsv1.TelegramProcessingRecord, error) {
	query := s.client.TelegramProcessingRecord.Query().
		Where(entrecord.WorkspaceID(filter.WorkspaceID), entrecord.ExpiresAtGT(time.Now())).
		Order(entrecord.ByCreatedAt(sql.OrderDesc()), entrecord.ByID(sql.OrderDesc()))
	if filter.ChannelID != "" {
		query.Where(entrecord.ChannelID(filter.ChannelID))
	}
	if filter.DestinationID != "" {
		query.Where(entrecord.DestinationID(filter.DestinationID))
	}
	if filter.Status != agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_UNSPECIFIED {
		query.Where(entrecord.Status(int32(filter.Status)))
	}
	if filter.Limit > 0 {
		query.Limit(filter.Limit)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list telegram processing records: %w", err)
	}
	out := make([]*agentsv1.TelegramProcessingRecord, 0, len(rows))
	for _, row := range rows {
		record, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, nil
}
