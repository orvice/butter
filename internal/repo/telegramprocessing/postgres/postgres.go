// Package postgres implements telegramprocessing.Repository backed by
// PostgreSQL.
//
// The unique (channel_id, update_id) index is what makes duplicate delivery
// safe: two workers claiming the same Telegram retry converge on one record
// instead of each running the Agent. Claims and updates are conditional
// updates fenced on the lease token, so a stale sender cannot overwrite a new
// recovery run. Rows carry their retention deadline; reads filter it and the
// janitor deletes what passed.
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
	entrecord "go.orx.me/apps/butter/internal/ent/telegramprocessingrecord"
	pg "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/telegramprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements telegramprocessing.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ telegramprocessing.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

// CleanupTasks are the janitor's work on processing records: those whose
// retention passed are deleted.
func CleanupTasks() []pg.CleanupTask {
	return []pg.CleanupTask{pg.DeleteWhere("expired telegram processing records",
		"telegram_processing_records", "expires_at <= now()")}
}

// unexpired hides records the janitor has not deleted yet.
func unexpired() predicate.TelegramProcessingRecord {
	return entrecord.ExpiresAtGT(time.Now())
}

func decode(row *ent.TelegramProcessingRecord) (*agentsv1.TelegramProcessingRecord, error) {
	record := &agentsv1.TelegramProcessingRecord{}
	if err := pg.DecodeSpec(row.Spec, record); err != nil {
		return nil, fmt.Errorf("unmarshal telegram processing record %q: %w", row.ID, err)
	}
	record.Id = row.ID
	return record, nil
}

func leaseHeld(row *ent.TelegramProcessingRecord, now time.Time) bool {
	return row.LeaseToken != "" && row.LeaseExpiresAt != nil && row.LeaseExpiresAt.After(now)
}

// Claim creates or re-claims the record of one accepted update and derives the
// only recovery action that is safe for its persisted state.
//
// A record already stored is re-claimed with one conditional update fenced on
// the lease it observed: the lease must have lapsed and nothing may have
// changed the row meanwhile, so two workers racing for one expired lease
// produce one winner. A missing record is inserted; a duplicate insert means
// another worker won the race, and the claim re-reads and takes that record.
func (s *Store) Claim(ctx context.Context, record *agentsv1.TelegramProcessingRecord, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.TelegramProcessingRecord, telegramprocessing.ClaimAction, error) {
	for attempt := 0; attempt < 5; attempt++ {
		row, err := s.client.TelegramProcessingRecord.Query().
			Where(entrecord.ChannelID(record.GetChannelId()), entrecord.UpdateID(record.GetUpdateId())).
			Only(ctx)
		switch {
		case err == nil:
			if leaseHeld(row, claimedAt) {
				stored, decErr := decode(row)
				return stored, telegramprocessing.ClaimAcknowledge, errors.Join(telegramprocessing.ErrInProgress, decErr)
			}
			stored, err := decode(row)
			if err != nil {
				return nil, telegramprocessing.ClaimAcknowledge, err
			}
			action := telegramprocessing.RecoveryAction(stored)
			telegramprocessing.MarkInterruptedUncertain(stored)
			if action != telegramprocessing.ClaimAcknowledge {
				stored.Attempts++
			}
			stored.UpdatedAt = timestamppb.New(claimedAt)
			spec, err := pg.EncodeSpec(stored)
			if err != nil {
				return nil, telegramprocessing.ClaimAcknowledge, err
			}
			// Repeats what the read saw, so only one of two racers matches.
			update := s.client.TelegramProcessingRecord.Update().
				Where(
					entrecord.ID(row.ID),
					entrecord.LeaseToken(row.LeaseToken),
					entrecord.Or(entrecord.LeaseExpiresAtIsNil(), entrecord.LeaseExpiresAtLTE(claimedAt)),
					entrecord.ExpiresAt(row.ExpiresAt),
				).
				SetStatus(int32(stored.GetStatus())).
				SetSpec(spec)
			if action != telegramprocessing.ClaimAcknowledge {
				update.SetLeaseToken(leaseToken).SetLeaseExpiresAt(leaseExpiresAt)
			} else {
				update.SetLeaseToken("").ClearLeaseExpiresAt()
			}
			n, err := update.Save(ctx)
			if err != nil {
				return nil, telegramprocessing.ClaimAcknowledge, fmt.Errorf("claim telegram processing record: %w", err)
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
				return nil, telegramprocessing.ClaimAcknowledge, createErr
			}
			return stored, telegramprocessing.ClaimRunAgent, nil
		default:
			return nil, telegramprocessing.ClaimAcknowledge, fmt.Errorf("read telegram processing record: %w", err)
		}
	}
	return nil, telegramprocessing.ClaimAcknowledge, telegramprocessing.ErrInProgress
}

// errDuplicate marks an insert that lost to another worker.
var errDuplicate = errors.New("duplicate telegram processing record")

// cloneRecord copies a record so the caller's message is never mutated.
func cloneRecord(record *agentsv1.TelegramProcessingRecord) *agentsv1.TelegramProcessingRecord {
	return proto.Clone(record).(*agentsv1.TelegramProcessingRecord)
}

func (s *Store) create(ctx context.Context, record *agentsv1.TelegramProcessingRecord, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.TelegramProcessingRecord, error) {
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
	stored.ExpiresAt = timestamppb.New(claimedAt.Add(telegramprocessing.RetentionPeriod))
	spec, err := pg.EncodeSpec(stored)
	if err != nil {
		return nil, err
	}
	err = s.client.TelegramProcessingRecord.Create().
		SetID(stored.GetId()).
		SetWorkspaceID(stored.GetWorkspaceId()).
		SetChannelID(stored.GetChannelId()).
		SetDestinationID(stored.GetDestinationId()).
		SetUpdateID(stored.GetUpdateId()).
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
		return nil, fmt.Errorf("create telegram processing record: %w", err)
	}
	return stored, nil
}

// ClaimDelivery exclusively leases an existing record for an operator resend.
func (s *Store) ClaimDelivery(ctx context.Context, workspaceID, id, leaseToken string, claimedAt, leaseExpiresAt time.Time) (*agentsv1.TelegramProcessingRecord, error) {
	for attempt := 0; attempt < 5; attempt++ {
		row, err := s.client.TelegramProcessingRecord.Query().
			Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), unexpired()).
			Only(ctx)
		if ent.IsNotFound(err) {
			return nil, telegramprocessing.ErrNotFound
		}
		if err != nil {
			return nil, fmt.Errorf("read telegram processing record for delivery claim: %w", err)
		}
		if leaseHeld(row, claimedAt) {
			return nil, telegramprocessing.ErrInProgress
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
		n, err := s.client.TelegramProcessingRecord.Update().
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
			return nil, fmt.Errorf("claim telegram delivery: %w", err)
		}
		if n == 1 {
			return record, nil
		}
	}
	return nil, telegramprocessing.ErrInProgress
}

// UpdateClaimed replaces mutable state only while leaseToken still owns the
// record.
func (s *Store) UpdateClaimed(ctx context.Context, record *agentsv1.TelegramProcessingRecord, leaseToken string) (*agentsv1.TelegramProcessingRecord, error) {
	stored := cloneRecord(record)
	stored.UpdatedAt = timestamppb.New(time.Now().UTC())
	spec, err := pg.EncodeSpec(stored)
	if err != nil {
		return nil, err
	}
	n, err := s.client.TelegramProcessingRecord.Update().
		Where(entrecord.ID(stored.GetId()), entrecord.LeaseToken(leaseToken), unexpired()).
		SetStatus(int32(stored.GetStatus())).
		SetSpec(spec).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update claimed telegram processing record %q: %w", stored.GetId(), err)
	}
	if n == 0 {
		return nil, telegramprocessing.ErrLeaseLost
	}
	return stored, nil
}

func (s *Store) RenewClaim(ctx context.Context, workspaceID, id, leaseToken string, leaseExpiresAt time.Time) error {
	n, err := s.client.TelegramProcessingRecord.Update().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), entrecord.LeaseToken(leaseToken), unexpired()).
		SetLeaseExpiresAt(leaseExpiresAt).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("renew telegram processing claim %q: %w", id, err)
	}
	if n == 0 {
		return telegramprocessing.ErrLeaseLost
	}
	return nil
}

func (s *Store) ReleaseClaim(ctx context.Context, workspaceID, id, leaseToken string) error {
	n, err := s.client.TelegramProcessingRecord.Update().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), entrecord.LeaseToken(leaseToken)).
		SetLeaseToken("").
		ClearLeaseExpiresAt().
		Save(ctx)
	if err != nil {
		return fmt.Errorf("release telegram processing claim %q: %w", id, err)
	}
	if n == 0 {
		return telegramprocessing.ErrLeaseLost
	}
	return nil
}

func (s *Store) Update(ctx context.Context, record *agentsv1.TelegramProcessingRecord) (*agentsv1.TelegramProcessingRecord, error) {
	stored := cloneRecord(record)
	stored.UpdatedAt = timestamppb.New(time.Now().UTC())
	spec, err := pg.EncodeSpec(stored)
	if err != nil {
		return nil, err
	}
	n, err := s.client.TelegramProcessingRecord.Update().
		Where(entrecord.ID(stored.GetId()), entrecord.WorkspaceID(stored.GetWorkspaceId()), unexpired()).
		SetStatus(int32(stored.GetStatus())).
		SetSpec(spec).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("update telegram processing record %q: %w", stored.GetId(), err)
	}
	if n == 0 {
		return nil, fmt.Errorf("telegram processing record %q: %w", stored.GetId(), telegramprocessing.ErrNotFound)
	}
	return stored, nil
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.TelegramProcessingRecord, error) {
	row, err := s.client.TelegramProcessingRecord.Query().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID), unexpired()).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, fmt.Errorf("telegram processing record %q: %w", id, telegramprocessing.ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("read telegram processing record %q: %w", id, err)
	}
	return decode(row)
}

func (s *Store) List(ctx context.Context, filter telegramprocessing.Filter) ([]*agentsv1.TelegramProcessingRecord, error) {
	where := []predicate.TelegramProcessingRecord{entrecord.WorkspaceID(filter.WorkspaceID), unexpired()}
	if filter.ChannelID != "" {
		where = append(where, entrecord.ChannelID(filter.ChannelID))
	}
	if filter.DestinationID != "" {
		where = append(where, entrecord.DestinationID(filter.DestinationID))
	}
	if filter.Status != agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_UNSPECIFIED {
		where = append(where, entrecord.Status(int32(filter.Status)))
	}
	query := s.client.TelegramProcessingRecord.Query().
		Where(where...).
		Order(entrecord.ByCreatedAt(sql.OrderDesc()), entrecord.ByID(sql.OrderDesc()))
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
