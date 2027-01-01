// Package postgres implements the automation repositories backed by PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/ent"
	entdef "go.orx.me/apps/butter/internal/ent/automation"
	entrun "go.orx.me/apps/butter/internal/ent/automationrun"
	entstep "go.orx.me/apps/butter/internal/ent/automationsteprun"
	"go.orx.me/apps/butter/internal/postgres"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	"go.orx.me/apps/butter/internal/runtime/automation"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// CleanupTasks are the janitor's work on runs: those that ended are deleted
// after automation.RunRetention, together with their steps. Runs that still wait
// for an answer are kept.
func CleanupTasks() []postgres.CleanupTask {
	return []postgres.CleanupTask{postgres.DeleteWhere("expired automation runs", "automation_runs",
		`finished_at < now() - make_interval(secs => $1)`, automation.RunRetention.Seconds())}
}

// --- Definitions -----------------------------------------------------------

// DefinitionRepo implements automation.DefinitionRepo.
type DefinitionRepo struct {
	client *ent.Client
}

var _ automation.DefinitionRepo = (*DefinitionRepo)(nil)

func NewDefinitionRepo(client *ent.Client) *DefinitionRepo { return &DefinitionRepo{client: client} }

func decodeDefinition(row *ent.Automation) (*agentsv1.Automation, error) {
	a := &agentsv1.Automation{}
	if err := postgres.DecodeSpec(row.Spec, a); err != nil {
		return nil, fmt.Errorf("unmarshal automation %q: %w", row.Name, err)
	}
	a.Version = row.Version
	return a, nil
}

func encodeDefinition(a *agentsv1.Automation) ([]byte, error) {
	stored := proto.Clone(a).(*agentsv1.Automation)
	stored.Version = ""
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal automation %q: %w", a.GetName(), err)
	}
	return spec, nil
}

func listDefinitions(ctx context.Context, query *ent.AutomationQuery) ([]*agentsv1.Automation, error) {
	rows, err := query.Order(entdef.ByWorkspaceID(), entdef.ByName()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list automations: %w", err)
	}
	out := make([]*agentsv1.Automation, 0, len(rows))
	for _, row := range rows {
		a, err := decodeDefinition(row)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (r *DefinitionRepo) List(ctx context.Context, workspaceID string) ([]*agentsv1.Automation, error) {
	return listDefinitions(ctx, r.client.Automation.Query().Where(entdef.WorkspaceID(workspaceID)))
}

func (r *DefinitionRepo) ListAll(ctx context.Context) ([]*agentsv1.Automation, error) {
	return listDefinitions(ctx, r.client.Automation.Query())
}

func getDefinition(ctx context.Context, query *ent.AutomationQuery, workspaceID, name string) (*ent.Automation, error) {
	row, err := query.Where(entdef.WorkspaceID(workspaceID), entdef.Name(name)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, automation.ErrAutomationNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get automation: %w", err)
	}
	return row, nil
}

func (r *DefinitionRepo) GetVersioned(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, string, error) {
	row, err := getDefinition(ctx, r.client.Automation.Query(), workspaceID, name)
	if err != nil {
		return nil, "", err
	}
	a, err := decodeDefinition(row)
	return a, row.Version, err
}

func (r *DefinitionRepo) Get(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, error) {
	a, _, err := r.GetVersioned(ctx, workspaceID, name)
	return a, err
}

func (r *DefinitionRepo) Create(ctx context.Context, a *agentsv1.Automation) error {
	spec, err := encodeDefinition(a)
	if err != nil {
		return err
	}
	workspaceID := a.GetWorkspaceId()
	err = postgres.WithTx(ctx, r.client, func(tx *ent.Tx) error {
		if err := tx.Automation.Create().
			SetWorkspaceID(workspaceID).SetName(a.GetName()).SetVersion(uuid.NewString()).SetSpec(spec).
			Exec(ctx); err != nil {
			return err
		}
		return quotapostgres.Check(ctx, tx, workspaceID, agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS, workspaceID,
			tx.Automation.Query().Where(entdef.WorkspaceID(workspaceID)).Count)
	})
	if _, dup := postgres.UniqueViolation(err); dup {
		return fmt.Errorf("automation %q already exists in workspace %q: %w", a.GetName(), a.GetWorkspaceId(), automation.ErrAutomationAlreadyExists)
	}
	if err != nil {
		return fmt.Errorf("create automation: %w", err)
	}
	return nil
}

func (r *DefinitionRepo) Count(ctx context.Context, workspaceID string) (map[string]int64, error) {
	return postgres.CountByWorkspace(ctx, r.client, "automations", "true", workspaceID)
}

func (r *DefinitionRepo) update(ctx context.Context, a *agentsv1.Automation, change *ent.AutomationUpdate) (string, bool, error) {
	spec, err := encodeDefinition(a)
	if err != nil {
		return "", false, err
	}
	version := uuid.NewString()
	n, err := change.Where(entdef.WorkspaceID(a.GetWorkspaceId()), entdef.Name(a.GetName())).SetVersion(version).SetSpec(spec).Save(ctx)
	if err != nil {
		return "", false, fmt.Errorf("update automation: %w", err)
	}
	return version, n > 0, nil
}

func (r *DefinitionRepo) Update(ctx context.Context, a *agentsv1.Automation) error {
	_, ok, err := r.update(ctx, a, r.client.Automation.Update())
	if err == nil && !ok {
		err = automation.ErrAutomationNotFound
	}
	return err
}

func (r *DefinitionRepo) UpdateIfVersion(ctx context.Context, a *agentsv1.Automation, expectedVersion string) (string, error) {
	version, ok, err := r.update(ctx, a, r.client.Automation.Update().Where(entdef.Version(expectedVersion)))
	if err != nil {
		return "", err
	}
	if !ok {
		if _, err := getDefinition(ctx, r.client.Automation.Query(), a.GetWorkspaceId(), a.GetName()); err != nil {
			return "", err
		}
		return "", automation.ErrAutomationVersionConflict
	}
	return version, nil
}

func (r *DefinitionRepo) Delete(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, error) {
	var deleted *agentsv1.Automation
	err := postgres.WithTx(ctx, r.client, func(tx *ent.Tx) error {
		row, err := getDefinition(ctx, tx.Automation.Query().ForUpdate(), workspaceID, name)
		if err != nil {
			return err
		}
		if deleted, err = decodeDefinition(row); err != nil {
			return err
		}
		if err := tx.Automation.DeleteOne(row).Exec(ctx); err != nil {
			return fmt.Errorf("delete automation: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return deleted, nil
}

// --- Runs ------------------------------------------------------------------

// RunRepo implements automation.RunRepo.
type RunRepo struct {
	client *ent.Client
}

var _ automation.RunRepo = (*RunRepo)(nil)

func NewRunRepo(client *ent.Client) *RunRepo { return &RunRepo{client: client} }

func millis(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

func decodeRun(row *ent.AutomationRun) (*agentsv1.AutomationRun, error) {
	run := &agentsv1.AutomationRun{}
	if err := postgres.DecodeSpec(row.Spec, run); err != nil {
		return nil, fmt.Errorf("unmarshal automation run %q: %w", row.ID, err)
	}
	return run, nil
}

func (r *RunRepo) Save(ctx context.Context, run *agentsv1.AutomationRun) error {
	spec, err := postgres.EncodeSpec(run)
	if err != nil {
		return fmt.Errorf("marshal automation run %q: %w", run.GetId(), err)
	}
	create := r.client.AutomationRun.Create().
		SetID(run.GetId()).SetWorkspaceID(run.GetWorkspaceId()).SetAutomationName(run.GetAutomationName()).
		SetStatus(int32(run.GetStatus())).SetStartedAt(millis(run.GetStartedAt().AsTime())).
		SetSessionAppName(run.GetSessionAppName()).SetSessionUserID(run.GetSessionUserId()).SetSessionID(run.GetSessionId()).
		SetSpec(spec)
	if run.GetFinishedAt() != nil {
		create.SetFinishedAt(run.GetFinishedAt().AsTime())
	}
	err = create.
		OnConflictColumns(entrun.FieldID).
		Update(func(u *ent.AutomationRunUpsert) {
			u.UpdateAutomationName().UpdateStatus().UpdateStartedAt().UpdateFinishedAt().
				UpdateSessionAppName().UpdateSessionUserID().UpdateSessionID().UpdateSpec()
		}).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("save automation run: %w", err)
	}
	return nil
}

func (r *RunRepo) Get(ctx context.Context, workspaceID, id string) (*agentsv1.AutomationRun, error) {
	row, err := r.client.AutomationRun.Query().Where(entrun.ID(id), entrun.WorkspaceID(workspaceID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, automation.ErrRunNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get automation run: %w", err)
	}
	return decodeRun(row)
}

func listRuns(ctx context.Context, query *ent.AutomationRunQuery) ([]*agentsv1.AutomationRun, error) {
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list automation runs: %w", err)
	}
	out := make([]*agentsv1.AutomationRun, 0, len(rows))
	for _, row := range rows {
		run, err := decodeRun(row)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, nil
}

func (r *RunRepo) List(ctx context.Context, workspaceID, automationName string, pageSize int32, pageToken string) ([]*agentsv1.AutomationRun, string, error) {
	size := int(automation.ClampRunPageSize(pageSize))
	query := r.client.AutomationRun.Query().
		Where(entrun.WorkspaceID(workspaceID)).
		Order(entrun.ByStartedAt(sql.OrderDesc()), entrun.ByID(sql.OrderDesc())).
		Limit(size + 1)
	if automationName != "" {
		query.Where(entrun.AutomationName(automationName))
	}
	if after, afterID, ok := automation.DecodeRunPageToken(pageToken); ok {
		// The first condition says nothing new, but lets the index skip ahead.
		query.Where(entrun.StartedAtLTE(after), entrun.Or(entrun.StartedAtLT(after), entrun.IDLT(afterID)))
	}
	out, err := listRuns(ctx, query)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > size {
		out = out[:size]
		last := out[size-1]
		next = automation.EncodeRunPageToken(last.GetStartedAt().AsTime(), last.GetId())
	}
	return out, next, nil
}

func (r *RunRepo) ListByTimeRange(ctx context.Context, workspaceID, automationName string, start, end time.Time) ([]*agentsv1.AutomationRun, error) {
	query := r.client.AutomationRun.Query().
		Where(entrun.StartedAtGTE(millis(start)), entrun.StartedAtLT(millis(end))).
		Order(entrun.ByStartedAt(), entrun.ByID())
	if workspaceID != "" {
		query.Where(entrun.WorkspaceID(workspaceID))
	}
	if automationName != "" {
		query.Where(entrun.AutomationName(automationName))
	}
	return listRuns(ctx, query)
}

func (r *RunRepo) ListStaleRunning(ctx context.Context, before time.Time) ([]*agentsv1.AutomationRun, error) {
	return listRuns(ctx, r.client.AutomationRun.Query().
		Where(entrun.Status(int32(agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING)), entrun.StartedAtLT(before)).
		Order(entrun.ByID()))
}

func (r *RunRepo) ListWaitingBySession(ctx context.Context, appName, userID, sessionID string) ([]*agentsv1.AutomationRun, error) {
	return listRuns(ctx, r.client.AutomationRun.Query().
		Where(
			entrun.SessionID(sessionID), entrun.SessionAppName(appName), entrun.SessionUserID(userID),
			entrun.Status(int32(agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT)),
		).
		Order(entrun.ByID()))
}

// --- Steps -----------------------------------------------------------------

// StepRunRepo implements automation.StepRunRepo. A step needs its run to be
// saved first, and is deleted with it.
type StepRunRepo struct {
	client *ent.Client
}

var _ automation.StepRunRepo = (*StepRunRepo)(nil)

func NewStepRunRepo(client *ent.Client) *StepRunRepo { return &StepRunRepo{client: client} }

func decodeStep(row *ent.AutomationStepRun) (*agentsv1.AutomationStepRun, error) {
	step := &agentsv1.AutomationStepRun{}
	if err := postgres.DecodeSpec(row.Spec, step); err != nil {
		return nil, fmt.Errorf("unmarshal automation step run %q: %w", row.ID, err)
	}
	return step, nil
}

func (r *StepRunRepo) Save(ctx context.Context, step *agentsv1.AutomationStepRun) error {
	spec, err := postgres.EncodeSpec(step)
	if err != nil {
		return fmt.Errorf("marshal automation step run %q: %w", step.GetId(), err)
	}
	err = r.client.AutomationStepRun.Create().
		SetID(step.GetId()).SetWorkspaceID(step.GetWorkspaceId()).SetRunID(step.GetRunId()).
		SetStepOrder(step.GetOrder()).SetStartedAt(step.GetStartedAt().AsTime()).SetSpec(spec).
		OnConflictColumns(entstep.FieldID).
		Update(func(u *ent.AutomationStepRunUpsert) { u.UpdateStepOrder().UpdateStartedAt().UpdateSpec() }).
		Exec(ctx)
	if postgres.ForeignKeyViolation(err) {
		err = errors.Join(automation.ErrRunNotFound, err)
	}
	if err != nil {
		return fmt.Errorf("save automation step run: %w", err)
	}
	return nil
}

func (r *StepRunRepo) Get(ctx context.Context, workspaceID, id string) (*agentsv1.AutomationStepRun, error) {
	row, err := r.client.AutomationStepRun.Query().Where(entstep.ID(id), entstep.WorkspaceID(workspaceID)).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, automation.ErrStepRunNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get automation step run: %w", err)
	}
	return decodeStep(row)
}

func (r *StepRunRepo) ListByRun(ctx context.Context, workspaceID, runID string) ([]*agentsv1.AutomationStepRun, error) {
	rows, err := r.client.AutomationStepRun.Query().
		Where(entstep.RunID(runID), entstep.WorkspaceID(workspaceID)).
		Order(entstep.ByStepOrder(), entstep.ByStartedAt(), entstep.ByID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list automation step runs: %w", err)
	}
	out := make([]*agentsv1.AutomationStepRun, 0, len(rows))
	for _, row := range rows {
		step, err := decodeStep(row)
		if err != nil {
			return nil, err
		}
		out = append(out, step)
	}
	return out, nil
}
