package automation

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var (
	ErrAutomationNotFound        = errors.New("automation not found")
	ErrAutomationAlreadyExists   = errors.New("automation already exists")
	ErrAutomationVersionConflict = errors.New("automation changed; read it again and retry")
	ErrRunNotFound               = errors.New("automation run not found")
	ErrStepRunNotFound           = errors.New("automation step run not found")
)

// RunRetention is how long finished runs and their steps are kept (30 days,
// matching the Telegram processing-record retention, ADR-0009). Unfinished runs,
// RUNNING and WAITING_INPUT, are never deleted.
const RunRetention = 30 * 24 * time.Hour

// DefinitionRepo persists workspace-scoped automation definitions.
type DefinitionRepo interface {
	List(ctx context.Context, workspaceID string) ([]*agentsv1.Automation, error)
	ListAll(ctx context.Context) ([]*agentsv1.Automation, error)
	Get(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, error)
	GetVersioned(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, string, error)
	// Create returns ErrAutomationAlreadyExists if the name is taken, and
	// otherwise a *quota.ExceededError if the workspace has as many automations as
	// it may have.
	Create(ctx context.Context, automation *agentsv1.Automation) error
	Update(ctx context.Context, automation *agentsv1.Automation) error
	// UpdateIfVersion updates the definition while it has the given version,
	// and returns the new one. Otherwise it returns
	// ErrAutomationVersionConflict, or ErrAutomationNotFound if there is none.
	UpdateIfVersion(ctx context.Context, automation *agentsv1.Automation, expectedVersion string) (string, error)
	Delete(ctx context.Context, workspaceID, name string) (*agentsv1.Automation, error)
	// Count returns how many automations each workspace has. An empty workspaceID
	// counts those of every workspace.
	Count(ctx context.Context, workspaceID string) (map[string]int64, error)
}

// RunRepo persists automation run records.
type RunRepo interface {
	Save(ctx context.Context, run *agentsv1.AutomationRun) error
	Get(ctx context.Context, workspaceID, id string) (*agentsv1.AutomationRun, error)
	List(ctx context.Context, workspaceID, automationName string, pageSize int32, pageToken string) ([]*agentsv1.AutomationRun, string, error)
	// ListWaitingBySession returns every WAITING_INPUT run recorded for the
	// given session coordinates, across workspaces. Another workspace may have
	// a session of the same ID, so the caller has to compare each run's
	// workspace with the session's. Automation sessions are per-run
	// (automation:<run-id>), so this normally returns at most one run.
	ListWaitingBySession(ctx context.Context, appName, userID, sessionID string) ([]*agentsv1.AutomationRun, error)
	// ListByTimeRange returns runs that started in [start, end), oldest first.
	// An empty workspaceID spans every workspace (operator dashboards); an
	// empty automationName spans every automation.
	ListByTimeRange(ctx context.Context, workspaceID, automationName string, start, end time.Time) ([]*agentsv1.AutomationRun, error)
	// ListStaleRunning returns RUNNING runs started before the given time,
	// across workspaces. Reconciliation fails them: their process exited
	// without finalizing them, and nothing else ever will.
	ListStaleRunning(ctx context.Context, before time.Time) ([]*agentsv1.AutomationRun, error)
}

// Run listing paginates with a (started_at, id) cursor rather than an offset:
// deep offsets scan, and concurrent inserts shift offset pages. The token is
// opaque to clients; an unparseable token (including a legacy offset token)
// falls back to the first page.
const runPageTokenVersion = "v2"

// EncodeRunPageToken builds the cursor for the next page after the given run.
// It holds started_at in whole milliseconds, so stores compare at that precision.
func EncodeRunPageToken(startedAt time.Time, id string) string {
	raw := fmt.Sprintf("%s:%d:%s", runPageTokenVersion, startedAt.UnixMilli(), id)
	return base64.StdEncoding.EncodeToString([]byte(raw))
}

// DecodeRunPageToken parses a cursor token. ok=false means first page.
func DecodeRunPageToken(token string) (startedAt time.Time, id string, ok bool) {
	if token == "" {
		return time.Time{}, "", false
	}
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return time.Time{}, "", false
	}
	parts := strings.SplitN(string(raw), ":", 3)
	if len(parts) != 3 || parts[0] != runPageTokenVersion {
		return time.Time{}, "", false
	}
	ms, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return time.Time{}, "", false
	}
	return time.UnixMilli(ms).UTC(), parts[2], true
}

// ClampRunPageSize normalizes a requested page size into [1, 200].
func ClampRunPageSize(pageSize int32) int32 {
	if pageSize <= 0 {
		return 20
	}
	if pageSize > 200 {
		return 200
	}
	return pageSize
}

// StepRunRepo persists step-level run records. The run of a step is saved first.
type StepRunRepo interface {
	Save(ctx context.Context, stepRun *agentsv1.AutomationStepRun) error
	Get(ctx context.Context, workspaceID, id string) (*agentsv1.AutomationStepRun, error)
	ListByRun(ctx context.Context, workspaceID, runID string) ([]*agentsv1.AutomationStepRun, error)
}

// automationID names an automation in the memory repo, the scheduler and leases.
func automationID(workspaceID, name string) string { return workspaceID + ":" + name }
