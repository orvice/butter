// Package postgres implements repobinding.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entbinding "go.orx.me/apps/butter/internal/ent/workspacerepobinding"
	"go.orx.me/apps/butter/internal/postgres"
	repobindingrepo "go.orx.me/apps/butter/internal/repo/repobinding"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements repobinding.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ repobindingrepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func mapError(workspaceID string, err error) error {
	if ent.IsNotFound(err) {
		err = repobindingrepo.ErrNotFound
	}
	return fmt.Errorf("repo binding (workspace %q): %w", workspaceID, err)
}

func decode(row *ent.WorkspaceRepoBinding) (*agentsv1.WorkspaceRepoBinding, error) {
	b := &agentsv1.WorkspaceRepoBinding{}
	if err := postgres.DecodeSpec(row.Spec, b); err != nil {
		return nil, fmt.Errorf("unmarshal repo binding (workspace %q): %w", row.ID, err)
	}
	b.WorkspaceId = row.ID
	b.CreatedAt = timestamppb.New(row.CreatedAt)
	b.CredentialSet = row.Credential != ""
	b.CredentialUpdatedAt = nil
	if row.CredentialUpdatedAt != nil {
		b.CredentialUpdatedAt = timestamppb.New(*row.CredentialUpdatedAt)
	}
	b.WebhookSecretSet = row.WebhookSecret != ""
	return b, nil
}

func (s *Store) Get(ctx context.Context, workspaceID string) (*agentsv1.WorkspaceRepoBinding, error) {
	row, err := s.client.WorkspaceRepoBinding.Get(ctx, workspaceID)
	if err != nil {
		return nil, mapError(workspaceID, err)
	}
	return decode(row)
}

func (s *Store) Put(ctx context.Context, workspaceID string, binding *agentsv1.WorkspaceRepoBinding) (*agentsv1.WorkspaceRepoBinding, error) {
	now := time.Now().UTC()
	stored := proto.Clone(binding).(*agentsv1.WorkspaceRepoBinding)
	stored.UpdatedAt = timestamppb.New(now)
	// The columns are the only source of the derived fields.
	stored.WorkspaceId = ""
	stored.CreatedAt = nil
	stored.CredentialSet = false
	stored.CredentialUpdatedAt = nil
	stored.WebhookSecretSet = false
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal repo binding (workspace %q): %w", workspaceID, err)
	}
	if err := s.client.WorkspaceRepoBinding.Create().
		SetID(workspaceID).SetSpec(spec).SetCreatedAt(now).
		OnConflictColumns(entbinding.FieldID).
		Update(func(u *ent.WorkspaceRepoBindingUpsert) { u.UpdateSpec() }).
		Exec(ctx); err != nil {
		return nil, mapError(workspaceID, err)
	}
	return s.Get(ctx, workspaceID)
}

func (s *Store) Delete(ctx context.Context, workspaceID string) error {
	if err := s.client.WorkspaceRepoBinding.DeleteOneID(workspaceID).Exec(ctx); err != nil {
		return mapError(workspaceID, err)
	}
	return nil
}

func (s *Store) SetCredential(ctx context.Context, workspaceID, ciphertext string) error {
	update := s.client.WorkspaceRepoBinding.UpdateOneID(workspaceID).SetCredential(ciphertext)
	if ciphertext == "" {
		update.ClearCredentialUpdatedAt()
	} else {
		update.SetCredentialUpdatedAt(time.Now().UTC())
	}
	if err := update.Exec(ctx); err != nil {
		return mapError(workspaceID, err)
	}
	return nil
}

func (s *Store) GetCredential(ctx context.Context, workspaceID string) (string, error) {
	row, err := s.client.WorkspaceRepoBinding.Get(ctx, workspaceID)
	if err == nil && row.Credential == "" {
		err = repobindingrepo.ErrNoCredential
	}
	if err != nil {
		return "", mapError(workspaceID, err)
	}
	return row.Credential, nil
}

func (s *Store) SetWebhookSecret(ctx context.Context, workspaceID, ciphertext string) error {
	if err := s.client.WorkspaceRepoBinding.UpdateOneID(workspaceID).SetWebhookSecret(ciphertext).Exec(ctx); err != nil {
		return mapError(workspaceID, err)
	}
	return nil
}

func (s *Store) GetWebhookSecret(ctx context.Context, workspaceID string) (string, error) {
	row, err := s.client.WorkspaceRepoBinding.Get(ctx, workspaceID)
	if err == nil && row.WebhookSecret == "" {
		err = repobindingrepo.ErrNoCredential
	}
	if err != nil {
		return "", mapError(workspaceID, err)
	}
	return row.WebhookSecret, nil
}

func (s *Store) ListAcrossWorkspaces(ctx context.Context) ([]*agentsv1.WorkspaceRepoBinding, error) {
	rows, err := s.client.WorkspaceRepoBinding.Query().Order(entbinding.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list repo bindings: %w", err)
	}
	out := make([]*agentsv1.WorkspaceRepoBinding, 0, len(rows))
	for _, row := range rows {
		b, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}
