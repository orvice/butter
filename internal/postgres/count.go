package postgres

import (
	"context"
	"fmt"

	"go.orx.me/apps/butter/internal/ent"
)

// CountByWorkspace counts the rows of table that match where, by workspace_id.
// Workspaces without any are missing. An empty workspaceID counts those of every
// workspace. table and where are SQL text and must be constants.
func CountByWorkspace(ctx context.Context, client *ent.Client, table, where, workspaceID string) (map[string]int64, error) {
	rows, err := client.QueryContext(ctx, fmt.Sprintf(
		`SELECT workspace_id, count(*) FROM %s WHERE %s AND ($1 = '' OR workspace_id = $1) GROUP BY workspace_id`, table, where), workspaceID)
	if err != nil {
		return nil, fmt.Errorf("count %s: %w", table, err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var id string
		var n int64
		if err := rows.Scan(&id, &n); err != nil {
			return nil, fmt.Errorf("count %s: %w", table, err)
		}
		out[id] = n
	}
	return out, rows.Err()
}
