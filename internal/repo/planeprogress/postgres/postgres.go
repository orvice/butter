// Package postgres implements planeprogress.Repository backed by PostgreSQL.
//
// A progress report is applied only when it is newer than what is stored: the
// sequence travels in the predicate, so an out-of-order report leaves the row
// alone instead of moving the run backwards. Rows age out on their own
// schedule, which is what keeps a finished run's progress from accumulating
// forever.
package postgres

import (
	"context"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/ent/predicate"
	entprogress "go.orx.me/apps/butter/internal/ent/planeprogress"
	pg "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/planeprogress"
	plane "go.orx.me/apps/butter/internal/runtime/plane"
)

// Retention is how long a progress row survives its last update. Progress is
// an operator's window into what a run is doing, not history: the Invocation
// record is the durable account of the run.
const Retention = 30 * 24 * time.Hour

// Store implements planeprogress.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ planeprogress.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

// CleanupTasks are the janitor's work on progress: rows untouched for longer
// than Retention are deleted.
func CleanupTasks() []pg.CleanupTask {
	return []pg.CleanupTask{pg.DeleteWhere("expired plane progress", "plane_progress",
		"updated_at < now() - make_interval(secs => $1)", Retention.Seconds())}
}

// EmitProgress records one progress report. A new key is created; an existing
// one is replaced only by a report whose sequence is higher, so two Pods
// reporting one run never step on each other and an out-of-order report leaves
// the record alone.
func (s *Store) EmitProgress(ctx context.Context, e *plane.Event, p plane.ProgressEvent) error {
	if e == nil {
		return planeprogress.ErrNoEvent
	}
	now := time.Now().UTC()
	// One statement: insert the first report, otherwise move the row forward
	// only when the report is newer. A stale report changes nothing and is
	// still a success.
	if _, err := s.client.ExecContext(ctx, `
		INSERT INTO plane_progress
			(key, workspace_id, app_id, installation_id, run_id, activity_id, workflow_id, delivery_id, sequence, state, error, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (key) DO UPDATE
		SET sequence = EXCLUDED.sequence,
		    state = EXCLUDED.state,
		    error = EXCLUDED.error,
		    workflow_id = EXCLUDED.workflow_id,
		    delivery_id = EXCLUDED.delivery_id,
		    updated_at = EXCLUDED.updated_at
		WHERE plane_progress.workspace_id = EXCLUDED.workspace_id
		  AND plane_progress.sequence < EXCLUDED.sequence`,
		p.Key, e.WorkspaceID, e.AppID, e.InstallationID, e.AgentRunID, e.ActivityID,
		p.WorkflowID, p.DeliveryID, p.Sequence, string(p.State), p.Error, now,
	); err != nil {
		return fmt.Errorf("emit plane progress: %w", err)
	}
	return nil
}

// List returns the matching rows, most recently updated first.
func (s *Store) List(ctx context.Context, q planeprogress.Query) ([]planeprogress.Record, error) {
	where := []predicate.PlaneProgress{entprogress.WorkspaceID(q.WorkspaceID)}
	for _, f := range []struct {
		value string
		match func(string) predicate.PlaneProgress
	}{
		{q.AppID, entprogress.AppID},
		{q.InstallationID, entprogress.InstallationID},
		{q.RunID, entprogress.RunID},
		{q.ActivityID, entprogress.ActivityID},
	} {
		if f.value != "" {
			where = append(where, f.match(f.value))
		}
	}
	query := s.client.PlaneProgress.Query().
		Where(where...).
		Order(entprogress.ByUpdatedAt(sql.OrderDesc()), entprogress.BySequence(sql.OrderDesc()))
	if q.Limit > 0 {
		query.Limit(q.Limit)
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane progress: %w", err)
	}
	out := make([]planeprogress.Record, 0, len(rows))
	for _, row := range rows {
		out = append(out, planeprogress.Record{
			Key: row.Key, WorkspaceID: row.WorkspaceID, AppID: row.AppID, InstallationID: row.InstallationID,
			RunID: row.RunID, ActivityID: row.ActivityID, WorkflowID: row.WorkflowID, DeliveryID: row.DeliveryID,
			Sequence: row.Sequence, State: row.State, Error: row.Error, UpdatedAt: row.UpdatedAt,
		})
	}
	return out, nil
}
