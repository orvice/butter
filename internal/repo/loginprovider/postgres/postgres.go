// Package postgres implements loginprovider.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entprovider "go.orx.me/apps/butter/internal/ent/loginprovider"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/loginprovider"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements loginprovider.Repository backed by PostgreSQL.
type Store struct{ client *ent.Client }

var _ loginprovider.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

func (s *Store) List(ctx context.Context) ([]loginprovider.Stored, error) {
	rows, err := s.client.LoginProvider.Query().Order(entprovider.ByID()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list login providers: %w", err)
	}
	out := make([]loginprovider.Stored, 0, len(rows))
	for _, row := range rows {
		provider := &agentsv1.LoginProvider{}
		if err := postgres.DecodeSpec(row.Spec, provider); err != nil {
			return nil, fmt.Errorf("unmarshal login provider %q: %w", row.ID, err)
		}
		secret := loginprovider.Secret{Ciphertext: row.ClientSecret, KeyID: row.ClientSecretKeyID}
		provider.Name = row.ID
		provider.UpdatedAt = timestamppb.New(row.UpdatedAt)
		loginprovider.Derive(provider, secret)
		out = append(out, loginprovider.Stored{Provider: provider, Secret: secret})
	}
	return out, nil
}

func (s *Store) Put(ctx context.Context, provider *agentsv1.LoginProvider, secret loginprovider.Secret) (*agentsv1.LoginProvider, error) {
	stored := proto.Clone(provider).(*agentsv1.LoginProvider)
	stored.Name, stored.ClientSecretSet, stored.UpdatedAt = "", false, nil
	stored.Source = agentsv1.LoginProviderSource_LOGIN_PROVIDER_SOURCE_UNSPECIFIED
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal login provider %q: %w", provider.GetName(), err)
	}
	now := postgres.Now()
	if err := s.client.LoginProvider.Create().
		SetID(provider.GetName()).SetSpec(spec).SetUpdatedAt(now).
		SetClientSecret(secret.Ciphertext).SetClientSecretKeyID(secret.KeyID).
		OnConflictColumns(entprovider.FieldID).
		UpdateNewValues().
		Exec(ctx); err != nil {
		return nil, fmt.Errorf("write login provider %q: %w", provider.GetName(), err)
	}
	stored.Name, stored.UpdatedAt = provider.GetName(), timestamppb.New(now)
	loginprovider.Derive(stored, secret)
	return stored, nil
}

func (s *Store) Delete(ctx context.Context, name string) error {
	err := s.client.LoginProvider.DeleteOneID(name).Exec(ctx)
	if ent.IsNotFound(err) {
		err = loginprovider.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("delete login provider %q: %w", name, err)
	}
	return nil
}
