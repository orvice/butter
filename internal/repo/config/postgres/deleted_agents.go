package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	entsql "entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/postgres"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
)

// purgeBatch is how many agents one call deletes at most.
const purgeBatch = 500

// PurgeDeletedAgents keeps an agent that is restored while it runs: the deletion
// waits for that, and then finds that it is not a deleted one any more.
func (s *Store) PurgeDeletedAgents(ctx context.Context, workspaceID string) ([]string, error) {
	rows, err := s.client.QueryContext(ctx, `
		WITH gone AS (
			DELETE FROM agents WHERE deleted_at IS NOT NULL AND id IN (
				SELECT id FROM agents WHERE workspace_id = $1 AND deleted_at IS NOT NULL
				ORDER BY deleted_at DESC, id DESC OFFSET $2 LIMIT $3)
			RETURNING workspace_id, agent_id
		), remembered AS (
			INSERT INTO purged_agent_ids (workspace_id, agent_id) SELECT workspace_id, agent_id FROM gone ON CONFLICT DO NOTHING
		)
		SELECT agent_id FROM gone`, workspaceID, configrepo.DeletedAgentsKept, purgeBatch)
	if err != nil {
		return nil, fmt.Errorf("purge deleted agents: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("purge deleted agents: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RecordDeletions sets deleted_at where a version without the column wrote the
// agent, so that it counts, or does not, and can be purged. Any number of Pods may
// do it, at any time.
func (s *Store) RecordDeletions(ctx context.Context) error {
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// The text can only hint at the status: metadata can have a field of that
		// name. And none of PostgreSQL's JSON functions reads a document with a
		// \u0000 in it.
		rows, err := tx.Agent.Query().Where(func(q *entsql.Selector) {
			q.Where(entsql.ExprP(`(deleted_at IS NULL) = (spec::text ~ '"lifecycleStatus"\s*:\s*"AGENT_LIFECYCLE_STATUS_DELETED"')`))
		}).ForUpdate().All(ctx)
		if err != nil {
			return fmt.Errorf("find agents whose deletion is not recorded: %w", err)
		}
		for _, row := range rows {
			agent, err := decodeAgent(row)
			if err != nil {
				return err
			}
			at := deletedAt(agent)
			if (at == nil) == (row.DeletedAt == nil) {
				continue
			}
			update := row.Update().ClearDeletedAt()
			if at != nil {
				update = row.Update().SetDeletedAt(*at)
			}
			if err := update.Exec(ctx); err != nil {
				return fmt.Errorf("record the deletion of agent %q: %w", row.AgentID, err)
			}
		}
		return nil
	})
}

// DeletedAgentsTask has the janitor do that, too, as Pods of the earlier version
// go on writing during an upgrade. Then it calls purge for the workspaces with
// more deleted agents than are kept.
func (s *Store) DeletedAgentsTask(purge func(ctx context.Context, workspaceID string) error) postgres.CleanupTask {
	return postgres.CleanupTask{Name: "deleted agents", Run: func(ctx context.Context, _ *sql.Conn) (int64, error) {
		if err := s.RecordDeletions(ctx); err != nil {
			return 0, err
		}
		deleted, err := postgres.CountByWorkspace(ctx, s.client, "agents", "deleted_at IS NOT NULL", "")
		if err != nil {
			return 0, err
		}
		var done int64
		var errs []error
		for workspaceID, n := range deleted {
			if n <= configrepo.DeletedAgentsKept {
				continue
			}
			if err := purge(ctx, workspaceID); err != nil {
				errs = append(errs, fmt.Errorf("workspace %s: %w", workspaceID, err))
				continue
			}
			done += min(n-configrepo.DeletedAgentsKept, purgeBatch)
		}
		return done, errors.Join(errs...)
	}}
}
