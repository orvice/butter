// Package postgres implements workspace.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entapitoken "go.orx.me/apps/butter/internal/ent/apitoken"
	entmcpgatewaykey "go.orx.me/apps/butter/internal/ent/mcpgatewaykey"
	entworkspace "go.orx.me/apps/butter/internal/ent/workspace"
	entdeletion "go.orx.me/apps/butter/internal/ent/workspacedeletion"
	entmember "go.orx.me/apps/butter/internal/ent/workspacemember"
	"go.orx.me/apps/butter/internal/postgres"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements workspace.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ workspacerepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

func mapError(op string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		return workspacerepo.ErrAlreadyExists
	}
	if ent.IsNotFound(err) || postgres.ForeignKeyViolation(err) {
		return workspacerepo.ErrNotFound
	}
	return fmt.Errorf("%s: %w", op, err)
}

func toWorkspace(row *ent.Workspace) *agentsv1.Workspace {
	return &agentsv1.Workspace{
		Id:          row.ID,
		Name:        row.Name,
		Slug:        row.Slug,
		Description: row.Description,
		CreatedAt:   timestamppb.New(row.CreatedAt),
		UpdatedAt:   timestamppb.New(row.UpdatedAt),
	}
}

func toMember(row *ent.WorkspaceMember) *agentsv1.WorkspaceMember {
	return &agentsv1.WorkspaceMember{
		WorkspaceId: row.WorkspaceID,
		UserId:      row.UserID,
		Role:        row.Role,
		CreatedAt:   timestamppb.New(row.CreatedAt),
	}
}

func toMembers(rows []*ent.WorkspaceMember) []*agentsv1.WorkspaceMember {
	out := make([]*agentsv1.WorkspaceMember, 0, len(rows))
	for _, row := range rows {
		out = append(out, toMember(row))
	}
	return out
}

func (s *Store) ListWorkspaces(ctx context.Context) ([]*agentsv1.Workspace, error) {
	rows, err := s.client.Workspace.Query().Order(entworkspace.BySlug()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list workspaces: %w", err)
	}
	out := make([]*agentsv1.Workspace, 0, len(rows))
	for _, row := range rows {
		out = append(out, toWorkspace(row))
	}
	return out, nil
}

func (s *Store) GetWorkspace(ctx context.Context, id string) (*agentsv1.Workspace, error) {
	row, err := s.client.Workspace.Get(ctx, id)
	if err != nil {
		return nil, mapError("get workspace", err)
	}
	return toWorkspace(row), nil
}

func (s *Store) GetWorkspaceBySlug(ctx context.Context, slug string) (*agentsv1.Workspace, error) {
	row, err := s.client.Workspace.Query().Where(entworkspace.Slug(slug)).Only(ctx)
	if err != nil {
		return nil, mapError("get workspace by slug", err)
	}
	return toWorkspace(row), nil
}

func (s *Store) CreateWorkspace(ctx context.Context, ws *agentsv1.Workspace) (*agentsv1.Workspace, error) {
	row, err := create(ctx, s.client.Workspace, ws, "")
	if err != nil {
		return nil, mapError("create workspace", err)
	}
	return toWorkspace(row), nil
}

func (s *Store) CreateWorkspaceFor(ctx context.Context, ws *agentsv1.Workspace, ownerID string, unlimited bool) (*agentsv1.Workspace, error) {
	var row *ent.Workspace
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) (err error) {
		if row, err = create(ctx, tx.Workspace, ws, ownerID); err != nil {
			return err
		}
		if err := tx.WorkspaceMember.Create().
			SetWorkspaceID(ws.GetId()).SetUserID(ownerID).SetRole("owner").SetCreatedAt(ws.GetCreatedAt().AsTime()).
			Exec(ctx); err != nil {
			return err
		}
		if unlimited {
			return nil
		}
		return quotapostgres.Check(ctx, tx, "", agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER, ownerID,
			func(ctx context.Context) (int, error) {
				return countCreated(ctx, tx.Workspace, tx.WorkspaceDeletion, ownerID)
			})
	})
	if err != nil {
		return nil, mapError("create workspace", err)
	}
	return toWorkspace(row), nil
}

func (s *Store) CountCreated(ctx context.Context, userID string) (int64, error) {
	n, err := countCreated(ctx, s.client.Workspace, s.client.WorkspaceDeletion, userID)
	return int64(n), err
}

func countCreated(ctx context.Context, workspaces *ent.WorkspaceClient, deletions *ent.WorkspaceDeletionClient, userID string) (int, error) {
	n, err := workspaces.Query().Where(entworkspace.CreatedBy(userID)).Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count the workspaces of a user: %w", err)
	}
	deleted, err := deletions.Query().
		Where(entdeletion.CreatedBy(userID), entdeletion.DeletedAtGT(time.Now().Add(-workspacerepo.DeletedCountsFor))).
		Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count the deleted workspaces of a user: %w", err)
	}
	return n + deleted, nil
}

func create(ctx context.Context, workspaces *ent.WorkspaceClient, ws *agentsv1.Workspace, creatorID string) (*ent.Workspace, error) {
	return workspaces.Create().
		SetID(ws.GetId()).
		SetName(ws.GetName()).
		SetSlug(ws.GetSlug()).
		SetDescription(ws.GetDescription()).
		SetCreatedBy(creatorID).
		SetCreatedAt(ws.GetCreatedAt().AsTime()).
		SetUpdatedAt(ws.GetUpdatedAt().AsTime()).
		Save(ctx)
}

func (s *Store) UpdateWorkspace(ctx context.Context, ws *agentsv1.Workspace) (*agentsv1.Workspace, error) {
	row, err := s.client.Workspace.UpdateOneID(ws.GetId()).
		SetName(ws.GetName()).
		SetSlug(ws.GetSlug()).
		SetDescription(ws.GetDescription()).
		SetUpdatedAt(ws.GetUpdatedAt().AsTime()).
		Save(ctx)
	if err != nil {
		return nil, mapError("update workspace", err)
	}
	return toWorkspace(row), nil
}

// DeleteWorkspace removes the memberships through their foreign key, and the
// tokens at once: they are the only other way into the workspace. The janitor
// erases the rest if the caller does not get to it.
func (s *Store) DeleteWorkspace(ctx context.Context, id string) error {
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// The row first: who renames the workspace has it, and may wait for somebody
		// who creates one and waits for the other lock.
		ws, err := tx.Workspace.Query().Where(entworkspace.ID(id)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		if ws.CreatedBy != "" {
			// It moves from one table to the other, which nobody may see halfway who
			// counts both.
			if err := quotapostgres.Lock(ctx, tx, agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER, ws.CreatedBy); err != nil {
				return err
			}
		}
		if err := tx.Workspace.DeleteOneID(id).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.APIToken.Delete().Where(entapitoken.WorkspaceID(id)).Exec(ctx); err != nil {
			return err
		}
		if _, err := tx.MCPGatewayKey.Delete().Where(entmcpgatewaykey.WorkspaceID(id)).Exec(ctx); err != nil {
			return err
		}
		return tx.WorkspaceDeletion.Create().SetID(id).SetDeletedAt(time.Now()).SetCreatedBy(ws.CreatedBy).Exec(ctx)
	})
	if err != nil {
		return mapError("delete workspace", err)
	}
	return nil
}

func (s *Store) CountWorkspaces(ctx context.Context) (int64, error) {
	n, err := s.client.Workspace.Query().Count(ctx)
	if err != nil {
		return 0, fmt.Errorf("count workspaces: %w", err)
	}
	return int64(n), nil
}

func (s *Store) ListMembers(ctx context.Context, workspaceID string) ([]*agentsv1.WorkspaceMember, error) {
	rows, err := s.client.WorkspaceMember.Query().
		Where(entmember.WorkspaceID(workspaceID)).
		Order(entmember.ByUserID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}
	return toMembers(rows), nil
}

func (s *Store) ListMembershipsForUser(ctx context.Context, userID string) ([]*agentsv1.WorkspaceMember, error) {
	rows, err := s.client.WorkspaceMember.Query().
		Where(entmember.UserID(userID)).
		Order(entmember.ByWorkspaceID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list memberships for user: %w", err)
	}
	return toMembers(rows), nil
}

func (s *Store) IsMember(ctx context.Context, workspaceID, userID string) (bool, error) {
	ok, err := s.client.WorkspaceMember.Query().
		Where(entmember.WorkspaceID(workspaceID), entmember.UserID(userID)).
		Exist(ctx)
	if err != nil {
		return false, fmt.Errorf("is member: %w", err)
	}
	return ok, nil
}

func (s *Store) GetMember(ctx context.Context, workspaceID, userID string) (*agentsv1.WorkspaceMember, error) {
	row, err := s.client.WorkspaceMember.Query().
		Where(entmember.WorkspaceID(workspaceID), entmember.UserID(userID)).
		Only(ctx)
	if err != nil {
		return nil, mapError("get member", err)
	}
	return toMember(row), nil
}

func (s *Store) AddMember(ctx context.Context, member *agentsv1.WorkspaceMember) (*agentsv1.WorkspaceMember, error) {
	row, err := s.client.WorkspaceMember.Create().
		SetWorkspaceID(member.GetWorkspaceId()).
		SetUserID(member.GetUserId()).
		SetRole(member.GetRole()).
		SetCreatedAt(member.GetCreatedAt().AsTime()).
		Save(ctx)
	if err != nil {
		return nil, mapError("add member", err)
	}
	return toMember(row), nil
}

func (s *Store) UpdateMember(ctx context.Context, member *agentsv1.WorkspaceMember, takeover bool) (*agentsv1.WorkspaceMember, error) {
	var row *ent.WorkspaceMember
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) (err error) {
		if takeover && member.GetRole() != "owner" {
			if err := takeOver(ctx, tx, member.GetWorkspaceId(), member.GetUserId()); err != nil {
				return err
			}
		}
		of := entmember.And(entmember.WorkspaceID(member.GetWorkspaceId()), entmember.UserID(member.GetUserId()))
		// Updating nothing is not an error here: the query then finds nothing.
		if err := tx.WorkspaceMember.Update().Where(of).SetRole(member.GetRole()).Exec(ctx); err != nil {
			return err
		}
		row, err = tx.WorkspaceMember.Query().Where(of).Only(ctx)
		return err
	})
	if err != nil {
		return nil, mapError("update member", err)
	}
	return toMember(row), nil
}

func (s *Store) RemoveMember(ctx context.Context, workspaceID, userID string, takeover bool) error {
	err := postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		if takeover {
			if err := takeOver(ctx, tx, workspaceID, userID); err != nil {
				return err
			}
		}
		n, err := tx.WorkspaceMember.Delete().
			Where(entmember.WorkspaceID(workspaceID), entmember.UserID(userID)).
			Exec(ctx)
		if err == nil && n == 0 {
			err = workspacerepo.ErrNotFound
		}
		return err
	})
	if errors.Is(err, workspacerepo.ErrNotFound) {
		return err
	}
	if err != nil {
		return mapError("remove member", err)
	}
	return nil
}

// takeOver has the workspace not count for the user any more. It comes before a
// change of the member: DeleteWorkspace locks the workspace first, too.
func takeOver(ctx context.Context, tx *ent.Tx, workspaceID, userID string) error {
	return tx.Workspace.Update().Where(entworkspace.ID(workspaceID), entworkspace.CreatedBy(userID)).SetCreatedBy("").Exec(ctx)
}
