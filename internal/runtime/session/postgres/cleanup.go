package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"go.orx.me/apps/butter/internal/postgres"
)

const (
	expireBatch = 100
	// blobBatch objects fit into one S3 request.
	blobBatch = 500
)

// CleanupTasks are the janitor's work on sessions. A session unused for longer
// than retention is deleted, and with the last session of a conversation its
// messages and attachments. Zero retention keeps sessions forever.
func (s *Store) CleanupTasks(retention time.Duration) []postgres.CleanupTask {
	blobs := postgres.CleanupTask{Name: "session attachments", Run: s.deleteBlobs}
	if retention <= 0 {
		return []postgres.CleanupTask{blobs}
	}
	expire := postgres.CleanupTask{Name: "expired sessions", Run: func(ctx context.Context, conn *sql.Conn) (int64, error) {
		return expireSessions(ctx, conn, time.Now().Add(-retention))
	}}
	return []postgres.CleanupTask{expire, blobs}
}

func expireSessions(ctx context.Context, conn *sql.Conn, cutoff time.Time) (int64, error) {
	var total int64
	for {
		conversations, err := expiredConversations(ctx, conn, cutoff)
		if err != nil {
			return total, err
		}
		for _, c := range conversations {
			n, err := expireConversation(ctx, conn, c, cutoff)
			if err != nil {
				return total, fmt.Errorf("conversation %s/%s: %w", c.appName, c.sessionID, err)
			}
			total += n
		}
		if len(conversations) < expireBatch {
			return total, nil
		}
	}
}

// expiredConversations returns some conversations in which somebody's session
// has expired.
func expiredConversations(ctx context.Context, conn *sql.Conn, cutoff time.Time) ([]conversation, error) {
	rows, err := conn.QueryContext(ctx, `SELECT DISTINCT workspace_id, app_name, session_id FROM adk_sessions WHERE last_update_time < $1 LIMIT $2`, cutoff, expireBatch)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []conversation
	for rows.Next() {
		var c conversation
		if err := rows.Scan(&c.workspaceID, &c.appName, &c.sessionID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// expireConversation deletes the expired sessions of one conversation, and the
// conversation itself unless somebody still has a session. A turn that begins
// meanwhile is safe: an append updates its session first, so the session is
// either kept or the append refused, and a creation waits for the lock.
func expireConversation(ctx context.Context, conn *sql.Conn, c conversation, cutoff time.Time) (int64, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, lockConversation, c.lock()); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM adk_sessions WHERE workspace_id = $1 AND app_name = $2 AND session_id = $3 AND last_update_time < $4`, c.workspaceID, c.appName, c.sessionID, cutoff)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	var held bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM adk_sessions WHERE workspace_id = $1 AND app_name = $2 AND session_id = $3)`, c.workspaceID, c.appName, c.sessionID).Scan(&held); err != nil {
		return 0, err
	}
	if !held {
		for _, stmt := range []string{
			`DELETE FROM adk_events WHERE workspace_id = $1 AND app_name = $2 AND session_id = $3`,
			`UPDATE adk_blobs SET delete_after = now() WHERE workspace_id = $1 AND app_name = $2 AND session_id = $3 AND delete_after IS NULL`,
		} {
			if _, err := tx.ExecContext(ctx, stmt, c.workspaceID, c.appName, c.sessionID); err != nil {
				return 0, err
			}
		}
	}
	return n, tx.Commit()
}

// deleteBlobs deletes the objects that are due, then their rows. The rows stay
// locked in between, so an event cannot claim an object that is being deleted.
func (s *Store) deleteBlobs(ctx context.Context, conn *sql.Conn) (int64, error) {
	var total int64
	for {
		n, err := s.deleteBlobBatch(ctx, conn)
		total += int64(n)
		if err != nil || n < blobBatch {
			return total, err
		}
	}
}

func (s *Store) deleteBlobBatch(ctx context.Context, conn *sql.Conn) (int, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM adk_blobs WHERE delete_after <= now() ORDER BY delete_after LIMIT $1 FOR UPDATE SKIP LOCKED`, blobBatch)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	if err := s.objects.Delete(ctx, ids); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM adk_blobs WHERE id = ANY($1)`, ids); err != nil {
		return 0, err
	}
	return len(ids), tx.Commit()
}
