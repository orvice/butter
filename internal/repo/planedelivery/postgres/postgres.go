// Package postgres implements plane.DeliveryStore backed by PostgreSQL. A
// delivery is kept as one document; every change reads and writes it under a
// row lock.
package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	entdelivery "go.orx.me/apps/butter/internal/ent/planedelivery"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

// unfinishedSQL matches the index planedelivery_unfinished.
const unfinishedSQL = `(status = 'pending' OR status = 'retryable')`

// Store implements plane.DeliveryStore.
type Store struct {
	client *ent.Client
}

var _ plane.DeliveryStore = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// CleanupTasks are the janitor's work on deliveries: those that ended longer
// than retention ago are deleted, unfinished ones never. Zero retention keeps
// all.
func CleanupTasks(retention time.Duration) []postgres.CleanupTask {
	if retention <= 0 {
		return nil
	}
	return []postgres.CleanupTask{postgres.DeleteWhere("expired plane deliveries", "plane_deliveries",
		`updated_at < now() - make_interval(secs => $1) AND NOT `+unfinishedSQL, retention.Seconds())}
}

// document is a delivery as stored.
type document struct {
	plane.DeliveryAttempt
	Event *event `json:"event,omitempty"` // instead of the attempt's
}

// event adds what an Event leaves out of its JSON. Without it a delivery that is
// recovered could not update the records of its batch.
type event struct {
	*plane.Event
	InvocationID   string   `json:"invocation_id,omitempty"`
	ExecutionFence uint64   `json:"execution_fence,omitempty"`
	Members        []*event `json:"members,omitempty"`
}

func wrap(e *plane.Event) *event {
	if e == nil {
		return nil
	}
	out := &event{Event: e, InvocationID: e.InvocationID, ExecutionFence: e.ExecutionFence}
	for _, member := range e.Members {
		out.Members = append(out.Members, wrap(member))
	}
	return out
}

func (e *event) unwrap() *plane.Event {
	if e == nil || e.Event == nil {
		return nil
	}
	out := e.Event
	out.InvocationID, out.ExecutionFence = e.InvocationID, e.ExecutionFence
	for _, member := range e.Members {
		out.Members = append(out.Members, member.unwrap())
	}
	return out
}

func encode(r *plane.DeliveryAttempt) ([]byte, error) {
	spec, err := json.Marshal(document{DeliveryAttempt: *r, Event: wrap(r.Event)})
	if err != nil {
		return nil, fmt.Errorf("marshal plane delivery %q: %w", r.Key, err)
	}
	return spec, nil
}

func decode(row *ent.PlaneDelivery) (*plane.DeliveryAttempt, error) {
	var d document
	if err := json.Unmarshal(row.Spec, &d); err != nil {
		return nil, fmt.Errorf("unmarshal plane delivery %q: %w", row.ID, err)
	}
	d.DeliveryAttempt.Event = d.Event.unwrap()
	return &d.DeliveryAttempt, nil
}

func decodeAll(rows []*ent.PlaneDelivery) ([]*plane.DeliveryAttempt, error) {
	out := make([]*plane.DeliveryAttempt, 0, len(rows))
	for _, row := range rows {
		r, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, key string) (*plane.DeliveryAttempt, error) {
	row, err := s.client.PlaneDelivery.Get(ctx, key)
	if ent.IsNotFound(err) {
		return nil, plane.ErrDeliveryNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get plane delivery: %w", err)
	}
	return decode(row)
}

func (s *Store) Create(ctx context.Context, r *plane.DeliveryAttempt) error {
	spec, err := encode(r)
	if err != nil {
		return err
	}
	err = s.client.PlaneDelivery.Create().SetID(r.Key).SetWorkspaceID(r.WorkspaceID).SetStatus(string(r.Status)).SetUpdatedAt(postgres.Now()).SetSpec(spec).Exec(ctx)
	if _, dup := postgres.UniqueViolation(err); dup {
		return plane.ErrDeliveryAlreadyExists
	}
	if err != nil {
		return fmt.Errorf("create plane delivery: %w", err)
	}
	return nil
}

// change replaces a delivery with what fn returns for it, unless that is an
// error. missing is the error for a delivery that does not exist.
func (s *Store) change(ctx context.Context, key string, missing error, fn func(current *plane.DeliveryAttempt) (*plane.DeliveryAttempt, error)) error {
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		row, err := tx.PlaneDelivery.Query().Where(entdelivery.ID(key)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return missing
		}
		if err != nil {
			return fmt.Errorf("get plane delivery: %w", err)
		}
		current, err := decode(row)
		if err != nil {
			return err
		}
		next, err := fn(current)
		if err != nil {
			return err
		}
		spec, err := encode(next)
		if err != nil {
			return err
		}
		if err := row.Update().SetStatus(string(next.Status)).SetUpdatedAt(postgres.Now()).SetSpec(spec).Exec(ctx); err != nil {
			return fmt.Errorf("update plane delivery: %w", err)
		}
		return nil
	})
}

func (s *Store) Claim(ctx context.Context, key, token string, now time.Time, lease time.Duration) (*plane.DeliveryAttempt, error) {
	var claimed *plane.DeliveryAttempt
	err := s.change(ctx, key, plane.ErrDeliveryNotFound, func(r *plane.DeliveryAttempt) (*plane.DeliveryAttempt, error) {
		if r.Status != plane.DeliveryRetryable || r.LeaseUntil != nil && r.LeaseUntil.After(now) {
			return nil, plane.ErrDeliveryInProgress
		}
		until := now.Add(lease)
		r.Status, r.ClaimToken, r.LeaseUntil, r.ClaimedAt, r.UpdatedAt = plane.DeliveryPending, token, &until, &now, now
		r.Attempts++
		claimed = r
		return r, nil
	})
	if err != nil {
		return nil, err
	}
	return claimed, nil
}

func (s *Store) PutOwned(ctx context.Context, r *plane.DeliveryAttempt, token string) error {
	return s.change(ctx, r.Key, plane.ErrDeliveryLeaseLost, func(current *plane.DeliveryAttempt) (*plane.DeliveryAttempt, error) {
		if current.ClaimToken != token {
			return nil, plane.ErrDeliveryLeaseLost
		}
		return r, nil
	})
}

func (s *Store) CompareAndSwap(ctx context.Context, before, after *plane.DeliveryAttempt) error {
	return s.change(ctx, before.Key, plane.ErrDeliveryInProgress, func(current *plane.DeliveryAttempt) (*plane.DeliveryAttempt, error) {
		if current.Status != before.Status || current.Attempts != before.Attempts || current.ClaimToken != before.ClaimToken {
			return nil, plane.ErrDeliveryInProgress
		}
		return after, nil
	})
}

func (s *Store) ListByWorkspace(ctx context.Context, workspaceID string, limit int) ([]*plane.DeliveryAttempt, error) {
	rows, err := s.client.PlaneDelivery.Query().
		Where(entdelivery.WorkspaceID(workspaceID)).
		Order(entdelivery.ByUpdatedAt(sql.OrderDesc())).
		Limit(limit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane deliveries: %w", err)
	}
	return decodeAll(rows)
}

func (s *Store) ListRecoverable(ctx context.Context) ([]*plane.DeliveryAttempt, error) {
	rows, err := s.client.PlaneDelivery.Query().
		Where(func(q *sql.Selector) { q.Where(sql.ExprP(unfinishedSQL)) }).
		Order(entdelivery.ByUpdatedAt()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list unfinished plane deliveries: %w", err)
	}
	return decodeAll(rows)
}
