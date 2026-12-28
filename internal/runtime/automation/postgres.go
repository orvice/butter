// PostgreSQL implementations of the automation DefinitionRepo, RunRepo and
// StepRunRepo.
//
// Two things decide the shape of this code:
//
//   - A definition write is a compare-and-swap on its version. Every writer —
//     Web, Flutter, the system agent and the Workspace MCP — shares the path,
//     so a stale writer must be refused rather than silently win. The version
//     moves in the same statement that reads it, so two concurrent writers
//     cannot both observe the same one and both succeed.
//   - Run retention keys on finished_at, which is null until a run ends. A run
//     that is still RUNNING or WAITING_INPUT therefore never ages out, however
//     long it waits for a person.
package automation

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/ent/automationrun"
	"go.orx.me/apps/butter/internal/ent/automationsteprun"
	enta "go.orx.me/apps/butter/internal/ent/automation"
	"go.orx.me/apps/butter/internal/ent/predicate"
	pg "go.orx.me/apps/butter/internal/postgres"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// RunRetention is how long a finished run and its step runs are kept, matching
// the Telegram processing-record retention (ADR-0009). A run that has not
// finished has no finished_at, so it never expires.
const RunRetention = 30 * 24 * time.Hour

// CleanupTasks are the janitor's work on automations: finished runs and step
// runs older than RunRetention are deleted. Unfinished runs stay.
func CleanupTasks() []pg.CleanupTask {
	return []pg.CleanupTask{
		pg.DeleteWhere("expired automation runs", "automation_runs",
			"finished_at IS NOT NULL AND finished_at < now() - make_interval(secs => $1)", RunRetention.Seconds()),
		pg.DeleteWhere("expired automation step runs", "automation_step_runs",
			"finished_at IS NOT NULL AND finished_at < now() - make_interval(secs => $1)", RunRetention.Seconds()),
	}
}

// DefinitionStore implements DefinitionRepo backed by PostgreSQL.
type DefinitionStore struct {
	client *ent.Client
}

var _ DefinitionRepo = (*DefinitionStore)(nil)

func NewPostgresDefinitionStore(client *ent.Client) *DefinitionStore {
	return &DefinitionStore{client: client}
}

// EnsureIndexes is a no-op: migrations create the schema.
func (s *DefinitionStore) EnsureIndexes(context.Context) error { return nil }

// storedDefinition is a definition with the version kept beside the payload,
// never inside it.
type storedDefinition struct {
	automation *agentsv1.Automation
	version    string
}

func (d storedDefinition) snapshot() *agentsv1.Automation {
	a := proto.Clone(d.automation).(*agentsv1.Automation)
	a.Version = d.version
	return a
}

func decodeDefinition(spec []byte, version string) (storedDefinition, error) {
	a := &agentsv1.Automation{}
	if err := pg.DecodeSpec(spec, a); err != nil {
		return storedDefinition{}, fmt.Errorf("unmarshal automation: %w", err)
	}
	if version == "" {
		version = fmt.Sprintf("%s%x", legacyVersionPrefix, sha256.Sum256(spec))
	}
	return storedDefinition{automation: a, version: version}, nil
}

func (s *DefinitionStore) List(ctx context.Context, workspaceID string) ([]*agentsv1.Automation, error) {
	rows, err := s.client.Automation.Query().
		Where(enta.WorkspaceID(workspaceID)).
		Order(enta.ByName(sql.OrderAsc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list automations: %w", err)
	}
	return snapshots(rows)
}

func (s *DefinitionStore) ListAll(ctx context.Context) ([]*agentsv1.Automation, error) {
	rows, err := s.client.Automation.Query().
		Order(enta.ByWorkspaceID(sql.OrderAsc()), enta.ByName(sql.OrderAsc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list all automations: %w", err)
	}
	return snapshots(rows)
}

func snapshots(rows []*ent.Automation) ([]*agentsv1.Automation, error) {
	out := make([]*agentsv1.Automation, 0, len(rows))
	for _, row := range rows {
		definition, err := decodeDefinition(row.Spec, row.Version)
		if err != nil {
			return nil, err
		}
		out = append(out, definition.snapshot())
	}
	return out, nil
}

func (s *DefinitionStore) get(ctx context.Context, workspaceID, name string) (storedDefinition, error) {
	row, err := s.client.Automation.Query().
		Where(enta.WorkspaceID(workspaceID), enta.Name(name)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return storedDefinition{}, ErrAutomationNotFound
	}
	if err != nil {
		return storedDefinition{}, fmt.Errorf("get automation: %w", err)
	}
	return decodeDefinition(row.Spec, row.Version)
}

func (s *DefinitionStore) Get(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, error) {
	definition, err := s.get(ctx, workspaceID, name)
	if err != nil {
		return nil, err
	}
	return definition.snapshot(), nil
}

func (s *DefinitionStore) GetVersioned(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, string, error) {
	definition, err := s.get(ctx, workspaceID, name)
	if err != nil {
		return nil, "", err
	}
	return definition.snapshot(), definition.version, nil
}

// storedSpec marshals a definition without its version, which lives in its own
// column.
func storedSpec(a *agentsv1.Automation) ([]byte, error) {
	stored := proto.Clone(a).(*agentsv1.Automation)
	stored.Version = ""
	spec, err := pg.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal automation: %w", err)
	}
	return spec, nil
}

func (s *DefinitionStore) Create(ctx context.Context, a *agentsv1.Automation) error {
	spec, err := storedSpec(a)
	if err != nil {
		return err
	}
	create := s.client.Automation.Create().
		SetWorkspaceID(a.GetWorkspaceId()).
		SetName(a.GetName()).
		SetEnabled(a.GetEnabled()).
		SetVersion(uuid.NewString()).
		SetSpec(spec)
	if trigger := a.GetTrigger(); trigger != nil {
		create.SetTriggerType(trigger.GetType().String())
	}
	if ts := a.GetUpdatedAt(); ts != nil {
		create.SetUpdatedAt(ts.AsTime())
	}
	if err := create.Exec(ctx); err != nil {
		if _, ok := pg.UniqueViolation(err); ok {
			return fmt.Errorf("automation %q already exists in workspace %q: %w", a.GetName(), a.GetWorkspaceId(), ErrAutomationAlreadyExists)
		}
		return fmt.Errorf("create automation: %w", err)
	}
	return nil
}

func (s *DefinitionStore) Update(ctx context.Context, a *agentsv1.Automation) error {
	_, err := s.update(ctx, a, "")
	return err
}

func (s *DefinitionStore) UpdateIfVersion(ctx context.Context, a *agentsv1.Automation, expectedVersion string) (string, error) {
	if expectedVersion == "" {
		return "", ErrAutomationVersionConflict
	}
	return s.update(ctx, a, expectedVersion)
}

// update writes the definition when expectedVersion still matches, and answers
// the version it wrote. The predicate is the whole conflict check, so two
// writers that read the same version cannot both succeed.
func (s *DefinitionStore) update(ctx context.Context, a *agentsv1.Automation, expectedVersion string) (string, error) {
	spec, err := storedSpec(a)
	if err != nil {
		return "", err
	}
	version := uuid.NewString()
	update := s.client.Automation.Update().
		Where(enta.WorkspaceID(a.GetWorkspaceId()), enta.Name(a.GetName())).
		SetEnabled(a.GetEnabled()).
		SetVersion(version).
		SetSpec(spec)
	if trigger := a.GetTrigger(); trigger != nil {
		update.SetTriggerType(trigger.GetType().String())
	} else {
		update.SetTriggerType("")
	}
	if ts := a.GetUpdatedAt(); ts != nil {
		update.SetUpdatedAt(ts.AsTime())
	}
	if expectedVersion != "" {
		if prefix, ok := cutPrefix(expectedVersion, legacyVersionPrefix); ok {
			// A legacy definition is matched by its bytes, which is where its
			// version came from.
			current, err := s.get(ctx, a.GetWorkspaceId(), a.GetName())
			if err != nil {
				return "", err
			}
			if current.version != expectedVersion {
				return "", ErrAutomationVersionConflict
			}
			update.Where(enta.Version(prefix))
		} else {
			update.Where(enta.Version(expectedVersion))
		}
	}
	n, err := update.Save(ctx)
	if err != nil {
		return "", fmt.Errorf("update automation: %w", err)
	}
	if n == 0 {
		if expectedVersion != "" {
			return "", ErrAutomationVersionConflict
		}
		return "", ErrAutomationNotFound
	}
	return version, nil
}

// cutPrefix reports whether s starts with prefix and returns the rest.
func cutPrefix(s, prefix string) (string, bool) {
	if len(s) < len(prefix) || s[:len(prefix)] != prefix {
		return s, false
	}
	return s[len(prefix):], true
}

func (s *DefinitionStore) Delete(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, error) {
	definition, err := s.get(ctx, workspaceID, name)
	if err != nil {
		return nil, err
	}
	n, err := s.client.Automation.Delete().
		Where(enta.WorkspaceID(workspaceID), enta.Name(name)).
		Exec(ctx)
	if err != nil {
		return nil, fmt.Errorf("delete automation: %w", err)
	}
	if n == 0 {
		return nil, ErrAutomationNotFound
	}
	return definition.snapshot(), nil
}

// RunStore implements RunRepo backed by PostgreSQL.
type RunStore struct {
	client *ent.Client
}

var _ RunRepo = (*RunStore)(nil)

func NewPostgresRunStore(client *ent.Client) *RunStore { return &RunStore{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *RunStore) EnsureIndexes(context.Context) error { return nil }

func runFromRow(row *ent.AutomationRun) (*agentsv1.AutomationRun, error) {
	run := &agentsv1.AutomationRun{}
	if err := pg.DecodeSpec(row.Spec, run); err != nil {
		return nil, fmt.Errorf("unmarshal automation run %q: %w", row.ID, err)
	}
	run.Id = row.ID
	return run, nil
}

func runsFromRows(rows []*ent.AutomationRun) ([]*agentsv1.AutomationRun, error) {
	out := make([]*agentsv1.AutomationRun, 0, len(rows))
	for _, row := range rows {
		run, err := runFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, nil
}

// Save upserts a run. finished_at follows the run: it is set when the run
// ends and cleared while it is unfinished, which is what keeps the retention
// cleanup away from it.
func (s *RunStore) Save(ctx context.Context, run *agentsv1.AutomationRun) error {
	spec, err := pg.EncodeSpec(run)
	if err != nil {
		return fmt.Errorf("marshal automation run: %w", err)
	}
	started := time.Time{}
	if ts := run.GetStartedAt(); ts != nil {
		started = ts.AsTime()
	}
	create := s.client.AutomationRun.Create().
		SetID(run.GetId()).
		SetWorkspaceID(run.GetWorkspaceId()).
		SetAutomationName(run.GetAutomationName()).
		SetStatus(run.GetStatus().String()).
		SetTriggerType(run.GetTriggerType().String()).
		SetStartedAt(started).
		SetSessionAppName(run.GetSessionAppName()).
		SetSessionUserID(run.GetSessionUserId()).
		SetSessionID(run.GetSessionId()).
		SetSpec(spec)
	if ts := run.GetFinishedAt(); ts != nil {
		create.SetFinishedAt(ts.AsTime())
	}
	err = create.
		OnConflict(sql.ConflictColumns(automationrun.FieldID)).
		UpdateNewValues().
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("save automation run: %w", err)
	}
	return nil
}

func (s *RunStore) Get(ctx context.Context, workspaceID, id string) (*agentsv1.AutomationRun, error) {
	row, err := s.client.AutomationRun.Query().
		Where(automationrun.ID(id), automationrun.WorkspaceID(workspaceID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrRunNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get automation run: %w", err)
	}
	return runFromRow(row)
}

// List pages with the shared (started_at, id) cursor. The comparison is
// millisecond-truncated on both sides, so the token matches what the column
// stores.
func (s *RunStore) List(ctx context.Context, workspaceID, automationName string, pageSize int32, pageToken string) ([]*agentsv1.AutomationRun, string, error) {
	size := clampRunPageSize(pageSize)
	where := []predicate.AutomationRun{automationrun.WorkspaceID(workspaceID)}
	if automationName != "" {
		where = append(where, automationrun.AutomationName(automationName))
	}
	if after, afterID, ok := DecodeRunPageToken(pageToken); ok {
		where = append(where, automationrun.Or(
			automationrun.StartedAtLT(after),
			automationrun.And(automationrun.StartedAt(after), automationrun.IDLT(afterID)),
		))
	}
	rows, err := s.client.AutomationRun.Query().
		Where(where...).
		Order(automationrun.ByStartedAt(sql.OrderDesc()), automationrun.ByID(sql.OrderDesc())).
		Limit(int(size) + 1).
		All(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("list automation runs: %w", err)
	}
	out, err := runsFromRows(rows)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > int(size) {
		out = out[:size]
		last := out[len(out)-1]
		next = EncodeRunPageToken(last.GetStartedAt().AsTime(), last.GetId())
	}
	return out, next, nil
}

// ListByTimeRange returns runs that started in [start, end), oldest first.
func (s *RunStore) ListByTimeRange(ctx context.Context, workspaceID, automationName string, start, end time.Time) ([]*agentsv1.AutomationRun, error) {
	where := []predicate.AutomationRun{
		automationrun.StartedAtGTE(start),
		automationrun.StartedAtLT(end),
	}
	if workspaceID != "" {
		where = append(where, automationrun.WorkspaceID(workspaceID))
	}
	if automationName != "" {
		where = append(where, automationrun.AutomationName(automationName))
	}
	rows, err := s.client.AutomationRun.Query().
		Where(where...).
		Order(automationrun.ByStartedAt(sql.OrderAsc()), automationrun.ByID(sql.OrderAsc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list automation runs by time range: %w", err)
	}
	return runsFromRows(rows)
}

// ListStaleRunning returns RUNNING runs started before the given time, across
// workspaces: their process exited without finalizing them.
func (s *RunStore) ListStaleRunning(ctx context.Context, before time.Time) ([]*agentsv1.AutomationRun, error) {
	rows, err := s.client.AutomationRun.Query().
		Where(
			automationrun.Status(agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_RUNNING.String()),
			automationrun.StartedAtLT(before),
		).
		Order(automationrun.ByID(sql.OrderAsc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list stale automation runs: %w", err)
	}
	return runsFromRows(rows)
}

// ListWaitingBySession finds the WAITING_INPUT runs of one session, across
// workspaces: the resume path knows only the session coordinates.
func (s *RunStore) ListWaitingBySession(ctx context.Context, appName, userID, sessionID string) ([]*agentsv1.AutomationRun, error) {
	rows, err := s.client.AutomationRun.Query().
		Where(
			automationrun.SessionAppName(appName),
			automationrun.SessionUserID(userID),
			automationrun.SessionID(sessionID),
			automationrun.Status(agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_WAITING_INPUT.String()),
		).
		Order(automationrun.ByID(sql.OrderAsc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list waiting automation runs: %w", err)
	}
	return runsFromRows(rows)
}

// StepRunStore implements StepRunRepo backed by PostgreSQL.
type StepRunStore struct {
	client *ent.Client
}

var _ StepRunRepo = (*StepRunStore)(nil)

func NewPostgresStepRunStore(client *ent.Client) *StepRunStore { return &StepRunStore{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *StepRunStore) EnsureIndexes(context.Context) error { return nil }

func stepRunFromRow(row *ent.AutomationStepRun) (*agentsv1.AutomationStepRun, error) {
	stepRun := &agentsv1.AutomationStepRun{}
	if err := pg.DecodeSpec(row.Spec, stepRun); err != nil {
		return nil, fmt.Errorf("unmarshal automation step run %q: %w", row.ID, err)
	}
	stepRun.Id = row.ID
	return stepRun, nil
}

func (s *StepRunStore) Save(ctx context.Context, stepRun *agentsv1.AutomationStepRun) error {
	spec, err := pg.EncodeSpec(stepRun)
	if err != nil {
		return fmt.Errorf("marshal automation step run: %w", err)
	}
	create := s.client.AutomationStepRun.Create().
		SetID(stepRun.GetId()).
		SetWorkspaceID(stepRun.GetWorkspaceId()).
		SetRunID(stepRun.GetRunId()).
		SetAutomationName(stepRun.GetAutomationName()).
		SetStepName(stepRun.GetStepName()).
		SetStepType(stepRun.GetStepType().String()).
		SetStatus(stepRun.GetStatus().String()).
		SetOrder(stepRun.GetOrder()).
		SetSpec(spec)
	if ts := stepRun.GetStartedAt(); ts != nil {
		create.SetStartedAt(ts.AsTime())
	}
	if ts := stepRun.GetFinishedAt(); ts != nil {
		create.SetFinishedAt(ts.AsTime())
	}
	err = create.
		OnConflict(sql.ConflictColumns(automationsteprun.FieldID)).
		UpdateNewValues().
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("save automation step run: %w", err)
	}
	return nil
}

func (s *StepRunStore) Get(ctx context.Context, workspaceID, id string) (*agentsv1.AutomationStepRun, error) {
	row, err := s.client.AutomationStepRun.Query().
		Where(automationsteprun.ID(id), automationsteprun.WorkspaceID(workspaceID)).
		Only(ctx)
	if ent.IsNotFound(err) {
		return nil, ErrStepRunNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get automation step run: %w", err)
	}
	return stepRunFromRow(row)
}

func (s *StepRunStore) ListByRun(ctx context.Context, workspaceID, runID string) ([]*agentsv1.AutomationStepRun, error) {
	rows, err := s.client.AutomationStepRun.Query().
		Where(automationsteprun.WorkspaceID(workspaceID), automationsteprun.RunID(runID)).
		Order(automationsteprun.ByOrder(sql.OrderAsc()), automationsteprun.ByStartedAt(sql.OrderAsc()), automationsteprun.ByID(sql.OrderAsc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list automation step runs: %w", err)
	}
	out := make([]*agentsv1.AutomationStepRun, 0, len(rows))
	for _, row := range rows {
		stepRun, err := stepRunFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, stepRun)
	}
	return out, nil
}
