package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"go.orx.me/apps/butter/internal/postgres"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
)

// erasedTables hold the data of workspaces, in an order in which it can be
// deleted: first what acts on its own. What is in a table without a
// workspace_id, or belongs to a row of one of these, goes with that row.
//
// Sessions, skills, agent files and avatars are missing. Their stores delete them,
// together with what they keep in S3.
var erasedTables = []string{
	"api_tokens",
	"mcp_gateway_keys",
	"automations",
	"telegram_destinations", // before the channels they refer to
	"telegram_channels",
	"linear_apps",
	"plane_apps",
	"work_station_connections",
	"workspace_repo_bindings",
	"agents",
	"purged_agent_ids",
	"quota_limits",
	"config_resources",
	"butter_boxes",
	"bark_destinations",
	"mcp_oauth_connections",
	"workspace_memory_configs",
	"agent_content_snapshots",
	"agent_operations",
	"automation_runs",
	"invocations",
	"mcp_gateway_calls",
	"linear_processing_records",
	"plane_deliveries",
	"plane_diagnostics",
	"plane_processing_records",
	"plane_progress",
	"repo_cache_snapshots",
	"telegram_processing_records",
	"work_station_accounts",
	"work_station_snapshots",
}

// EraseWorkspace deletes the rows a deleted workspace left behind.
func (s *Store) EraseWorkspace(ctx context.Context, id string) error {
	for _, table := range erasedTables {
		if _, err := s.client.ExecContext(ctx, `DELETE FROM `+table+` WHERE workspace_id = $1`, id); err != nil {
			return fmt.Errorf("erase %s: %w", table, err)
		}
	}
	return nil
}

// erasePeriod is how long after its deletion a workspace is erased again and
// again. A turn that ran when it was deleted may still write something, and
// nothing runs for as long as this. The record also has to be there for as long as
// the workspace counts for its creator.
const erasePeriod = max(24*time.Hour, workspacerepo.DeletedCountsFor)

// CleanupTask is the janitor's work on deleted workspaces: it erases what an
// earlier attempt could not, and what was written since.
func (s *Store) CleanupTask(erase func(ctx context.Context, id string) error) postgres.CleanupTask {
	return postgres.CleanupTask{Name: "data of deleted workspaces", Run: func(ctx context.Context, conn *sql.Conn) (int64, error) {
		ids, err := deletedWorkspaces(ctx, conn)
		if err != nil {
			return 0, err
		}
		var done int64
		var errs []error
		for _, id := range ids {
			if err := erase(ctx, id); err != nil {
				errs = append(errs, fmt.Errorf("workspace %s: %w", id, err))
				continue
			}
			res, err := conn.ExecContext(ctx, `DELETE FROM workspace_deletions WHERE id = $1 AND deleted_at < $2`, id, time.Now().Add(-erasePeriod))
			if err != nil {
				errs = append(errs, err)
				continue
			}
			n, _ := res.RowsAffected()
			done += n
		}
		return done, errors.Join(errs...)
	}}
}

// deletedWorkspaces lists those that are to be erased. That a workspace is
// really gone is checked again: nothing brings its data back.
func deletedWorkspaces(ctx context.Context, conn *sql.Conn) ([]string, error) {
	rows, err := conn.QueryContext(ctx, `SELECT id FROM workspace_deletions d WHERE NOT EXISTS (SELECT 1 FROM workspaces w WHERE w.id = d.id) ORDER BY deleted_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
