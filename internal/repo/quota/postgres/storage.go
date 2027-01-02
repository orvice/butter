package postgres

import (
	"context"
	"database/sql"
	"fmt"

	"go.orx.me/apps/butter/internal/ent"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const storageBytes = agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES

// CheckStorage is to be called in a transaction that has just stored needed more
// bytes, less what it dropped. If there is no room for them it returns an
// *quota.ExceededError, and the transaction has to be rolled back. What needs no more
// than before is never refused.
//
// The transaction must lock nothing else after that: all who store something wait
// for the lock of their workspace with the rows they changed in hand.
func CheckStorage(ctx context.Context, tx *ent.Tx, workspaceID string, needed int64) error {
	return checkStorage(ctx, tx, workspaceID, needed, func() error { return Lock(ctx, tx, storageBytes, workspaceID) })
}

// PrecheckStorage is CheckStorage without the lock, for before something slow. It
// misses what others are about to store.
func PrecheckStorage(ctx context.Context, tx *ent.Tx, workspaceID string, needed int64) error {
	return checkStorage(ctx, tx, workspaceID, needed, func() error { return nil })
}

func checkStorage(ctx context.Context, tx *ent.Tx, workspaceID string, needed int64, lock func() error) error {
	if needed <= 0 || workspaceID == "" {
		return nil
	}
	limit, err := limitOf(ctx, tx.QuotaLimit, workspaceID, storageBytes)
	if err != nil || limit.Unlimited {
		return err
	}
	if err := lock(); err != nil {
		return err
	}
	used, err := storageUsed(ctx, tx, workspaceID)
	if err != nil {
		return err
	}
	return limit.CheckMore(used[workspaceID]-needed, needed)
}

func (s *Store) StorageUsed(ctx context.Context, workspaceID string) (map[string]int64, error) {
	return storageUsed(ctx, s.client, workspaceID)
}

// storageUsed reads only indexes for agent files and images, of which a workspace can
// have many.
func storageUsed(ctx context.Context, db interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, workspaceID string) (map[string]int64, error) {
	// Not "$1 = '' OR …": a generic plan could not use an index for that.
	one := `workspace_id = $1`
	if workspaceID == "" {
		one = `$1::text = ''`
	}
	rows, err := db.QueryContext(ctx, `SELECT workspace_id, sum(bytes)::bigint FROM (
			SELECT workspace_id, sum(v.size_bytes) AS bytes FROM agent_file_spaces s
				JOIN agent_files f ON f.space_id = s.id JOIN agent_file_versions v ON v.file_id = f.id
				WHERE NOT v.dropped AND `+one+` GROUP BY workspace_id
			UNION ALL SELECT workspace_id, sum(size_bytes) FROM skills WHERE `+one+` GROUP BY workspace_id
			UNION ALL SELECT workspace_id, sum(r.size_bytes) FROM skills s JOIN skill_resources r ON r.skill_id = s.id WHERE `+one+` GROUP BY workspace_id
			UNION ALL SELECT workspace_id, sum(size) FROM adk_blobs WHERE delete_after IS NULL AND `+one+` GROUP BY workspace_id
		) stored GROUP BY workspace_id`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("add up what is stored: %w", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var bytes int64
		if err := rows.Scan(&id, &bytes); err != nil {
			return nil, fmt.Errorf("add up what is stored: %w", err)
		}
		out[id] = bytes
	}
	return out, rows.Err()
}
