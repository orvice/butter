// Package postgres implements bark.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entdest "go.orx.me/apps/butter/internal/ent/barkdestination"
	"go.orx.me/apps/butter/internal/postgres"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements bark.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ barkrepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func mapError(id string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		err = barkrepo.ErrKeyExists
	} else if ent.IsNotFound(err) {
		err = barkrepo.ErrNotFound
	}
	return fmt.Errorf("bark destination %q: %w", id, err)
}

func decode(row *ent.BarkDestination) (*agentsv1.BarkDestination, error) {
	dest := &agentsv1.BarkDestination{}
	if err := postgres.DecodeSpec(row.Spec, dest); err != nil {
		return nil, fmt.Errorf("unmarshal bark destination %q: %w", row.ID, err)
	}
	dest.WorkspaceId = row.WorkspaceID
	dest.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_MISSING
	dest.CredentialUpdatedAt = nil
	if row.Credential != "" {
		dest.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_SET
	}
	if row.CredentialUpdatedAt != nil {
		dest.CredentialUpdatedAt = timestamppb.New(*row.CredentialUpdatedAt)
	}
	return dest, nil
}

// encode strips the derived fields, so the payload can never contradict the
// columns they come from.
func encode(dest *agentsv1.BarkDestination) ([]byte, error) {
	stored := proto.Clone(dest).(*agentsv1.BarkDestination)
	stored.WorkspaceId = ""
	stored.CredentialState = agentsv1.BarkCredentialState_BARK_CREDENTIAL_STATE_UNSPECIFIED
	stored.CredentialUpdatedAt = nil
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal bark destination %q: %w", dest.GetId(), err)
	}
	return spec, nil
}

func (s *Store) find(ctx context.Context, workspaceID, id string) (*ent.BarkDestination, error) {
	row, err := s.client.BarkDestination.Query().Where(entdest.ID(id), entdest.WorkspaceID(workspaceID)).Only(ctx)
	if err != nil {
		return nil, mapError(id, err)
	}
	return row, nil
}

func (s *Store) List(ctx context.Context, workspaceID string) ([]*agentsv1.BarkDestination, error) {
	rows, err := s.client.BarkDestination.Query().Where(entdest.WorkspaceID(workspaceID)).Order(entdest.ByKey()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list bark destinations: %w", err)
	}
	out := make([]*agentsv1.BarkDestination, 0, len(rows))
	for _, row := range rows {
		dest, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, dest)
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.BarkDestination, error) {
	row, err := s.find(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return decode(row)
}

func (s *Store) Create(ctx context.Context, workspaceID string, dest *agentsv1.BarkDestination, cred barkrepo.Credential) (*agentsv1.BarkDestination, error) {
	now := time.Now().UTC()
	clone := proto.Clone(dest).(*agentsv1.BarkDestination)
	clone.CreatedAt = timestamppb.New(now)
	clone.UpdatedAt = clone.CreatedAt
	spec, err := encode(clone)
	if err != nil {
		return nil, err
	}
	create := s.client.BarkDestination.Create().
		SetID(clone.GetId()).SetWorkspaceID(workspaceID).SetKey(clone.GetKey()).SetSpec(spec)
	if cred.Set() {
		create.SetCredential(cred.Ciphertext).SetCredentialKeyID(cred.KeyID).SetCredentialUpdatedAt(now)
	}
	row, err := create.Save(ctx)
	if err != nil {
		return nil, mapError(clone.GetId(), err)
	}
	return decode(row)
}

func (s *Store) Update(ctx context.Context, workspaceID string, dest *agentsv1.BarkDestination) (*agentsv1.BarkDestination, error) {
	id := dest.GetId()
	prev, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	clone := proto.Clone(dest).(*agentsv1.BarkDestination)
	clone.Key = prev.GetKey()
	clone.CreatedAt = prev.GetCreatedAt()
	clone.UpdatedAt = timestamppb.Now()
	spec, err := encode(clone)
	if err != nil {
		return nil, err
	}
	row, err := s.client.BarkDestination.UpdateOneID(id).Where(entdest.WorkspaceID(workspaceID)).SetSpec(spec).Save(ctx)
	if err != nil {
		return nil, mapError(id, err)
	}
	return decode(row)
}

func (s *Store) Delete(ctx context.Context, workspaceID, id string) error {
	if err := s.client.BarkDestination.DeleteOneID(id).Where(entdest.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
		return mapError(id, err)
	}
	return nil
}

func (s *Store) SetCredential(ctx context.Context, workspaceID, id string, cred barkrepo.Credential) (*agentsv1.BarkDestination, error) {
	update := s.client.BarkDestination.UpdateOneID(id).Where(entdest.WorkspaceID(workspaceID))
	if cred.Set() {
		update.SetCredential(cred.Ciphertext).SetCredentialKeyID(cred.KeyID).SetCredentialUpdatedAt(time.Now().UTC())
	} else {
		update.SetCredential("").SetCredentialKeyID("").ClearCredentialUpdatedAt()
	}
	row, err := update.Save(ctx)
	if err != nil {
		return nil, mapError(id, err)
	}
	return decode(row)
}

func (s *Store) GetCredential(ctx context.Context, workspaceID, id string) (barkrepo.Credential, error) {
	row, err := s.find(ctx, workspaceID, id)
	if err != nil {
		return barkrepo.Credential{}, err
	}
	if row.Credential == "" {
		return barkrepo.Credential{}, mapError(id, barkrepo.ErrNoCredential)
	}
	return barkrepo.Credential{Ciphertext: row.Credential, KeyID: row.CredentialKeyID}, nil
}
