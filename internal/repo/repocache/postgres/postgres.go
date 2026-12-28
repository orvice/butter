// Package postgres implements repocache.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"path"
	"slices"

	"github.com/google/uuid"

	"go.orx.me/apps/butter/internal/ent"
	entfile "go.orx.me/apps/butter/internal/ent/repocachefile"
	entsnapshot "go.orx.me/apps/butter/internal/ent/repocachesnapshot"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/repocache"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// insertBatch files are inserted at a time: up to 25 MiB of content.
const insertBatch = 100

// Store implements repocache.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ repocache.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func parentPath(entryPath string) string {
	if dir := path.Dir(entryPath); dir != "." {
		return dir
	}
	return ""
}

// PutSnapshot replaces the snapshot in one transaction, so readers see all of
// the old one or all of the new one.
func (s *Store) PutSnapshot(ctx context.Context, workspaceID string, metadata repocache.SnapshotMetadata, entries []*agentsv1.RepoCacheEntry, blobs []repocache.CachedBlob) error {
	contents := make(map[string][]byte, len(blobs))
	for _, b := range blobs {
		contents[b.Path] = append([]byte{}, b.Content...) // nil would be stored as "not cached"
	}
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// Two synchronizations of one workspace take turns; the later one stays.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "repo cache "+workspaceID); err != nil {
			return err
		}
		if _, err := tx.RepoCacheSnapshot.Delete().Where(entsnapshot.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
			return err
		}
		id := uuid.NewString()
		if err := tx.RepoCacheSnapshot.Create().
			SetID(id).SetWorkspaceID(workspaceID).SetBindingKey(metadata.BindingKey).SetCommitSha(metadata.CommitSHA).
			Exec(ctx); err != nil {
			return err
		}
		files := make([]*ent.RepoCacheFileCreate, 0, len(entries))
		for _, e := range entries {
			file := tx.RepoCacheFile.Create().
				SetSnapshotID(id).SetPath(e.GetPath()).SetParentPath(parentPath(e.GetPath())).
				SetKind(int32(e.GetKind())).SetSize(e.GetSize()).SetContentHash(e.GetContentHash()).SetClaimed(e.GetClaimed())
			if content, ok := contents[e.GetPath()]; ok {
				file.SetContent(content)
				delete(contents, e.GetPath())
			}
			files = append(files, file)
		}
		for extra := range contents {
			return fmt.Errorf("content of %q has no tree entry", extra)
		}
		for batch := range slices.Chunk(files, insertBatch) {
			if err := tx.RepoCacheFile.CreateBulk(batch...).Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("put repo cache (workspace %q): %w", workspaceID, err)
	}
	return nil
}

func (s *Store) GetMetadata(ctx context.Context, workspaceID string) (repocache.SnapshotMetadata, error) {
	row, err := s.client.RepoCacheSnapshot.Query().Where(entsnapshot.WorkspaceID(workspaceID)).Only(ctx)
	if ent.IsNotFound(err) {
		return repocache.SnapshotMetadata{}, repocache.ErrNotFound
	}
	if err != nil {
		return repocache.SnapshotMetadata{}, fmt.Errorf("repo cache (workspace %q): %w", workspaceID, err)
	}
	return repocache.SnapshotMetadata{SnapshotID: row.ID, BindingKey: row.BindingKey, CommitSHA: row.CommitSha}, nil
}

// files selects from a snapshot, if it is the workspace's.
func (s *Store) files(workspaceID, snapshotID string) *ent.RepoCacheFileQuery {
	return s.client.RepoCacheFile.Query().Where(
		entfile.SnapshotID(snapshotID),
		entfile.HasSnapshotWith(entsnapshot.WorkspaceID(workspaceID)),
	)
}

// entryColumns is everything but the content.
var entryColumns = []string{entfile.FieldPath, entfile.FieldKind, entfile.FieldSize, entfile.FieldContentHash, entfile.FieldClaimed}

func toEntry(row *ent.RepoCacheFile) *agentsv1.RepoCacheEntry {
	return &agentsv1.RepoCacheEntry{
		Path: row.Path, Kind: agentsv1.RepoCacheEntryKind(row.Kind), Size: row.Size, ContentHash: row.ContentHash, Claimed: row.Claimed,
	}
}

func (s *Store) ListEntries(ctx context.Context, workspaceID, snapshotID, dirPath string) ([]*agentsv1.RepoCacheEntry, error) {
	rows, err := s.files(workspaceID, snapshotID).
		Where(entfile.ParentPath(dirPath)).
		Order(entfile.ByPath()).
		Select(entryColumns...).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list repo cache entries (workspace %q): %w", workspaceID, err)
	}
	out := make([]*agentsv1.RepoCacheEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, toEntry(row))
	}
	return out, nil
}

func (s *Store) GetEntry(ctx context.Context, workspaceID, snapshotID, entryPath string) (*agentsv1.RepoCacheEntry, error) {
	row, err := s.files(workspaceID, snapshotID).Where(entfile.Path(entryPath)).Select(entryColumns...).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, repocache.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get repo cache entry (workspace %q, path %q): %w", workspaceID, entryPath, err)
	}
	return toEntry(row), nil
}

func (s *Store) GetBlob(ctx context.Context, workspaceID, snapshotID, filePath string) ([]byte, error) {
	row, err := s.files(workspaceID, snapshotID).Where(entfile.Path(filePath), entfile.ContentNotNil()).Only(ctx)
	if ent.IsNotFound(err) {
		return nil, repocache.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get repo cache blob (workspace %q, path %q): %w", workspaceID, filePath, err)
	}
	return *row.Content, nil
}

func (s *Store) Delete(ctx context.Context, workspaceID string) error {
	if _, err := s.client.RepoCacheSnapshot.Delete().Where(entsnapshot.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
		return fmt.Errorf("delete repo cache (workspace %q): %w", workspaceID, err)
	}
	return nil
}
