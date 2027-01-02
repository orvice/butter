// Package postgres implements skill.Repository: metadata in PostgreSQL, SKILL.md
// and the resource files behind skill.ContentStore (ADR 0004).
//
// A file is overwritten in place, under a key made of its names. Every change
// therefore locks its row first, moves the content, and commits last: changes to
// one file take turns, and its metadata and content always come from the same one.
//
// Whether the storage has room is asked under a lock that all of a workspace share,
// which nobody may hold during an upload. For a new file that comes after the upload:
// if it is refused, its content is deleted. For a file that grows it would be too
// late, as the old content is gone by then, so the room is taken first (overwrite).
package postgres

import (
	"context"
	stdsql "database/sql"
	"errors"
	"fmt"
	"time"

	"entgo.io/ent/dialect/sql"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entskill "go.orx.me/apps/butter/internal/ent/skill"
	entresource "go.orx.me/apps/butter/internal/ent/skillresource"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements skill.Repository.
type Store struct {
	client  *ent.Client
	content skillrepo.ContentStore
	turns   postgres.Turns
}

var _ skillrepo.Repository = (*Store)(nil)

func New(client *ent.Client, content skillrepo.ContentStore) *Store {
	return &Store{client: client, content: content}
}

// saveTimeout bounds a change with its uploads.
const saveTimeout = time.Minute

// begin waits for the turn of a change that uploads, and returns the context for it.
// That does not end with the request: a client that leaves between the upload and the
// commit would leave content behind that has no row, or the size of the old content,
// and so does not count. One that leaves before has changed nothing.
func (s *Store) begin(ctx context.Context, workspaceID string) (_ context.Context, end func(), err error) {
	leave, err := s.turns.Take(ctx, workspaceID)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveTimeout)
	return ctx, func() {
		cancel()
		leave()
	}, nil
}

func mapError(workspaceID, name string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		err = skillrepo.ErrAlreadyExists
	} else if ent.IsNotFound(err) {
		err = skillrepo.ErrNotFound
	}
	return fmt.Errorf("skill %q (workspace %q): %w", name, workspaceID, err)
}

func mapResourceError(workspaceID, skillName, path string, err error) error {
	if ent.IsNotFound(err) {
		err = skillrepo.ErrNotFound
	}
	return fmt.Errorf("skill %q resource %q (workspace %q): %w", skillName, path, workspaceID, err)
}

func decodeSkill(row *ent.Skill) (*agentsv1.Skill, error) {
	sk := &agentsv1.Skill{}
	if err := postgres.DecodeSpec(row.Spec, sk); err != nil {
		return nil, fmt.Errorf("unmarshal skill %q: %w", row.Name, err)
	}
	sk.WorkspaceId = row.WorkspaceID
	sk.CreatedAt = timestamppb.New(row.CreatedAt)
	return sk, nil
}

func encodeSkill(sk *agentsv1.Skill, size int64, now time.Time) ([]byte, error) {
	stored := proto.Clone(sk).(*agentsv1.Skill)
	stored.SizeBytes = size
	stored.WorkspaceId = ""
	stored.CreatedAt = nil
	stored.UpdatedAt = timestamppb.New(now)
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal skill %q: %w", sk.GetName(), err)
	}
	return spec, nil
}

func (s *Store) List(ctx context.Context, workspaceID string) ([]*agentsv1.Skill, error) {
	rows, err := s.client.Skill.Query().Where(entskill.WorkspaceID(workspaceID)).Order(entskill.ByName()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list skills: %w", err)
	}
	out := make([]*agentsv1.Skill, 0, len(rows))
	for _, row := range rows {
		sk, err := decodeSkill(row)
		if err != nil {
			return nil, err
		}
		out = append(out, sk)
	}
	return out, nil
}

// find returns the skill's row, and the error a missing skill is reported as.
func find(ctx context.Context, query *ent.SkillQuery, workspaceID, name string) (*ent.Skill, error) {
	row, err := query.Where(entskill.WorkspaceID(workspaceID), entskill.Name(name)).Only(ctx)
	if err != nil {
		return nil, mapError(workspaceID, name, err)
	}
	return row, nil
}

func (s *Store) Get(ctx context.Context, workspaceID, name string) (*agentsv1.Skill, error) {
	row, err := find(ctx, s.client.Skill.Query(), workspaceID, name)
	if err != nil {
		return nil, err
	}
	return decodeSkill(row)
}

func (s *Store) GetSkillMD(ctx context.Context, workspaceID, name string) (string, error) {
	if _, err := find(ctx, s.client.Skill.Query(), workspaceID, name); err != nil {
		return "", err
	}
	return s.content.Get(ctx, skillrepo.ContentKey(workspaceID, name))
}

// Create uploads before it takes the locks of the limits, so that nobody who creates
// a skill waits, with a database connection, for the upload of another.
func (s *Store) Create(ctx context.Context, workspaceID string, sk *agentsv1.Skill, skillMD string) (*agentsv1.Skill, error) {
	ctx, end, err := s.begin(ctx, workspaceID)
	if err != nil {
		return nil, mapError(workspaceID, sk.GetName(), err)
	}
	defer end()
	now, size := postgres.Now(), int64(len(skillMD))
	spec, err := encodeSkill(sk, size, now)
	if err != nil {
		return nil, err
	}
	var row *ent.Skill
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		if row, err = tx.Skill.Create().SetWorkspaceID(workspaceID).SetName(sk.GetName()).SetSpec(spec).SetSizeBytes(size).SetCreatedAt(now).Save(ctx); err != nil {
			return err
		}
		const resource = agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS
		count := tx.Skill.Query().Where(entskill.WorkspaceID(workspaceID)).Count
		if err := quotapostgres.Precheck(ctx, tx, workspaceID, resource, count); err != nil {
			return err
		}
		return s.uploadNew(ctx, tx, workspaceID, skillrepo.ContentKey(workspaceID, sk.GetName()), skillMD, func() error {
			return quotapostgres.Check(ctx, tx, workspaceID, resource, workspaceID, count)
		})
	})
	if err != nil {
		return nil, mapError(workspaceID, sk.GetName(), err)
	}
	return decodeSkill(row)
}

// uploadNew stores the content of a file whose row tx has just created, and then asks
// whether it may stay: check, if there is one, and the limit on storage.
func (s *Store) uploadNew(ctx context.Context, tx *ent.Tx, workspaceID, key, content string, check func() error) error {
	size := int64(len(content))
	if err := quotapostgres.PrecheckStorage(ctx, tx, workspaceID, size); err != nil {
		return err
	}
	if err := s.content.Put(ctx, key, content); err != nil {
		return err
	}
	var err error
	if check != nil {
		err = check()
	}
	if err == nil {
		err = quotapostgres.CheckStorage(ctx, tx, workspaceID, size)
	}
	if exceeded := new(quota.ExceededError); errors.As(err, &exceeded) {
		// Not after the transaction, nor if it has failed: another may have the
		// name by then.
		return errors.Join(err, s.content.Delete(ctx, []string{key}))
	}
	return err
}

// growing is the error of a transaction that would overwrite a file with more than
// size_bytes of its row in table, which is the room it has.
type growing struct {
	table string
	id    int
	size  int64
}

func (g growing) Error() string {
	return fmt.Sprintf("%s %d has less room than %d bytes", g.table, g.id, g.size)
}

// errMeanwhile is the error of a transaction that somebody else got in the way of.
var errMeanwhile = errors.New("the file changed meanwhile")

// overwrite runs change in a transaction. For a file that is growing it takes the
// room, in a short transaction of its own, and runs change again. That holds the row
// during the upload, so the room stays. Before, somebody else can have put the size of
// theirs there, or the janitor that of the old content; then the room is taken again.
//
// Nobody gives back the room of an upload that failed: the janitor does that.
func (s *Store) overwrite(ctx context.Context, workspaceID string, change func(tx *ent.Tx) error) error {
	for {
		err := postgres.WithTx(ctx, s.client, change)
		var file growing
		switch {
		case errors.As(err, &file):
			if err := s.takeRoom(ctx, workspaceID, file); err != nil {
				return err
			}
		case !errors.Is(err, errMeanwhile):
			return err
		}
	}
}

func (s *Store) takeRoom(ctx context.Context, workspaceID string, file growing) error {
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		rows, err := tx.QueryContext(ctx, `SELECT size_bytes FROM `+file.table+` WHERE id = $1 FOR UPDATE`, file.id)
		if err != nil {
			return err
		}
		defer rows.Close()
		var room []int64
		if err := sql.ScanSlice(rows, &room); err != nil {
			return err
		}
		if len(room) == 0 || room[0] >= file.size { // it is deleted, or has the room now
			return nil
		}
		if _, err := tx.ExecContext(ctx, `UPDATE `+file.table+` SET size_bytes = $2 WHERE id = $1`, file.id, file.size); err != nil {
			return err
		}
		return quotapostgres.CheckStorage(ctx, tx, workspaceID, file.size-room[0])
	})
}

func (s *Store) Update(ctx context.Context, workspaceID string, sk *agentsv1.Skill, skillMD string) (*agentsv1.Skill, error) {
	ctx, end, err := s.begin(ctx, workspaceID)
	if err != nil {
		return nil, mapError(workspaceID, sk.GetName(), err)
	}
	defer end()
	size := int64(len(skillMD))
	spec, err := encodeSkill(sk, size, postgres.Now())
	if err != nil {
		return nil, err
	}
	var row *ent.Skill
	err = s.overwrite(ctx, workspaceID, func(tx *ent.Tx) error {
		if row, err = tx.Skill.Query().Where(entskill.WorkspaceID(workspaceID), entskill.Name(sk.GetName())).ForUpdate().Only(ctx); err != nil {
			return err
		}
		if row.SizeBytes < size {
			return growing{entskill.Table, row.ID, size}
		}
		if row, err = row.Update().SetSpec(spec).SetSizeBytes(size).Save(ctx); err != nil {
			return err
		}
		return s.content.Put(ctx, skillrepo.ContentKey(workspaceID, sk.GetName()), skillMD)
	})
	if err != nil {
		return nil, mapError(workspaceID, sk.GetName(), err)
	}
	return decodeSkill(row)
}

// Delete fails, and keeps the skill, if its files cannot be deleted. Nothing
// else knows the paths of its resources, so they would stay forever.
func (s *Store) Delete(ctx context.Context, workspaceID, name string) error {
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		row, err := tx.Skill.Query().Where(entskill.WorkspaceID(workspaceID), entskill.Name(name)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		paths, err := tx.SkillResource.Query().Where(entresource.SkillID(row.ID)).Select(entresource.FieldPath).Strings(ctx)
		if err != nil {
			return err
		}
		if err := tx.Skill.DeleteOne(row).Exec(ctx); err != nil { // cascades to the resources
			return err
		}
		keys := []string{skillrepo.ContentKey(workspaceID, name)}
		for _, path := range paths {
			keys = append(keys, skillrepo.ResourceContentKey(workspaceID, name, path))
		}
		return s.content.Delete(ctx, keys)
	})
	if err != nil {
		return mapError(workspaceID, name, err)
	}
	return nil
}

func (s *Store) Count(ctx context.Context, workspaceID string) (map[string]int64, error) {
	return postgres.CountByWorkspace(ctx, s.client, "skills", "true", workspaceID)
}

func (s *Store) StorageBySkill(ctx context.Context, workspaceID string) ([]*agentsv1.SkillStorage, error) {
	rows, err := s.client.QueryContext(ctx, `
		SELECT name, size_bytes + COALESCE((SELECT sum(r.size_bytes) FROM skill_resources r WHERE r.skill_id = s.id), 0)::bigint
		FROM skills s WHERE workspace_id = $1 ORDER BY 2 DESC, name`, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("add up skills: %w", err)
	}
	defer rows.Close()
	var out []*agentsv1.SkillStorage
	for rows.Next() {
		skill := &agentsv1.SkillStorage{}
		if err := rows.Scan(&skill.Name, &skill.Bytes); err != nil {
			return nil, fmt.Errorf("add up skills: %w", err)
		}
		out = append(out, skill)
	}
	return out, rows.Err()
}

func decodeResource(row *ent.SkillResource) (*agentsv1.SkillResource, error) {
	res := &agentsv1.SkillResource{}
	if err := postgres.DecodeSpec(row.Spec, res); err != nil {
		return nil, fmt.Errorf("unmarshal skill resource %q: %w", row.Path, err)
	}
	res.CreatedAt = timestamppb.New(row.CreatedAt)
	return res, nil
}

func (s *Store) ListResources(ctx context.Context, workspaceID, skillName string) ([]*agentsv1.SkillResource, error) {
	skill, err := find(ctx, s.client.Skill.Query(), workspaceID, skillName)
	if err != nil {
		return nil, err
	}
	rows, err := s.client.SkillResource.Query().Where(entresource.SkillID(skill.ID)).Order(entresource.ByPath()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list skill resources: %w", err)
	}
	out := make([]*agentsv1.SkillResource, 0, len(rows))
	for _, row := range rows {
		res, err := decodeResource(row)
		if err != nil {
			return nil, err
		}
		out = append(out, res)
	}
	return out, nil
}

func (s *Store) GetResource(ctx context.Context, workspaceID, skillName, path string) (*agentsv1.SkillResource, []byte, error) {
	skill, err := find(ctx, s.client.Skill.Query(), workspaceID, skillName)
	if err != nil {
		return nil, nil, err
	}
	row, err := s.client.SkillResource.Query().Where(entresource.SkillID(skill.ID), entresource.Path(path)).Only(ctx)
	if err != nil {
		return nil, nil, mapResourceError(workspaceID, skillName, path, err)
	}
	res, err := decodeResource(row)
	if err != nil {
		return nil, nil, err
	}
	content, err := s.content.Get(ctx, skillrepo.ResourceContentKey(workspaceID, skillName, path))
	if err != nil {
		return nil, nil, err
	}
	return res, []byte(content), nil
}

func (s *Store) PutResource(ctx context.Context, workspaceID, skillName string, resource *agentsv1.SkillResource, content []byte) (*agentsv1.SkillResource, error) {
	ctx, end, err := s.begin(ctx, workspaceID)
	if err != nil {
		return nil, mapResourceError(workspaceID, skillName, resource.GetPath(), err)
	}
	defer end()
	now, size := postgres.Now(), int64(len(content))
	path := resource.GetPath()
	stored := proto.Clone(resource).(*agentsv1.SkillResource)
	stored.SizeBytes = size
	stored.CreatedAt = nil
	stored.UpdatedAt = timestamppb.New(now)
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal skill resource %q: %w", path, err)
	}
	key := skillrepo.ResourceContentKey(workspaceID, skillName, path)
	var row *ent.SkillResource
	err = s.overwrite(ctx, workspaceID, func(tx *ent.Tx) error {
		// The lock keeps the skill from being deleted before the commit.
		skill, err := find(ctx, tx.Skill.Query().ForShare(), workspaceID, skillName)
		if err != nil {
			return err
		}
		id, err := tx.SkillResource.Create().
			SetSkillID(skill.ID).SetPath(path).SetSpec(spec).SetSizeBytes(size).SetCreatedAt(now).
			OnConflictColumns(entresource.FieldSkillID, entresource.FieldPath).DoNothing().
			ID(ctx)
		if err == nil {
			if row, err = tx.SkillResource.Get(ctx, id); err != nil {
				return err
			}
			return s.uploadNew(ctx, tx, workspaceID, key, string(content), nil)
		}
		if !errors.Is(err, stdsql.ErrNoRows) {
			return err
		}
		row, err = tx.SkillResource.Query().Where(entresource.SkillID(skill.ID), entresource.Path(path)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return errMeanwhile // deleted since
		}
		if err != nil {
			return err
		}
		if row.SizeBytes < size {
			return growing{entresource.Table, row.ID, size}
		}
		if row, err = row.Update().SetSpec(spec).SetSizeBytes(size).Save(ctx); err != nil {
			return err
		}
		return s.content.Put(ctx, key, string(content))
	})
	if err != nil {
		return nil, mapResourceError(workspaceID, skillName, path, err)
	}
	return decodeResource(row)
}

func (s *Store) DeleteResource(ctx context.Context, workspaceID, skillName, path string) error {
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		n, err := tx.SkillResource.Delete().
			Where(entresource.Path(path), entresource.HasSkillWith(entskill.WorkspaceID(workspaceID), entskill.Name(skillName))).
			Exec(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return skillrepo.ErrNotFound
		}
		return s.content.Delete(ctx, []string{skillrepo.ResourceContentKey(workspaceID, skillName, path)})
	})
	if err != nil {
		return mapResourceError(workspaceID, skillName, path, err)
	}
	return nil
}

// sizeInSpec is the size that the metadata of a file says. Not with ->>, which fails
// on a document with a \u0000 anywhere in it. It is the last match, as the metadata a
// user gave a skill comes before it and can have a field of that name.
const sizeInSpec = `COALESCE(substring(spec::text from '.*"sizeBytes":\s*"([0-9]+)"')::bigint, 0)`

// sizeIsWrong first looks whether the metadata has the size, as it does in nearly every
// row. That takes a fortieth of the time.
const sizeIsWrong = `CASE WHEN strpos(replace(spec::text, '": "', '":"'), '"sizeBytes":"' || size_bytes || '"') > 0
	THEN false ELSE size_bytes <> ` + sizeInSpec + ` END`

// SizesTask has the janitor correct size_bytes where it is not the size of the stored
// content: after an upload that failed once it had taken its room, and during an
// upgrade, as a Pod of the earlier version does not write it. The rows of an upload
// that goes on are locked and left alone.
func (s *Store) SizesTask() postgres.CleanupTask {
	return postgres.CleanupTask{Name: "sizes of skill files", Run: func(ctx context.Context, conn *stdsql.Conn) (int64, error) {
		var total int64
		for _, table := range []string{entskill.Table, entresource.Table} {
			res, err := conn.ExecContext(ctx, `UPDATE `+table+` SET size_bytes = `+sizeInSpec+` WHERE id IN (
				SELECT id FROM `+table+` WHERE `+sizeIsWrong+` FOR UPDATE SKIP LOCKED)`)
			if err != nil {
				return total, err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return total, err
			}
			total += n
		}
		return total, nil
	}}
}
