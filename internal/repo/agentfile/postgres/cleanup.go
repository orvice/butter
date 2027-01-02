package postgres

import (
	"context"
	"database/sql"

	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/agentfile"
)

const (
	dropBatch = 1000
	// textBatch texts fit into one S3 request.
	textBatch = 500
)

// CleanupTasks drop the versions of files that are too old to be kept, and delete
// the text of those that are dropped. Saving a file drops its old versions already.
// Only those remain that are from before that, or that a Pod of the earlier version
// left during an upgrade.
func (s *Store) CleanupTasks() []postgres.CleanupTask {
	return []postgres.CleanupTask{
		{Name: "old versions of agent files", Run: dropOldVersions},
		{Name: "text of dropped agent file versions", Run: s.deleteDropped},
	}
}

func dropOldVersions(ctx context.Context, conn *sql.Conn) (int64, error) {
	var total int64
	for {
		res, err := conn.ExecContext(ctx, `UPDATE agent_file_versions SET dropped = true WHERE id IN (
			SELECT v.id FROM agent_files f JOIN agent_file_versions v ON v.file_id = f.id
			WHERE f.version > $1 AND v.version <= f.version - $1 AND NOT v.dropped LIMIT $2 FOR UPDATE OF v SKIP LOCKED)`, agentfile.VersionsKept, dropBatch)
		if err != nil {
			return total, err
		}
		n, err := res.RowsAffected()
		total += n
		if err != nil || n < dropBatch {
			return total, err
		}
	}
}

func (s *Store) deleteDropped(ctx context.Context, conn *sql.Conn) (int64, error) {
	var total int64
	for {
		n, err := s.deleteDroppedBatch(ctx, conn)
		total += int64(n)
		if err != nil || n < textBatch {
			return total, err
		}
	}
}

// deleteDroppedBatch deletes the text before the rows, which are all that knows
// where it is.
func (s *Store) deleteDroppedBatch(ctx context.Context, conn *sql.Conn) (int, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT id, content_key FROM agent_file_versions WHERE dropped LIMIT $1 FOR UPDATE SKIP LOCKED`, textBatch)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []int64
	var keys []string
	for rows.Next() {
		var id int64
		var key string
		if err := rows.Scan(&id, &key); err != nil {
			return 0, err
		}
		ids, keys = append(ids, id), append(keys, key)
	}
	if err := rows.Err(); err != nil || len(ids) == 0 {
		return 0, err
	}
	if err := s.content.Delete(ctx, keys); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM agent_file_versions WHERE id = ANY($1)`, ids); err != nil {
		return 0, err
	}
	return len(ids), tx.Commit()
}
