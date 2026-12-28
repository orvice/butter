// Package postgres implements planeprogress.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	stdsql "database/sql"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	entprogress "go.orx.me/apps/butter/internal/ent/planeprogress"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

// Store implements planeprogress.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ planeprogress.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// CleanupTasks are the janitor's work on progress: that of runs without a
// change for retention is deleted. Zero retention keeps all.
func CleanupTasks(retention time.Duration) []postgres.CleanupTask {
	if retention <= 0 {
		return nil
	}
	return []postgres.CleanupTask{postgres.DeleteWhere("expired plane progress", "plane_progress",
		`updated_at < now() - make_interval(secs => $1)`, retention.Seconds())}
}

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func (s *Store) EmitProgress(ctx context.Context, e *plane.Event, p plane.ProgressEvent) error {
	if e == nil {
		return planeprogress.ErrNoEvent
	}
	err := s.client.PlaneProgress.Create().
		SetWorkspaceID(e.WorkspaceID).SetKey(p.Key).
		SetAppID(e.AppID).SetInstallationID(e.InstallationID).SetRunID(e.AgentRunID).SetActivityID(e.ActivityID).
		SetWorkflowID(p.WorkflowID).SetDeliveryID(p.DeliveryID).
		SetSequence(p.Sequence).SetState(string(p.State)).SetError(p.Error).SetUpdatedAt(postgres.Now()).
		OnConflict(
			sql.ConflictColumns(entprogress.FieldWorkspaceID, entprogress.FieldKey),
			sql.UpdateWhere(sql.ExprP("plane_progress.sequence < excluded.sequence")),
		).
		UpdateNewValues().
		Exec(ctx)
	if errors.Is(err, stdsql.ErrNoRows) {
		return nil // the stored event is as late or later
	}
	if err != nil {
		return fmt.Errorf("store plane progress: %w", err)
	}
	return nil
}

func (s *Store) List(ctx context.Context, q planeprogress.Query) ([]planeprogress.Record, error) {
	query := s.client.PlaneProgress.Query().
		Where(entprogress.WorkspaceID(q.WorkspaceID)).
		Order(entprogress.ByUpdatedAt(sql.OrderDesc()), entprogress.BySequence(sql.OrderDesc()))
	if q.AppID != "" {
		query.Where(entprogress.AppID(q.AppID))
	}
	if q.InstallationID != "" {
		query.Where(entprogress.InstallationID(q.InstallationID))
	}
	if q.RunID != "" {
		query.Where(entprogress.RunID(q.RunID))
	}
	if q.ActivityID != "" {
		query.Where(entprogress.ActivityID(q.ActivityID))
	}
	if q.Limit > 0 {
		query.Limit(q.Limit)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane progress: %w", err)
	}
	out := make([]planeprogress.Record, 0, len(rows))
	for _, r := range rows {
		out = append(out, planeprogress.Record{
			Key: r.Key, WorkspaceID: r.WorkspaceID, AppID: r.AppID, InstallationID: r.InstallationID, RunID: r.RunID,
			ActivityID: r.ActivityID, WorkflowID: r.WorkflowID, DeliveryID: r.DeliveryID, State: r.State, Error: r.Error,
			Sequence: r.Sequence, UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}
