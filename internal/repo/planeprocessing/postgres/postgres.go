// Package postgres implements planeprocessing.Repository and
// planeprocessing.ClaimRepository backed by PostgreSQL.
//
// Two guarantees shape the code:
//
//   - A run has one execution lease. Claiming it is a conditional update that
//     bumps a revision and a fence in one statement, so two Pods claiming one
//     run cannot both win, and a holder can always tell its lease from a later
//     one by the fence it was handed.
//   - A projection never moves backwards. Projections merge into the stored
//     record under a revision compare-and-swap, so a late observer whose merge
//     lost the race retries against what the winner wrote instead of
//     overwriting it.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/ent/predicate"
	entclaim "go.orx.me/apps/butter/internal/ent/planerunclaim"
	entrecord "go.orx.me/apps/butter/internal/ent/planeprocessingrecord"
	pg "go.orx.me/apps/butter/internal/postgres"
	planeprocessing "go.orx.me/apps/butter/internal/repo/planeprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// projectionAttempts bounds the compare-and-swap retries of one projection.
// Each retry lost to another writer, so a handful is plenty.
const projectionAttempts = 16

// Store implements the Plane worker's durable stores backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var (
	_ planeprocessing.RuntimeRepository = (*Store)(nil)
	_ planeprocessing.ClaimRepository   = (*Store)(nil)
)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func recordKey(workspaceID, appID, installationID, runID, activityID, action string) string {
	return workspaceID + ":" + appID + ":" + installationID + ":" + runID + ":" + activityID + ":" + action
}

func runKey(workspaceID, appID, installationID, runID string) string {
	return workspaceID + ":" + appID + ":" + installationID + ":" + runID
}

func decodeRecord(row *ent.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error) {
	record := &agentsv1.PlaneProcessingRecord{}
	if err := pg.DecodeSpec(row.Spec, record); err != nil {
		return nil, fmt.Errorf("unmarshal plane processing record %q: %w", row.ID, err)
	}
	record.Id = row.ID
	return record, nil
}

// Create stores a new processing record. A duplicate business key is
// ErrDuplicate, decided by the unique index.
func (s *Store) Create(ctx context.Context, record *agentsv1.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error) {
	stored := planeprocessing.Normalize(record)
	spec, err := pg.EncodeSpec(stored)
	if err != nil {
		return nil, err
	}
	received := time.Now().UTC()
	if ts := stored.GetReceivedAt(); ts != nil {
		received = ts.AsTime()
	}
	updated := time.Now().UTC()
	if ts := stored.GetUpdatedAt(); ts != nil {
		updated = ts.AsTime()
	}
	err = s.client.PlaneProcessingRecord.Create().
		SetID(stored.GetId()).
		SetWorkspaceID(stored.GetWorkspaceId()).
		SetAppID(stored.GetAppId()).
		SetInstallationID(stored.GetInstallationId()).
		SetRunID(stored.GetRunId()).
		SetActivityID(stored.GetActivityId()).
		SetEventAction(stored.GetEventAction()).
		SetKey(recordKey(stored.GetWorkspaceId(), stored.GetAppId(), stored.GetInstallationId(), stored.GetRunId(), stored.GetActivityId(), stored.GetEventAction())).
		SetStatus(stored.GetStatus().String()).
		SetFailureReason(stored.GetFailureReason()).
		SetReceivedAt(received).
		SetUpdatedAt(updated).
		SetSpec(spec).
		Exec(ctx)
	if _, ok := pg.UniqueViolation(err); ok {
		return nil, planeprocessing.ErrDuplicate
	}
	if err != nil {
		return nil, fmt.Errorf("create plane processing record: %w", err)
	}
	return stored, nil
}

// recordByEvent finds the record a projection refers to. It matches the
// business key and, as the Mongo store did, the legacy key without the
// workspace and App prefixes.
func (s *Store) recordByEvent(ctx context.Context, record *agentsv1.PlaneProcessingRecord) (*ent.PlaneProcessingRecord, error) {
	keys := []string{
		recordKey(record.GetWorkspaceId(), record.GetAppId(), record.GetInstallationId(), record.GetRunId(), record.GetActivityId(), record.GetEventAction()),
		record.GetInstallationId() + ":" + record.GetRunId() + ":" + record.GetActivityId() + ":" + record.GetEventAction(),
	}
	row, err := s.client.PlaneProcessingRecord.Query().
		Where(
			entrecord.WorkspaceID(record.GetWorkspaceId()),
			entrecord.AppID(record.GetAppId()),
			entrecord.KeyIn(keys...),
		).
		Order(entrecord.ByID(sql.OrderAsc())).
		First(ctx)
	if ent.IsNotFound(err) {
		return nil, planeprocessing.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read plane processing record: %w", err)
	}
	return row, nil
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.PlaneProcessingRecord, error) {
	row, err := s.client.PlaneProcessingRecord.Query().
		Where(entrecord.ID(id), entrecord.WorkspaceID(workspaceID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, planeprocessing.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get plane processing record: %w", err)
	}
	return decodeRecord(row)
}

func (s *Store) FindByEvent(ctx context.Context, record *agentsv1.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error) {
	row, err := s.recordByEvent(ctx, record)
	if err != nil {
		return nil, err
	}
	return decodeRecord(row)
}

func (s *Store) List(ctx context.Context, filter planeprocessing.Filter) ([]*agentsv1.PlaneProcessingRecord, error) {
	where := []predicate.PlaneProcessingRecord{}
	if filter.WorkspaceID != "" {
		where = append(where, entrecord.WorkspaceID(filter.WorkspaceID))
	}
	if filter.AppID != "" {
		where = append(where, entrecord.AppID(filter.AppID))
	}
	if filter.Status != agentsv1.PlaneProcessingStatus_PLANE_PROCESSING_STATUS_UNSPECIFIED {
		where = append(where, entrecord.Status(filter.Status.String()))
	}
	query := s.client.PlaneProcessingRecord.Query().
		Where(where...).
		Order(entrecord.ByReceivedAt(sql.OrderDesc()), entrecord.ByID(sql.OrderDesc()))
	if filter.Limit > 0 {
		query.Limit(filter.Limit)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane processing records: %w", err)
	}
	out := make([]*agentsv1.PlaneProcessingRecord, 0, len(rows))
	for _, row := range rows {
		record, err := decodeRecord(row)
		if err != nil {
			return nil, err
		}
		out = append(out, record)
	}
	return out, nil
}

// UpdateStatus rewrites the status of the record an event projects onto.
func (s *Store) UpdateStatus(ctx context.Context, ws, app, installation, run, activity, action string, status agentsv1.PlaneProcessingStatus, failure string) error {
	current, err := s.FindByEvent(ctx, &agentsv1.PlaneProcessingRecord{
		WorkspaceId: ws, AppId: app, InstallationId: installation, RunId: run, ActivityId: activity, EventAction: action,
	})
	if err != nil {
		return err
	}
	current.Status, current.FailureReason = status, failure
	return s.Project(ctx, current)
}

// Project merges one observation into the stored record under a revision
// compare-and-swap. The merge decides what the observation may change; the
// revision decides whether it may be written at all. A lost swap re-reads what
// the winner stored and merges again, so a late observer is folded in rather
// than dropped.
func (s *Store) Project(ctx context.Context, record *agentsv1.PlaneProcessingRecord) error {
	for attempt := 0; attempt < projectionAttempts; attempt++ {
		row, err := s.recordByEvent(ctx, record)
		if errors.Is(err, planeprocessing.ErrNotFound) {
			if _, err := s.Create(ctx, record); errors.Is(err, planeprocessing.ErrDuplicate) {
				continue // another writer inserted it; merge into that
			}
			return err
		}
		if err != nil {
			return err
		}
		stored, err := decodeRecord(row)
		if err != nil {
			return err
		}
		merged := planeprocessing.MergeProjection(stored, record)
		spec, err := pg.EncodeSpec(merged)
		if err != nil {
			return err
		}
		updated := time.Now().UTC()
		if ts := merged.GetUpdatedAt(); ts != nil {
			updated = ts.AsTime()
		}
		// The revision it read is the token: a concurrent projection bumps it,
		// so only one of them can match.
		n, err := s.client.PlaneProcessingRecord.Update().
			Where(entrecord.ID(row.ID), entrecord.ProjectionRevision(row.ProjectionRevision)).
			SetStatus(merged.GetStatus().String()).
			SetFailureReason(merged.GetFailureReason()).
			SetUpdatedAt(updated).
			SetProjectionRevision(row.ProjectionRevision + 1).
			SetSpec(spec).
			Save(ctx)
		if err != nil {
			return fmt.Errorf("project plane processing record: %w", err)
		}
		if n == 1 {
			return nil
		}
	}
	return errors.New("plane processing projection contention")
}

// Claim takes the execution lease of one run. It is one atomic statement:
// insert the lease when the run has none, otherwise take it over only when the
// lease already lapsed, bumping the revision and the fence together. A live
// lease returns no row, so the loser learns it lost instead of being handed
// the same fence twice.
func (s *Store) Claim(ctx context.Context, ws, app, installation, run, owner string, expiry time.Time) (planeprocessing.Claim, error) {
	key := runKey(ws, app, installation, run)
	rows, err := s.client.QueryContext(ctx, `
		INSERT INTO plane_run_claims (id, workspace_id, app_id, owner, revision, fence, expires_at)
		VALUES ($1, $2, $3, $4, 1, 1, $5)
		ON CONFLICT (id) DO UPDATE
		SET owner = EXCLUDED.owner,
		    revision = plane_run_claims.revision + 1,
		    fence = plane_run_claims.fence + 1,
		    expires_at = EXCLUDED.expires_at
		WHERE plane_run_claims.expires_at IS NULL OR plane_run_claims.expires_at <= now()
		RETURNING revision, fence, expires_at`, key, ws, app, owner, expiry)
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
	claim := planeprocessing.Claim{Owner: owner}
	if err := rows.Scan(&claim.Revision, &claim.Fence, &claim.ExpiresAt); err != nil {
		return planeprocessing.Claim{}, fmt.Errorf("claim plane run: %w", err)
	}
	return claim, nil
}

// Renew extends a lease only while the caller still holds the same fence and
// the lease has not lapsed.
func (s *Store) Renew(ctx context.Context, key string, claim planeprocessing.Claim, expiry time.Time) (planeprocessing.Claim, error) {
	n, err := s.client.PlaneRunClaim.Update().
		Where(
			entclaim.ID(key),
			entclaim.Owner(claim.Owner),
			entclaim.Revision(claim.Revision),
			entclaim.Fence(claim.Fence),
			entclaim.ExpiresAtGT(time.Now()),
		).
		SetExpiresAt(expiry).
		Save(ctx)
	if err != nil {
		return planeprocessing.Claim{}, fmt.Errorf("renew plane run claim: %w", err)
	}
	if n == 0 {
		return planeprocessing.Claim{}, planeprocessing.ErrClaimExpired
	}
	claim.ExpiresAt = expiry
	return claim, nil
}

// Complete gives the lease up, but only for the holder that still owns it.
func (s *Store) Complete(ctx context.Context, key string, claim planeprocessing.Claim) error {
	n, err := s.client.PlaneRunClaim.Update().
		Where(
			entclaim.ID(key),
			entclaim.Owner(claim.Owner),
			entclaim.Revision(claim.Revision),
			entclaim.Fence(claim.Fence),
			entclaim.ExpiresAtGT(time.Now()),
		).
		SetOwner("").
		ClearExpiresAt().
		Save(ctx)
	if err != nil {
		return fmt.Errorf("complete plane run claim: %w", err)
	}
	if n == 0 {
		return planeprocessing.ErrClaimExpired
	}
	return nil
}

// ReclaimExpired takes over a lapsed lease. It is the same statement as Claim:
// the lapsed lease is the only state a claim may take over.
func (s *Store) ReclaimExpired(ctx context.Context, ws, app, installation, run, owner string, expiry time.Time) (planeprocessing.Claim, error) {
	return s.Claim(ctx, ws, app, installation, run, owner, expiry)
}

// RecoverExpired frees every lapsed lease, so a run whose holder died is
// claimable again.
func (s *Store) RecoverExpired(ctx context.Context, now time.Time) error {
	_, err := s.client.PlaneRunClaim.Update().
		Where(entclaim.ExpiresAtNotNil(), entclaim.ExpiresAtLTE(now)).
		SetOwner("").
		ClearExpiresAt().
		Save(ctx)
	if err != nil {
		return fmt.Errorf("recover expired plane run claims: %w", err)
	}
	return nil
}
