// Package postgres implements planeprocessing.RuntimeRepository backed by
// PostgreSQL.
package postgres

import (
	"context"
	stdsql "database/sql"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	entrecord "go.orx.me/apps/butter/internal/ent/planeprocessingrecord"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements planeprocessing.RuntimeRepository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ planeprocessing.RuntimeRepository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// CleanupTasks are the janitor's work on Plane runs: records that ended, and
// claims nobody holds, are deleted when they were last changed longer than
// retention ago. Zero retention keeps all.
func CleanupTasks(retention time.Duration) []postgres.CleanupTask {
	if retention <= 0 {
		return nil
	}
	var ended []int32
	for status := range agentsv1.PlaneProcessingStatus_name {
		if planeprocessing.Terminal(agentsv1.PlaneProcessingStatus(status)) {
			ended = append(ended, status)
		}
	}
	return []postgres.CleanupTask{
		postgres.DeleteWhere("expired plane processing records", "plane_processing_records",
			`updated_at < now() - make_interval(secs => $1) AND status = ANY($2)`, retention.Seconds(), ended),
		postgres.DeleteWhere("expired plane run claims", "plane_run_claims",
			`updated_at < now() - make_interval(secs => $1) AND (expires_at IS NULL OR expires_at <= now())`, retention.Seconds()),
	}
}

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

// --- Records ---------------------------------------------------------------

func decode(row *ent.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error) {
	r := &agentsv1.PlaneProcessingRecord{}
	if err := postgres.DecodeSpec(row.Spec, r); err != nil {
		return nil, fmt.Errorf("unmarshal plane processing record %q: %w", row.ID, err)
	}
	return r, nil
}

// create returns the insertion of a normalized record.
func create(client *ent.PlaneProcessingRecordClient, r *agentsv1.PlaneProcessingRecord) (*ent.PlaneProcessingRecordCreate, error) {
	spec, err := postgres.EncodeSpec(r)
	if err != nil {
		return nil, fmt.Errorf("marshal plane processing record %q: %w", r.GetId(), err)
	}
	return client.Create().
		SetID(r.GetId()).SetWorkspaceID(r.GetWorkspaceId()).SetAppID(r.GetAppId()).SetKey(planeprocessing.BusinessKey(r)).
		SetStatus(int32(r.GetStatus())).SetReceivedAt(r.GetReceivedAt().AsTime()).SetUpdatedAt(postgres.Now()).SetSpec(spec), nil
}

func (s *Store) Create(ctx context.Context, r *agentsv1.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error) {
	r = planeprocessing.Normalize(r)
	insert, err := create(s.client.PlaneProcessingRecord, r)
	if err != nil {
		return nil, err
	}
	err = insert.Exec(ctx)
	if _, dup := postgres.UniqueViolation(err); dup {
		return nil, planeprocessing.ErrDuplicate
	}
	if err != nil {
		return nil, fmt.Errorf("create plane processing record: %w", err)
	}
	return r, nil
}

func (s *Store) Project(ctx context.Context, r *agentsv1.PlaneProcessingRecord) error {
	insert, err := create(s.client.PlaneProcessingRecord, planeprocessing.Normalize(r))
	if err != nil {
		return err
	}
	// Any conflict: the ID is derived from the key, so two inserts at once can
	// meet on either.
	err = insert.OnConflict(sql.DoNothing()).Exec(ctx)
	if err == nil {
		return nil
	}
	if !errors.Is(err, stdsql.ErrNoRows) { // no row: the activity has its record
		return fmt.Errorf("create plane processing record: %w", err)
	}
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		row, err := tx.PlaneProcessingRecord.Query().Where(entrecord.Key(planeprocessing.BusinessKey(r))).ForUpdate().Only(ctx)
		if err != nil {
			return fmt.Errorf("get plane processing record: %w", err)
		}
		old, err := decode(row)
		if err != nil {
			return err
		}
		merged := planeprocessing.MergeProjection(old, r)
		spec, err := postgres.EncodeSpec(merged)
		if err != nil {
			return fmt.Errorf("marshal plane processing record %q: %w", row.ID, err)
		}
		if err := row.Update().SetStatus(int32(merged.GetStatus())).SetUpdatedAt(postgres.Now()).SetSpec(spec).Exec(ctx); err != nil {
			return fmt.Errorf("update plane processing record %q: %w", row.ID, err)
		}
		return nil
	})
}

func one(ctx context.Context, query *ent.PlaneProcessingRecordQuery) (*agentsv1.PlaneProcessingRecord, error) {
	row, err := query.Only(ctx)
	if ent.IsNotFound(err) {
		return nil, planeprocessing.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get plane processing record: %w", err)
	}
	return decode(row)
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.PlaneProcessingRecord, error) {
	return one(ctx, s.client.PlaneProcessingRecord.Query().Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID)))
}

func (s *Store) FindByEvent(ctx context.Context, r *agentsv1.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error) {
	return one(ctx, s.client.PlaneProcessingRecord.Query().Where(entrecord.Key(planeprocessing.BusinessKey(r))))
}

func (s *Store) List(ctx context.Context, f planeprocessing.Filter) ([]*agentsv1.PlaneProcessingRecord, error) {
	query := s.client.PlaneProcessingRecord.Query().Order(entrecord.ByReceivedAt(sql.OrderDesc()), entrecord.ByID(sql.OrderDesc()))
	if f.WorkspaceID != "" {
		query.Where(entrecord.WorkspaceID(f.WorkspaceID))
	}
	if f.AppID != "" {
		query.Where(entrecord.AppID(f.AppID))
	}
	if f.Status != 0 {
		query.Where(entrecord.Status(int32(f.Status)))
	}
	if f.Limit > 0 {
		query.Limit(f.Limit)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane processing records: %w", err)
	}
	out := make([]*agentsv1.PlaneProcessingRecord, 0, len(rows))
	for _, row := range rows {
		r, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// --- Claims ----------------------------------------------------------------
//
// The database's clock decides when a lease lapses, so the clocks of the Pods
// need not agree.

func (s *Store) Claim(ctx context.Context, workspaceID, appID, installationID, runID, owner string, expiry time.Time) (planeprocessing.Claim, error) {
	// The fence comes from the statement that takes the lease. A later read
	// could already see another holder's.
	rows, err := s.client.QueryContext(ctx, `
		INSERT INTO plane_run_claims AS c (id, owner, fence, expires_at, updated_at)
		VALUES ($1, $2, 1, now() + make_interval(secs => $3), now())
		ON CONFLICT (id) DO UPDATE
		SET owner = excluded.owner, fence = c.fence + 1, expires_at = excluded.expires_at, updated_at = now()
		WHERE c.expires_at IS NULL OR c.expires_at <= now()
		RETURNING fence`,
		planeprocessing.RunKey(workspaceID, appID, installationID, runID), owner, time.Until(expiry).Seconds())
	if err != nil {
		return planeprocessing.Claim{}, fmt.Errorf("claim plane run: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return planeprocessing.Claim{}, fmt.Errorf("claim plane run: %w", err)
		}
		return planeprocessing.Claim{}, planeprocessing.ErrClaimConflict
	}
	var fence int64
	if err := rows.Scan(&fence); err != nil {
		return planeprocessing.Claim{}, fmt.Errorf("claim plane run: %w", err)
	}
	return planeprocessing.Claim{Owner: owner, Revision: fence, Fence: uint64(fence), ExpiresAt: expiry}, nil
}

// held runs an update of a claim that ends in the condition that it is live.
func (s *Store) held(ctx context.Context, set, key string, c planeprocessing.Claim, args ...any) error {
	res, err := s.client.ExecContext(ctx,
		`UPDATE plane_run_claims SET updated_at = now(), `+set+` WHERE id = $1 AND owner = $2 AND fence = $3 AND expires_at > now()`,
		append([]any{key, c.Owner, int64(c.Fence)}, args...)...)
	if err != nil {
		return fmt.Errorf("update plane run claim: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("update plane run claim: %w", err)
	} else if n == 0 {
		return planeprocessing.ErrClaimExpired
	}
	return nil
}

func (s *Store) Renew(ctx context.Context, key string, c planeprocessing.Claim, expiry time.Time) (planeprocessing.Claim, error) {
	if err := s.held(ctx, `expires_at = now() + make_interval(secs => $4)`, key, c, time.Until(expiry).Seconds()); err != nil {
		return planeprocessing.Claim{}, err
	}
	c.ExpiresAt = expiry
	return c, nil
}

func (s *Store) Complete(ctx context.Context, key string, c planeprocessing.Claim) error {
	return s.held(ctx, `owner = '', expires_at = NULL`, key, c)
}
