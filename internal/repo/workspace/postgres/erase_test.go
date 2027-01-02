package postgres

import (
	"slices"
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
)

// A new table with data of workspaces has to be erased with them.
func TestEveryTableOfWorkspacesIsErased(t *testing.T) {
	_, db := pgtest.New(t)
	names := func(query string, args ...any) (out []string) {
		t.Helper()
		rows, err := db.QueryContext(t.Context(), query, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			out = append(out, name)
		}
		return out
	}
	covered := append(slices.Clone(erasedTables),
		"workspace_members",                                                                 // go with the workspace
		"adk_sessions", "adk_events", "adk_blobs", "skills", "agent_file_spaces", "avatars", // their stores delete them
	)
	for i := 0; i < len(covered); i++ { // also what goes with a row of these
		covered = append(covered, names(`SELECT conrelid::regclass::text FROM pg_constraint
			WHERE contype = 'f' AND confdeltype = 'c' AND confrelid = $1::regclass`, covered[i])...)
	}
	tables := names(`SELECT table_name FROM information_schema.columns WHERE table_schema = current_schema() AND column_name = 'workspace_id'`)
	if len(tables) < 25 {
		t.Fatalf("only %d tables have a workspace: %v", len(tables), tables)
	}
	for _, table := range tables {
		if !slices.Contains(covered, table) {
			t.Errorf("%s keeps the data of deleted workspaces: add it to erasedTables", table)
		}
	}
}
