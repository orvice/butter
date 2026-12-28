// Package postgres implements plane.DeliveryStore backed by PostgreSQL.
//
// The reply is staged before the outbound call, so a retry can deliver it
// without running the Agent again. Three rules follow from that:
//
//   - Only a RETRYABLE record may be claimed, and only when its lease lapsed.
//     The claim is one conditional update that increments the attempt count, so
//     two Pods racing for one retry produce one sender.
//   - A write by the claim holder is fenced on the token it was handed, so a
//     sender that lost its lease cannot record a result it did not deliver.
//   - A PENDING or RETRYABLE record is never deleted: it is the only copy of an
//     unsent reply. Retention therefore spares them and takes the rest.
package postgres

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/ent/predicate"
	entdelivery "go.orx.me/apps/butter/internal/ent/planereplydelivery"
	pg "go.orx.me/apps/butter/internal/postgres"
	plane "go.orx.me/apps/butter/internal/runtime/plane"
)

// Retention is how long a settled delivery record is kept. A delivery that has
// not settled — PENDING or RETRYABLE — is exempt: deleting it would lose the
// only copy of a reply nobody has sent yet.
const Retention = 30 * 24 * time.Hour

// unsettledSQL names the statuses retention must leave alone. It is SQL text,
// not an argument, so the janitor's predicate can use a partial index.
const unsettledSQL = "(status = '" + string(plane.DeliveryPending) + "' OR status = '" + string(plane.DeliveryRetryable) + "')"

// Store implements plane.DeliveryStore backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var (
	_ plane.DeliveryStore      = (*Store)(nil)
	_ plane.DeliveryAuditStore = (*Store)(nil)
)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

// CleanupTasks are the janitor's work on deliveries: a record that settled
// longer than Retention ago is deleted. One that is still PENDING or RETRYABLE
// stays however old it is, because it holds an unsent reply.
func CleanupTasks() []pg.CleanupTask {
	return []pg.CleanupTask{pg.DeleteWhere("expired plane reply deliveries", "plane_reply_deliveries",
		"updated_at < now() - make_interval(secs => $1) AND NOT "+unsettledSQL, Retention.Seconds())}
}

func decode(row *ent.PlaneReplyDelivery) (*plane.DeliveryAttempt, error) {
	attempt := &plane.DeliveryAttempt{
		Key:            row.ID,
		Reply:          row.Reply,
		Status:         plane.DeliveryStatus(row.Status),
		Attempts:       row.Attempts,
		LastError:      row.LastError,
		UpdatedAt:      row.UpdatedAt,
		ClaimToken:     row.ClaimToken,
		OwnerConfirmed: row.OwnerConfirmed,
		WorkspaceID:    row.WorkspaceID,
		AppID:          row.AppID,
		InstallationID: row.InstallationID,
	}
	if row.ClaimedAt != nil {
		claimed := *row.ClaimedAt
		attempt.ClaimedAt = &claimed
	}
	if row.LeaseUntil != nil {
		lease := *row.LeaseUntil
		attempt.LeaseUntil = &lease
	}
	if len(row.Event) > 0 {
		event, err := plane.DecodeEvent(string(row.Event))
		if err != nil {
			return nil, fmt.Errorf("unmarshal plane delivery event %q: %w", row.ID, err)
		}
		attempt.Event = event
	}
	return attempt, nil
}

// apply copies the mutable state of attempt onto a row's builder.
func applyCreate(create *ent.PlaneReplyDeliveryCreate, attempt *plane.DeliveryAttempt) (*ent.PlaneReplyDeliveryCreate, error) {
	event, err := encodeEvent(attempt)
	if err != nil {
		return nil, err
	}
	return create.
		SetWorkspaceID(attempt.WorkspaceID).
		SetAppID(attempt.AppID).
		SetInstallationID(attempt.InstallationID).
		SetStatus(string(attempt.Status)).
		SetAttempts(attempt.Attempts).
		SetClaimToken(attempt.ClaimToken).
		SetNillableLeaseUntil(attempt.LeaseUntil).
		SetNillableClaimedAt(attempt.ClaimedAt).
		SetOwnerConfirmed(attempt.OwnerConfirmed).
		SetLastError(attempt.LastError).
		SetReply(attempt.Reply).
		SetUpdatedAt(nonZero(attempt.UpdatedAt)).
		SetEvent(event), nil
}

func applyUpdate(update *ent.PlaneReplyDeliveryUpdateOne, attempt *plane.DeliveryAttempt) (*ent.PlaneReplyDeliveryUpdateOne, error) {
	event, err := encodeEvent(attempt)
	if err != nil {
		return nil, err
	}
	return update.
		SetStatus(string(attempt.Status)).
		SetAttempts(attempt.Attempts).
		SetClaimToken(attempt.ClaimToken).
		SetNillableLeaseUntil(attempt.LeaseUntil).
		SetNillableClaimedAt(attempt.ClaimedAt).
		SetOwnerConfirmed(attempt.OwnerConfirmed).
		SetLastError(attempt.LastError).
		SetReply(attempt.Reply).
		SetUpdatedAt(nonZero(attempt.UpdatedAt)).
		SetEvent(event), nil
}

func encodeEvent(attempt *plane.DeliveryAttempt) ([]byte, error) {
	if attempt.Event == nil {
		return nil, nil
	}
	encoded, err := attempt.Event.Encode()
	if err != nil {
		return nil, fmt.Errorf("marshal plane delivery event %q: %w", attempt.Key, err)
	}
	return []byte(encoded), nil
}

func nonZero(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t
}

func (s *Store) Get(ctx context.Context, key string) (*plane.DeliveryAttempt, error) {
	row, err := s.client.PlaneReplyDelivery.Query().Where(entdelivery.ID(key)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, plane.ErrDeliveryNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get plane delivery: %w", err)
	}
	return decode(row)
}

// Put replaces a record outright, whoever holds it. It is the recovery path:
// the operator, not a claim holder, decides.
func (s *Store) Put(ctx context.Context, attempt *plane.DeliveryAttempt) error {
	existing, err := s.client.PlaneReplyDelivery.Query().Where(entdelivery.ID(attempt.Key)).Only(ctx)
	switch {
	case ent.IsNotFound(err):
		create, err := applyCreate(s.client.PlaneReplyDelivery.Create().SetID(attempt.Key), attempt)
		if err != nil {
			return err
		}
		if err := create.Exec(ctx); err != nil {
			return fmt.Errorf("put plane delivery: %w", err)
		}
		return nil
	case err != nil:
		return fmt.Errorf("put plane delivery: %w", err)
	}
	update, err := applyUpdate(existing.Update(), attempt)
	if err != nil {
		return err
	}
	if err := update.Exec(ctx); err != nil {
		return fmt.Errorf("put plane delivery: %w", err)
	}
	return nil
}

// Create stages a reply. An existing key is ErrDeliveryAlreadyExists, decided
// by the primary key rather than a prior read.
func (s *Store) Create(ctx context.Context, attempt *plane.DeliveryAttempt) error {
	create, err := applyCreate(s.client.PlaneReplyDelivery.Create().SetID(attempt.Key), attempt)
	if err != nil {
		return err
	}
	if err := create.Exec(ctx); err != nil {
		if _, ok := pg.UniqueViolation(err); ok {
			return plane.ErrDeliveryAlreadyExists
		}
		return fmt.Errorf("create plane delivery: %w", err)
	}
	return nil
}

// Claim leases a RETRYABLE record whose lease lapsed. The update increments
// the attempt count in the same statement, so the count and the lease always
// agree.
// Claim leases a RETRYABLE record whose lease lapsed. It is one conditional
// update that increments the attempt count in the same statement, so the count
// and the lease always agree and two Pods racing for one retry produce one
// sender. The row the update wrote is read back, so the caller sees the lease
// it holds.
func (s *Store) Claim(ctx context.Context, key, token string, now time.Time, lease time.Duration) (*plane.DeliveryAttempt, error) {
	until := now.Add(lease)
	n, err := s.client.PlaneReplyDelivery.Update().
		Where(
			entdelivery.ID(key),
			entdelivery.Status(string(plane.DeliveryRetryable)),
			entdelivery.Or(entdelivery.LeaseUntilIsNil(), entdelivery.LeaseUntilLTE(now)),
		).
		SetStatus(string(plane.DeliveryPending)).
		SetClaimToken(token).
		SetLeaseUntil(until).
		SetClaimedAt(now).
		SetUpdatedAt(now).
		AddAttempts(1).
		Save(ctx)
	if err != nil {
		return nil, fmt.Errorf("claim plane delivery: %w", err)
	}
	if n == 0 {
		// Tell "already done or in progress" from "no such record".
		if _, getErr := s.Get(ctx, key); getErr != nil {
			return nil, getErr
		}
		return nil, plane.ErrDeliveryInProgress
	}
	return s.Get(ctx, key)
}

// PutOwned records a claim holder's result. The token is the fence: a sender
// whose lease was replaced matches nothing and learns it lost. It is one
// statement, so the fence cannot be checked and then invalidated before the
// write lands.
func (s *Store) PutOwned(ctx context.Context, attempt *plane.DeliveryAttempt, token string) error {
	event, err := encodeEvent(attempt)
	if err != nil {
		return err
	}
	n, err := s.client.PlaneReplyDelivery.Update().
		Where(entdelivery.ID(attempt.Key), entdelivery.ClaimToken(token)).
		SetStatus(string(attempt.Status)).
		SetAttempts(attempt.Attempts).
		SetClaimToken(attempt.ClaimToken).
		SetNillableLeaseUntil(attempt.LeaseUntil).
		SetNillableClaimedAt(attempt.ClaimedAt).
		SetOwnerConfirmed(attempt.OwnerConfirmed).
		SetLastError(attempt.LastError).
		SetReply(attempt.Reply).
		SetUpdatedAt(nonZero(attempt.UpdatedAt)).
		SetEvent(event).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("put owned plane delivery: %w", err)
	}
	if n == 0 {
		return plane.ErrDeliveryLeaseLost
	}
	return nil
}

// CompareAndSwap changes a record only while its observed status, attempt count
// and claim token still match.
func (s *Store) CompareAndSwap(ctx context.Context, before, after *plane.DeliveryAttempt) error {
	where := []predicate.PlaneReplyDelivery{
		entdelivery.ID(before.Key),
		entdelivery.Status(string(before.Status)),
		entdelivery.Attempts(before.Attempts),
		entdelivery.ClaimToken(before.ClaimToken),
	}
	rows, err := s.client.PlaneReplyDelivery.Update().
		Where(where...).
		SetStatus(string(after.Status)).
		SetAttempts(after.Attempts).
		SetClaimToken(after.ClaimToken).
		SetNillableLeaseUntil(after.LeaseUntil).
		SetNillableClaimedAt(after.ClaimedAt).
		SetOwnerConfirmed(after.OwnerConfirmed).
		SetLastError(after.LastError).
		SetUpdatedAt(nonZero(after.UpdatedAt)).
		Save(ctx)
	if err != nil {
		return fmt.Errorf("swap plane delivery: %w", err)
	}
	if rows == 0 {
		return plane.ErrDeliveryInProgress
	}
	return nil
}

func (s *Store) list(ctx context.Context, where ...predicate.PlaneReplyDelivery) ([]*plane.DeliveryAttempt, error) {
	rows, err := s.client.PlaneReplyDelivery.Query().
		Where(where...).
		Order(entdelivery.ByUpdatedAt(sql.OrderAsc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane deliveries: %w", err)
	}
	out := make([]*plane.DeliveryAttempt, 0, len(rows))
	for _, row := range rows {
		attempt, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, attempt)
	}
	return out, nil
}

// ListAll returns every record, for the operator's audit view.
func (s *Store) ListAll(ctx context.Context) ([]*plane.DeliveryAttempt, error) { return s.list(ctx) }

// ListRecoverable returns the records a recovery pass may deliver: the ones
// still waiting for a reply to go out.
func (s *Store) ListRecoverable(ctx context.Context) ([]*plane.DeliveryAttempt, error) {
	return s.list(ctx, entdelivery.StatusIn(string(plane.DeliveryPending), string(plane.DeliveryRetryable)))
}
