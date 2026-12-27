// Package postgres implements apitoken.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entapitoken "go.orx.me/apps/butter/internal/ent/apitoken"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements apitoken.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ apitoken.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

func mapError(op string, err error) error {
	if ent.IsNotFound(err) {
		return apitoken.ErrNotFound
	}
	return fmt.Errorf("%s api token: %w", op, err)
}

func toProto(row *ent.APIToken) *agentsv1.APIToken {
	t := &agentsv1.APIToken{
		Id:              row.ID,
		WorkspaceId:     row.WorkspaceID,
		Name:            row.Name,
		Prefix:          row.Prefix,
		CreatedAt:       timestamppb.New(row.CreatedAt),
		Revoked:         row.Revoked,
		Kind:            agentsv1.APITokenKind(row.Kind),
		Scopes:          row.Scopes,
		DaemonRuntimeId: row.DaemonRuntimeID,
	}
	if row.LastUsedAt != nil {
		t.LastUsedAt = timestamppb.New(*row.LastUsedAt)
	}
	if row.ExpiresAt != nil {
		t.ExpiresAt = timestamppb.New(*row.ExpiresAt)
	}
	return t
}

func (s *Store) List(ctx context.Context, workspaceID string) ([]*agentsv1.APIToken, error) {
	query := s.client.APIToken.Query()
	if workspaceID != "" {
		query.Where(entapitoken.WorkspaceID(workspaceID))
	}
	rows, err := query.Order(entapitoken.ByCreatedAt(), entapitoken.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list api tokens: %w", err)
	}
	out := make([]*agentsv1.APIToken, 0, len(rows))
	for _, row := range rows {
		out = append(out, toProto(row))
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, id string) (*agentsv1.APIToken, error) {
	row, err := s.client.APIToken.Get(ctx, id)
	if err != nil {
		return nil, mapError("get", err)
	}
	return toProto(row), nil
}

func (s *Store) Create(ctx context.Context, token *agentsv1.APIToken, secretHash string) error {
	create := s.client.APIToken.Create().
		SetID(token.GetId()).
		SetWorkspaceID(token.GetWorkspaceId()).
		SetName(token.GetName()).
		SetPrefix(token.GetPrefix()).
		SetSecretHash(secretHash).
		SetKind(int32(token.GetKind())).
		SetScopes(token.GetScopes()).
		SetDaemonRuntimeID(token.GetDaemonRuntimeId()).
		SetCreatedAt(token.GetCreatedAt().AsTime())
	if token.GetExpiresAt() != nil {
		create.SetExpiresAt(token.GetExpiresAt().AsTime())
	}
	if err := create.Exec(ctx); err != nil {
		return mapError("create", err)
	}
	return nil
}

func (s *Store) Revoke(ctx context.Context, id string) (*agentsv1.APIToken, error) {
	row, err := s.client.APIToken.UpdateOneID(id).SetRevoked(true).Save(ctx)
	if err != nil {
		return nil, mapError("revoke", err)
	}
	return toProto(row), nil
}

func (s *Store) Lookup(ctx context.Context, secretHash string) (*agentsv1.APIToken, error) {
	row, err := s.client.APIToken.Query().
		Where(entapitoken.SecretHash(secretHash), entapitoken.Revoked(false)).
		Only(ctx)
	if err != nil {
		return nil, mapError("look up", err)
	}
	return toProto(row), nil
}

func (s *Store) TouchLastUsed(ctx context.Context, id string) error {
	if err := s.client.APIToken.Update().
		Where(entapitoken.ID(id)).
		SetLastUsedAt(time.Now().UTC()).
		Exec(ctx); err != nil {
		return mapError("touch", err)
	}
	return nil
}
