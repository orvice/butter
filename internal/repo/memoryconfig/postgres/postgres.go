// Package postgres implements memoryconfig.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entconfig "go.orx.me/apps/butter/internal/ent/workspacememoryconfig"
	memoryconfigrepo "go.orx.me/apps/butter/internal/repo/memoryconfig"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements memoryconfig.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ memoryconfigrepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func mapError(workspaceID string, err error) error {
	if ent.IsNotFound(err) {
		err = memoryconfigrepo.ErrNotFound
	}
	return fmt.Errorf("workspace memory config %q: %w", workspaceID, err)
}

func (s *Store) Get(ctx context.Context, workspaceID string) (*agentsv1.WorkspaceMemoryConfig, error) {
	row, err := s.client.WorkspaceMemoryConfig.Get(ctx, workspaceID)
	if err != nil {
		return nil, mapError(workspaceID, err)
	}
	cfg := &agentsv1.WorkspaceMemoryConfig{
		WorkspaceId:   row.ID,
		BaseUrl:       row.BaseURL,
		Enabled:       row.Enabled,
		CredentialSet: row.Credential != "",
		CreatedAt:     timestamppb.New(row.CreatedAt),
		UpdatedAt:     timestamppb.New(row.UpdatedAt),
	}
	if row.CredentialUpdatedAt != nil {
		cfg.CredentialUpdatedAt = timestamppb.New(*row.CredentialUpdatedAt)
	}
	return cfg, nil
}

func (s *Store) Put(ctx context.Context, workspaceID string, cfg *agentsv1.WorkspaceMemoryConfig, cred *memoryconfigrepo.Credential) (*agentsv1.WorkspaceMemoryConfig, error) {
	now := time.Now().UTC()
	create := s.client.WorkspaceMemoryConfig.Create().
		SetID(workspaceID).
		SetBaseURL(cfg.GetBaseUrl()).
		SetEnabled(cfg.GetEnabled()).
		SetCreatedAt(now).
		SetUpdatedAt(now)
	if cred != nil && cred.Set() {
		create.SetCredential(cred.Ciphertext).SetCredentialKeyID(cred.KeyID).SetCredentialUpdatedAt(now)
	}
	err := create.
		OnConflictColumns(entconfig.FieldID).
		Update(func(u *ent.WorkspaceMemoryConfigUpsert) {
			u.UpdateBaseURL().UpdateEnabled().UpdateUpdatedAt()
			if cred != nil { // nil keeps the stored credential
				u.UpdateCredential().UpdateCredentialKeyID().UpdateCredentialUpdatedAt()
			}
		}).
		Exec(ctx)
	if err != nil {
		return nil, mapError(workspaceID, err)
	}
	return s.Get(ctx, workspaceID)
}

func (s *Store) Delete(ctx context.Context, workspaceID string) error {
	if err := s.client.WorkspaceMemoryConfig.DeleteOneID(workspaceID).Exec(ctx); err != nil {
		return mapError(workspaceID, err)
	}
	return nil
}

func (s *Store) GetCredential(ctx context.Context, workspaceID string) (memoryconfigrepo.Credential, error) {
	row, err := s.client.WorkspaceMemoryConfig.Get(ctx, workspaceID)
	if err != nil {
		return memoryconfigrepo.Credential{}, mapError(workspaceID, err)
	}
	if row.Credential == "" {
		return memoryconfigrepo.Credential{}, mapError(workspaceID, memoryconfigrepo.ErrNoCredential)
	}
	return memoryconfigrepo.Credential{Ciphertext: row.Credential, KeyID: row.CredentialKeyID}, nil
}
