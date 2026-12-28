// Package postgres implements agentcontent.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"

	"go.orx.me/apps/butter/internal/agentcontent"
	"go.orx.me/apps/butter/internal/ent"
	entsnapshot "go.orx.me/apps/butter/internal/ent/agentcontentsnapshot"
	"go.orx.me/apps/butter/internal/ent/schema"
	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
)

// Store implements agentcontent.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ agentcontentrepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func (s *Store) PutSnapshot(ctx context.Context, workspaceID string, snapshot agentcontent.Snapshot) error {
	entries := make(map[string]schema.AgentContent, len(snapshot.Entries))
	for agentID, c := range snapshot.Entries {
		entries[agentID] = schema.AgentContent{Description: c.Description, Instruction: c.Instruction, GlobalInstruction: c.GlobalInstruction}
	}
	err := s.client.AgentContentSnapshot.Create().
		SetWorkspaceID(workspaceID).SetCommitSha(snapshot.CommitSHA).SetEntries(entries).
		OnConflictColumns(entsnapshot.FieldWorkspaceID, entsnapshot.FieldCommitSha).
		Update(func(u *ent.AgentContentSnapshotUpsert) { u.UpdateEntries() }).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("put Agent Content snapshot (workspace %q, commit %q): %w", workspaceID, snapshot.CommitSHA, err)
	}
	return nil
}

func (s *Store) GetSnapshot(ctx context.Context, workspaceID, commitSHA string) (agentcontent.Snapshot, error) {
	row, err := s.client.AgentContentSnapshot.Query().Where(entsnapshot.WorkspaceID(workspaceID), entsnapshot.CommitSha(commitSHA)).Only(ctx)
	if ent.IsNotFound(err) {
		return agentcontent.Snapshot{}, agentcontentrepo.ErrNotFound
	}
	if err != nil {
		return agentcontent.Snapshot{}, fmt.Errorf("get Agent Content snapshot (workspace %q, commit %q): %w", workspaceID, commitSHA, err)
	}
	entries := make(map[string]agentcontent.AgentContent, len(row.Entries))
	for agentID, c := range row.Entries {
		entries[agentID] = agentcontent.AgentContent{AgentID: agentID, Description: c.Description, Instruction: c.Instruction, GlobalInstruction: c.GlobalInstruction}
	}
	return agentcontent.Snapshot{CommitSHA: row.CommitSha, Entries: entries}, nil
}

func (s *Store) PruneSnapshots(ctx context.Context, workspaceID, keepCommitSHA string) error {
	if _, err := s.client.AgentContentSnapshot.Delete().Where(entsnapshot.WorkspaceID(workspaceID), entsnapshot.CommitShaNEQ(keepCommitSHA)).Exec(ctx); err != nil {
		return fmt.Errorf("prune Agent Content snapshots (workspace %q): %w", workspaceID, err)
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, workspaceID string) error {
	if _, err := s.client.AgentContentSnapshot.Delete().Where(entsnapshot.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
		return fmt.Errorf("delete Agent Content snapshots (workspace %q): %w", workspaceID, err)
	}
	return nil
}
