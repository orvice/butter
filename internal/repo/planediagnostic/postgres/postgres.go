// Package postgres implements plane.DiagnosticStore backed by PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	entdiagnostic "go.orx.me/apps/butter/internal/ent/planediagnostic"
	"go.orx.me/apps/butter/internal/ent/predicate"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/runtime/plane"
)

// Store implements plane.DiagnosticStore backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ plane.DiagnosticStore = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// CleanupTasks are the janitor's work on diagnostics.
func CleanupTasks() []postgres.CleanupTask {
	return []postgres.CleanupTask{postgres.DeleteWhere("expired plane diagnostics", "plane_diagnostics", "expires_at <= now()")}
}

func unexpired() predicate.PlaneDiagnostic {
	return entdiagnostic.Or(entdiagnostic.ExpiresAtIsNil(), entdiagnostic.ExpiresAtGT(time.Now()))
}

func toRecord(row *ent.PlaneDiagnostic) *plane.DiagnosticRecord {
	r := &plane.DiagnosticRecord{
		Key: row.Key, WorkspaceID: row.WorkspaceID, AppID: row.AppID, InstallationID: row.InstallationID,
		RunID: row.RunID, ActivityID: row.ActivityID, WorkflowID: row.WorkflowID,
		Class: plane.FailureClass(row.Class), Summary: row.Summary, Recoverable: row.Recoverable,
		CreatedAt: row.CreatedAt,
	}
	if row.ExpiresAt != nil {
		r.ExpiresAt = *row.ExpiresAt
	}
	return r
}

func (s *Store) Put(ctx context.Context, r *plane.DiagnosticRecord) error {
	if r == nil {
		return errors.New("plane diagnostic record is nil")
	}
	created := r.CreatedAt
	if created.IsZero() {
		created = time.Now()
	}
	create := s.client.PlaneDiagnostic.Create().
		SetWorkspaceID(r.WorkspaceID).SetKey(r.Key).
		SetAppID(r.AppID).SetInstallationID(r.InstallationID).
		SetRunID(r.RunID).SetActivityID(r.ActivityID).SetWorkflowID(r.WorkflowID).
		SetClass(string(r.Class)).SetSummary(r.Summary).SetRecoverable(r.Recoverable).
		SetCreatedAt(created)
	if !r.ExpiresAt.IsZero() {
		create.SetExpiresAt(r.ExpiresAt)
	}
	if err := create.
		OnConflictColumns(entdiagnostic.FieldWorkspaceID, entdiagnostic.FieldKey).
		UpdateNewValues().
		Update(func(u *ent.PlaneDiagnosticUpsert) { u.UpdateExpiresAt() }). // also when it is unset
		Exec(ctx); err != nil {
		return fmt.Errorf("put plane diagnostic: %w", err)
	}
	return nil
}

func (s *Store) Get(ctx context.Context, workspaceID, key string) (*plane.DiagnosticRecord, error) {
	row, err := s.client.PlaneDiagnostic.Query().
		Where(entdiagnostic.WorkspaceID(workspaceID), entdiagnostic.Key(key), unexpired()).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, plane.ErrDiagnosticNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get plane diagnostic: %w", err)
	}
	return toRecord(row), nil
}

func (s *Store) List(ctx context.Context, workspaceID, appID string) ([]*plane.DiagnosticRecord, error) {
	query := s.client.PlaneDiagnostic.Query().Where(entdiagnostic.WorkspaceID(workspaceID), unexpired())
	if appID != "" {
		query.Where(entdiagnostic.AppID(appID))
	}
	rows, err := query.
		Order(entdiagnostic.ByCreatedAt(sql.OrderDesc()), entdiagnostic.ByKey()).
		Limit(plane.DiagnosticHistoryLimit).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plane diagnostics: %w", err)
	}
	out := make([]*plane.DiagnosticRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRecord(row))
	}
	return out, nil
}
