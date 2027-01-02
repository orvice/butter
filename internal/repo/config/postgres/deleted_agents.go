package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"butterfly.orx.me/core/log"
	entsql "entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	"go.orx.me/apps/butter/internal/postgres"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
)

// purgeBatch is how many agents one call deletes at most.
const purgeBatch = 500

// saysDeleted is whether the spec of an agent says that it is deleted. That is
// only a hint, since metadata can have a field of that name. But none of
// PostgreSQL's JSON functions reads a document with a \u0000 in it.
const saysDeleted = `spec::text ~ '"lifecycleStatus"\s*:\s*"AGENT_LIFECYCLE_STATUS_DELETED"'`

// PurgeDeletedAgents keeps an agent that is restored while it runs: the deletion
// waits for that, and then finds that it is not a deleted one any more. It looks at
// the spec, too, as a Pod of the earlier version restores an agent without clearing
// deleted_at.
func (s *Store) PurgeDeletedAgents(ctx context.Context, workspaceID string) ([]string, error) {
	rows, err := s.client.QueryContext(ctx, `
		WITH gone AS (
			DELETE FROM agents WHERE deleted_at IS NOT NULL AND `+saysDeleted+` AND id IN (
				SELECT id FROM agents WHERE workspace_id = $1 AND deleted_at IS NOT NULL AND `+saysDeleted+`
				ORDER BY deleted_at DESC, id DESC OFFSET $2 LIMIT $3)
			RETURNING workspace_id, agent_id
		), operations AS (
			DELETE FROM agent_operations o USING gone WHERE o.workspace_id = gone.workspace_id AND o.agent_id = gone.agent_id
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

// RecordDeletions fills in the columns that a version without them leaves empty:
// deleted_at of agents, so that they count, or do not, and can be purged, and
// agent_id of their operations. Any number of Pods may do it, at any time.
func (s *Store) RecordDeletions(ctx context.Context) error {
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE agent_operations SET agent_id = substring(spec::text from '"agentId"\s*:\s*"([^"]+)"')
			WHERE agent_id = '' AND spec::text ~ '"agentId"\s*:\s*"[^"]'`); err != nil {
			return fmt.Errorf("record the agents of operations: %w", err)
		}
		rows, err := tx.Agent.Query().Where(func(q *entsql.Selector) {
			q.Where(entsql.ExprP(`(deleted_at IS NULL) = (` + saysDeleted + `)`))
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
// go on writing during an upgrade. Then it purges what a deletion has not purged
// already.
func (s *Store) DeletedAgentsTask() postgres.CleanupTask {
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
			purged, err := s.PurgeDeletedAgents(ctx, workspaceID)
			if err != nil {
				errs = append(errs, fmt.Errorf("workspace %s: %w", workspaceID, err))
				continue
			}
			log.FromContext(ctx).Info("purged deleted agents", "workspace_id", workspaceID, "agent_ids", purged)
			done += int64(len(purged))
		}
		return done, errors.Join(errs...)
	}}
}
