// Package postgres implements skill.Repository: metadata in PostgreSQL, SKILL.md
// and the resource files behind skill.ContentStore (ADR 0004).
//
// A file is overwritten in place, under a key made of its names. Every change
// therefore locks its row first, moves the content, and commits last: changes to
// one file take turns, and its metadata and content always come from the same one.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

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
}

var _ skillrepo.Repository = (*Store)(nil)

func New(client *ent.Client, content skillrepo.ContentStore) *Store {
	return &Store{client: client, content: content}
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

func encodeSkill(sk *agentsv1.Skill, now time.Time) ([]byte, error) {
	stored := proto.Clone(sk).(*agentsv1.Skill)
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

// Create uploads before it takes the lock of the limit, so that nobody who creates
// a skill waits, with a database connection, for the upload of another.
func (s *Store) Create(ctx context.Context, workspaceID string, sk *agentsv1.Skill, skillMD string) (*agentsv1.Skill, error) {
	now := postgres.Now()
	spec, err := encodeSkill(sk, now)
	if err != nil {
		return nil, err
	}
	var row *ent.Skill
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		if row, err = tx.Skill.Create().SetWorkspaceID(workspaceID).SetName(sk.GetName()).SetSpec(spec).SetCreatedAt(now).Save(ctx); err != nil {
			return err
		}
		const resource = agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS
		count := tx.Skill.Query().Where(entskill.WorkspaceID(workspaceID)).Count
		if err := quotapostgres.Precheck(ctx, tx, workspaceID, resource, count); err != nil {
			return err
		}
		key := skillrepo.ContentKey(workspaceID, sk.GetName())
		if err := s.content.Put(ctx, key, skillMD); err != nil {
			return err
		}
		err := quotapostgres.Check(ctx, tx, workspaceID, resource, workspaceID, count)
		if exceeded := new(quota.ExceededError); errors.As(err, &exceeded) {
			// Not after the transaction, nor if it has failed: another may have the
			// name by then.
			return errors.Join(err, s.content.Delete(ctx, []string{key}))
		}
		return err
	})
	if err != nil {
		return nil, mapError(workspaceID, sk.GetName(), err)
	}
	return decodeSkill(row)
}

func (s *Store) Update(ctx context.Context, workspaceID string, sk *agentsv1.Skill, skillMD string) (*agentsv1.Skill, error) {
	spec, err := encodeSkill(sk, postgres.Now())
	if err != nil {
		return nil, err
	}
	var row *ent.Skill
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		if row, err = tx.Skill.Query().Where(entskill.WorkspaceID(workspaceID), entskill.Name(sk.GetName())).Only(ctx); err != nil {
			return err
		}
		if row, err = row.Update().SetSpec(spec).Save(ctx); err != nil {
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
	now := postgres.Now()
	path := resource.GetPath()
	stored := proto.Clone(resource).(*agentsv1.SkillResource)
	stored.SizeBytes = int64(len(content))
	stored.CreatedAt = nil
	stored.UpdatedAt = timestamppb.New(now)
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal skill resource %q: %w", path, err)
	}
	var row *ent.SkillResource
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// The lock keeps the skill from being deleted before the commit.
		skill, err := find(ctx, tx.Skill.Query().ForShare(), workspaceID, skillName)
		if err != nil {
			return err
		}
		id, err := tx.SkillResource.Create().
			SetSkillID(skill.ID).SetPath(path).SetSpec(spec).SetCreatedAt(now).
			OnConflictColumns(entresource.FieldSkillID, entresource.FieldPath).
			Update(func(u *ent.SkillResourceUpsert) { u.UpdateSpec() }).
			ID(ctx)
		if err != nil {
			return err
		}
		if row, err = tx.SkillResource.Get(ctx, id); err != nil {
			return err
		}
		return s.content.Put(ctx, skillrepo.ResourceContentKey(workspaceID, skillName, path), string(content))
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
