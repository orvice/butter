// Package postgres implements agentfile.Repository: metadata in PostgreSQL, the
// text of every version behind agentfile.ContentStore.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/google/uuid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entfile "go.orx.me/apps/butter/internal/ent/agentfile"
	entspace "go.orx.me/apps/butter/internal/ent/agentfilespace"
	entversion "go.orx.me/apps/butter/internal/ent/agentfileversion"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	// discardTimeout bounds deleting the text of a write that failed.
	discardTimeout = 10 * time.Second
	// writeTimeout bounds the upload and the transaction of a write, each.
	writeTimeout = time.Minute
)

// Store implements agentfile.Repository.
type Store struct {
	client  *ent.Client
	content agentfile.ContentStore
	turns   postgres.Turns
}

var _ agentfile.Repository = (*Store)(nil)

func New(client *ent.Client, content agentfile.ContentStore) *Store {
	return &Store{client: client, content: content}
}

func mapError(entity, workspaceID, key string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		err = agentfile.ErrAlreadyExists
	} else if ent.IsNotFound(err) {
		err = agentfile.ErrNotFound
	}
	return fmt.Errorf("%s %q (workspace %q): %w", entity, key, workspaceID, err)
}

func spaceError(workspaceID, id string, err error) error {
	return mapError("agent file space", workspaceID, id, err)
}

func fileError(workspaceID, spaceID, path string, err error) error {
	return mapError("agent file", workspaceID, spaceID+":"+path, err)
}

func decodeSpace(row *ent.AgentFileSpace) (*agentsv1.AgentFileSpace, error) {
	space := &agentsv1.AgentFileSpace{}
	if err := postgres.DecodeSpec(row.Spec, space); err != nil {
		return nil, fmt.Errorf("unmarshal agent file space %q: %w", row.PublicID, err)
	}
	space.Id = row.PublicID
	space.WorkspaceId = row.WorkspaceID
	space.CreatedAt = timestamppb.New(row.CreatedAt)
	return space, nil
}

func encodeSpace(space *agentsv1.AgentFileSpace, now time.Time) ([]byte, error) {
	stored := proto.Clone(space).(*agentsv1.AgentFileSpace)
	stored.Id = ""
	stored.WorkspaceId = ""
	stored.CreatedAt = nil
	stored.UpdatedAt = timestamppb.New(now)
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal agent file space %q: %w", space.GetId(), err)
	}
	return spec, nil
}

func (s *Store) ListSpaces(ctx context.Context, workspaceID string) ([]*agentsv1.AgentFileSpace, error) {
	rows, err := s.client.AgentFileSpace.Query().Where(entspace.WorkspaceID(workspaceID)).Order(entspace.ByName(), entspace.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agent file spaces: %w", err)
	}
	out := make([]*agentsv1.AgentFileSpace, 0, len(rows))
	for _, row := range rows {
		space, err := decodeSpace(row)
		if err != nil {
			return nil, err
		}
		out = append(out, space)
	}
	return out, nil
}

// findSpace returns the space's row, and the error a missing space is reported as.
func findSpace(ctx context.Context, query *ent.AgentFileSpaceQuery, workspaceID, id string) (*ent.AgentFileSpace, error) {
	row, err := query.Where(entspace.WorkspaceID(workspaceID), entspace.PublicID(id)).Only(ctx)
	if err != nil {
		return nil, spaceError(workspaceID, id, err)
	}
	return row, nil
}

func (s *Store) GetSpace(ctx context.Context, workspaceID, id string) (*agentsv1.AgentFileSpace, error) {
	row, err := findSpace(ctx, s.client.AgentFileSpace.Query(), workspaceID, id)
	if err != nil {
		return nil, err
	}
	return decodeSpace(row)
}

func (s *Store) CreateSpace(ctx context.Context, workspaceID string, space *agentsv1.AgentFileSpace) (*agentsv1.AgentFileSpace, error) {
	now := postgres.Now()
	id := space.GetId()
	if id == "" {
		id = uuid.NewString()
	}
	spec, err := encodeSpace(space, now)
	if err != nil {
		return nil, err
	}
	row, err := s.client.AgentFileSpace.Create().
		SetWorkspaceID(workspaceID).SetPublicID(id).SetName(space.GetName()).SetSpec(spec).SetCreatedAt(now).
		Save(ctx)
	if err != nil {
		return nil, spaceError(workspaceID, id, err)
	}
	return decodeSpace(row)
}

func (s *Store) UpdateSpace(ctx context.Context, workspaceID string, space *agentsv1.AgentFileSpace) (*agentsv1.AgentFileSpace, error) {
	spec, err := encodeSpace(space, postgres.Now())
	if err != nil {
		return nil, err
	}
	row, err := findSpace(ctx, s.client.AgentFileSpace.Query(), workspaceID, space.GetId())
	if err != nil {
		return nil, err
	}
	if row, err = row.Update().SetName(space.GetName()).SetSpec(spec).Save(ctx); err != nil {
		return nil, spaceError(workspaceID, space.GetId(), err)
	}
	return decodeSpace(row)
}

// DeleteSpace fails, and keeps the space, if the text of its files cannot be
// deleted. Nothing else knows where that text is, so it would stay forever.
func (s *Store) DeleteSpace(ctx context.Context, workspaceID, id string) error {
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// WriteFile shares this lock, so no version is added meanwhile.
		space, err := tx.AgentFileSpace.Query().Where(entspace.WorkspaceID(workspaceID), entspace.PublicID(id)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		keys, err := tx.AgentFileVersion.Query().Where(entversion.HasFileWith(entfile.SpaceID(space.ID))).Select(entversion.FieldContentKey).Strings(ctx)
		if err != nil {
			return err
		}
		if err := tx.AgentFileSpace.DeleteOne(space).Exec(ctx); err != nil { // cascades to files and versions
			return err
		}
		return s.content.Delete(ctx, keys)
	})
	if err != nil {
		return spaceError(workspaceID, id, err)
	}
	return nil
}

func toFile(workspaceID, spaceID string, row *ent.AgentFile) *agentsv1.AgentFile {
	return &agentsv1.AgentFile{
		Id:          row.ID,
		WorkspaceId: workspaceID,
		SpaceId:     spaceID,
		Path:        row.Path,
		ContentType: row.ContentType,
		SizeBytes:   row.SizeBytes,
		Version:     row.Version,
		Metadata:    row.Metadata,
		CreatedAt:   timestamppb.New(row.CreatedAt),
		UpdatedAt:   timestamppb.New(row.UpdatedAt),
	}
}

// listFiles returns the files at or below prefix, which is normalized, by path.
func (s *Store) listFiles(ctx context.Context, workspaceID, spaceID, prefix string) ([]*ent.AgentFile, error) {
	space, err := findSpace(ctx, s.client.AgentFileSpace.Query(), workspaceID, spaceID)
	if err != nil {
		return nil, err
	}
	query := s.client.AgentFile.Query().Where(entfile.SpaceID(space.ID)).Order(entfile.ByPath())
	if prefix != "" {
		query.Where(entfile.Or(entfile.Path(prefix), entfile.PathHasPrefix(prefix+"/")))
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agent files: %w", err)
	}
	return rows, nil
}

func (s *Store) ListFiles(ctx context.Context, workspaceID, spaceID, pathPrefix string) ([]*agentsv1.AgentFile, error) {
	prefix, err := agentfile.NormalizePrefix(pathPrefix)
	if err != nil {
		return nil, err
	}
	rows, err := s.listFiles(ctx, workspaceID, spaceID, prefix)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.AgentFile, 0, len(rows))
	for _, row := range rows {
		out = append(out, toFile(workspaceID, spaceID, row))
	}
	return out, nil
}

func (s *Store) findFile(ctx context.Context, workspaceID, spaceID, p string) (*ent.AgentFile, error) {
	clean, err := agentfile.NormalizePath(p)
	if err != nil {
		return nil, err
	}
	row, err := s.client.AgentFile.Query().Where(
		entfile.Path(clean),
		entfile.HasSpaceWith(entspace.WorkspaceID(workspaceID), entspace.PublicID(spaceID)),
	).Only(ctx)
	if err != nil {
		return nil, fileError(workspaceID, spaceID, clean, err)
	}
	return row, nil
}

func (s *Store) GetFile(ctx context.Context, workspaceID, spaceID, p string) (*agentsv1.AgentFile, error) {
	row, err := s.findFile(ctx, workspaceID, spaceID, p)
	if err != nil {
		return nil, err
	}
	return toFile(workspaceID, spaceID, row), nil
}

func (s *Store) ReadFile(ctx context.Context, workspaceID, spaceID, p string, version int64) (*agentsv1.AgentFile, string, error) {
	row, err := s.findFile(ctx, workspaceID, spaceID, p)
	if err != nil {
		return nil, "", err
	}
	if version != 0 && version != row.Version {
		v, err := s.client.AgentFileVersion.Query().Where(entversion.FileID(row.ID), entversion.Version(version), entversion.Dropped(false)).Only(ctx)
		if err != nil {
			return nil, "", mapError("agent file version", workspaceID, fmt.Sprintf("%s:%s:%d", spaceID, row.Path, version), err)
		}
		row.Version, row.ContentKey, row.ContentType, row.SizeBytes = v.Version, v.ContentKey, v.ContentType, v.SizeBytes
	}
	content, _, err := s.content.Get(ctx, row.ContentKey)
	if err != nil {
		return nil, "", err
	}
	return toFile(workspaceID, spaceID, row), content, nil
}

// dropVersions drops the versions of a file up to last and returns their size. The
// janitor deletes their text.
func dropVersions(ctx context.Context, tx *ent.Tx, fileID string, last int64) (int64, error) {
	rows, err := tx.QueryContext(ctx, `WITH old AS (
			UPDATE agent_file_versions SET dropped = true WHERE file_id = $1 AND version <= $2 AND NOT dropped RETURNING size_bytes
		) SELECT COALESCE(sum(size_bytes), 0)::bigint FROM old`, fileID, last)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var size int64
	for rows.Next() {
		if err := rows.Scan(&size); err != nil {
			return 0, err
		}
	}
	return size, rows.Err()
}

// WriteFile stores the text first, without holding a transaction open, and
// under a key of its own, so writes to one file at once cannot mix.
//
// Neither the upload nor the transaction ends with the client: it would not be known
// whether the text was stored or is needed, and nobody would delete it.
func (s *Store) WriteFile(ctx context.Context, workspaceID, spaceID, p, content, contentType string, metadata map[string]string) (*agentsv1.AgentFile, error) {
	clean, err := agentfile.NormalizePath(p)
	if err != nil {
		return nil, err
	}
	if _, err := findSpace(ctx, s.client.AgentFileSpace.Query(), workspaceID, spaceID); err != nil {
		return nil, err
	}
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	key := fmt.Sprintf("agent-files/%s/%s/%s", workspaceID, spaceID, uuid.NewString())
	upload, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	if err := s.content.Put(upload, key, content, contentType); err != nil {
		s.discard(ctx, key) // it can be there even so
		return nil, err
	}
	leave, err := s.turns.Take(ctx, workspaceID)
	if err != nil {
		s.discard(ctx, key)
		return nil, fileError(workspaceID, spaceID, clean, err)
	}
	defer leave()
	ctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	now := postgres.Now()
	size := int64(len(content))
	var file *ent.AgentFile
	recorded := false
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// The lock keeps the space from being deleted before the commit.
		space, err := findSpace(ctx, tx.AgentFileSpace.Query().ForShare(), workspaceID, spaceID)
		if err != nil {
			return err
		}
		id, err := tx.AgentFile.Create().
			SetID(uuid.NewString()).SetSpaceID(space.ID).SetPath(clean).SetMetadata(metadata).SetCreatedAt(now).SetUpdatedAt(now).
			SetVersion(1).SetContentKey(key).SetContentType(contentType).SetSizeBytes(size).
			OnConflictColumns(entfile.FieldSpaceID, entfile.FieldPath).
			Update(func(u *ent.AgentFileUpsert) {
				u.AddVersion(1).UpdateMetadata().UpdateUpdatedAt().UpdateContentKey().UpdateContentType().UpdateSizeBytes()
			}).
			ID(ctx)
		if err != nil {
			return err
		}
		if file, err = tx.AgentFile.Get(ctx, id); err != nil {
			return err
		}
		if err := tx.AgentFileVersion.Create().
			SetFileID(id).SetCreatedAt(now).
			SetVersion(file.Version).SetContentKey(key).SetContentType(contentType).SetSizeBytes(size).
			Exec(ctx); err != nil {
			return err
		}
		var dropped int64
		if file.Version > agentfile.VersionsKept {
			if dropped, err = dropVersions(ctx, tx, id, file.Version-agentfile.VersionsKept); err != nil {
				return err
			}
		}
		if err := quotapostgres.CheckStorage(ctx, tx, workspaceID, size-dropped); err != nil {
			return err
		}
		recorded = true
		return nil
	})
	if err != nil {
		// A commit can have succeeded even though it reports an error.
		if !recorded {
			s.discard(ctx, key)
		}
		if errors.Is(err, agentfile.ErrNotFound) {
			return nil, err
		}
		return nil, fileError(workspaceID, spaceID, clean, err)
	}
	return toFile(workspaceID, spaceID, file), nil
}

func (s *Store) discard(ctx context.Context, key string) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), discardTimeout)
	defer cancel()
	if err := s.content.Delete(cleanup, []string{key}); err != nil {
		log.FromContext(ctx).Warn("the text of a failed agent file write stays in the object store", "content_key", key, "err", err)
	}
}

// DeleteFile fails, and keeps the file, if its text cannot be deleted; see
// DeleteSpace.
func (s *Store) DeleteFile(ctx context.Context, workspaceID, spaceID, p string) error {
	clean, err := agentfile.NormalizePath(p)
	if err != nil {
		return err
	}
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// WriteFile updates this row, so no version is added meanwhile.
		file, err := tx.AgentFile.Query().Where(
			entfile.Path(clean),
			entfile.HasSpaceWith(entspace.WorkspaceID(workspaceID), entspace.PublicID(spaceID)),
		).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		keys, err := tx.AgentFileVersion.Query().Where(entversion.FileID(file.ID)).Select(entversion.FieldContentKey).Strings(ctx)
		if err != nil {
			return err
		}
		if err := tx.AgentFile.DeleteOne(file).Exec(ctx); err != nil { // cascades to the versions
			return err
		}
		return s.content.Delete(ctx, keys)
	})
	if err != nil {
		return fileError(workspaceID, spaceID, clean, err)
	}
	return nil
}

func (s *Store) SearchFiles(ctx context.Context, workspaceID, spaceID, query string, limit int) ([]*agentsv1.AgentFileSearchResult, error) {
	query = strings.TrimSpace(strings.ToLower(query))
	if query == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.listFiles(ctx, workspaceID, spaceID, "")
	if err != nil {
		return nil, err
	}
	var out []*agentsv1.AgentFileSearchResult
	for _, row := range rows {
		content, _, err := s.content.Get(ctx, row.ContentKey)
		if err != nil {
			return nil, err
		}
		snippet, ok := agentfile.Match(content, query)
		if !ok {
			continue
		}
		out = append(out, &agentsv1.AgentFileSearchResult{File: toFile(workspaceID, spaceID, row), Snippets: []string{snippet}})
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *Store) StorageBySpace(ctx context.Context, workspaceID string) ([]*agentsv1.FileSpaceStorage, error) {
	rows, err := s.client.QueryContext(ctx, `
		SELECT s.public_id, s.name, sum(v.size_bytes)::bigint, COALESCE(sum(v.size_bytes) FILTER (WHERE v.version < f.version), 0)::bigint
		FROM agent_file_spaces s JOIN agent_files f ON f.space_id = s.id JOIN agent_file_versions v ON v.file_id = f.id
		WHERE s.workspace_id = $1 AND NOT v.dropped
		GROUP BY s.id HAVING sum(v.size_bytes) > 0 ORDER BY 3 DESC, s.name`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("add up agent files: %w", err)
	}
	defer rows.Close()
	var out []*agentsv1.FileSpaceStorage
	for rows.Next() {
		space := &agentsv1.FileSpaceStorage{}
		if err := rows.Scan(&space.SpaceId, &space.Name, &space.Bytes, &space.VersionBytes); err != nil {
			return nil, fmt.Errorf("add up agent files: %w", err)
		}
		out = append(out, space)
	}
	return out, rows.Err()
}
