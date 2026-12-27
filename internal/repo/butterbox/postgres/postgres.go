// Package postgres implements butterbox.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entbox "go.orx.me/apps/butter/internal/ent/butterbox"
	"go.orx.me/apps/butter/internal/postgres"
	butterboxrepo "go.orx.me/apps/butter/internal/repo/butterbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements butterbox.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ butterboxrepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func mapError(id string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		err = butterboxrepo.ErrAlreadyExists
	} else if ent.IsNotFound(err) {
		err = butterboxrepo.ErrNotFound
	}
	return fmt.Errorf("butterbox %q: %w", id, err)
}

func decode(row *ent.ButterBox) (*agentsv1.ButterBox, error) {
	box := &agentsv1.ButterBox{}
	if err := postgres.DecodeSpec(row.Spec, box); err != nil {
		return nil, fmt.Errorf("unmarshal butterbox %q: %w", row.ID, err)
	}
	box.WorkspaceId = row.WorkspaceID
	box.CredentialSet = row.Credential != ""
	box.CredentialUpdatedAt = nil
	if row.CredentialUpdatedAt != nil {
		box.CredentialUpdatedAt = timestamppb.New(*row.CredentialUpdatedAt)
	}
	return box, nil
}

// encode strips the derived fields, so the payload can never contradict the
// columns they come from.
func encode(box *agentsv1.ButterBox) ([]byte, error) {
	stored := proto.Clone(box).(*agentsv1.ButterBox)
	stored.WorkspaceId = ""
	stored.CredentialSet = false
	stored.CredentialUpdatedAt = nil
	spec, err := postgres.EncodeSpec(stored)
	if err != nil {
		return nil, fmt.Errorf("marshal butterbox %q: %w", box.GetId(), err)
	}
	return spec, nil
}

func (s *Store) find(ctx context.Context, workspaceID, id string) (*ent.ButterBox, error) {
	row, err := s.client.ButterBox.Query().Where(entbox.ID(id), entbox.WorkspaceID(workspaceID)).Only(ctx)
	if err != nil {
		return nil, mapError(id, err)
	}
	return row, nil
}

func (s *Store) List(ctx context.Context, workspaceID string) ([]*agentsv1.ButterBox, error) {
	rows, err := s.client.ButterBox.Query().Where(entbox.WorkspaceID(workspaceID)).Order(entbox.ByName()).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list butterboxes: %w", err)
	}
	out := make([]*agentsv1.ButterBox, 0, len(rows))
	for _, row := range rows {
		box, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, box)
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, workspaceID, id string) (*agentsv1.ButterBox, error) {
	row, err := s.find(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	return decode(row)
}

func (s *Store) Create(ctx context.Context, workspaceID string, box *agentsv1.ButterBox, cred butterboxrepo.Credential) (*agentsv1.ButterBox, error) {
	now := time.Now().UTC()
	clone := proto.Clone(box).(*agentsv1.ButterBox)
	clone.CreatedAt = timestamppb.New(now)
	clone.UpdatedAt = clone.CreatedAt
	spec, err := encode(clone)
	if err != nil {
		return nil, err
	}
	create := s.client.ButterBox.Create().
		SetID(clone.GetId()).SetWorkspaceID(workspaceID).SetName(clone.GetName()).SetSpec(spec)
	if cred.Set() {
		create.SetCredential(cred.Ciphertext).SetCredentialKeyID(cred.KeyID).SetCredentialUpdatedAt(now)
	}
	row, err := create.Save(ctx)
	if err != nil {
		return nil, mapError(clone.GetId(), err)
	}
	return decode(row)
}

func (s *Store) Update(ctx context.Context, workspaceID string, box *agentsv1.ButterBox) (*agentsv1.ButterBox, error) {
	id := box.GetId()
	prev, err := s.Get(ctx, workspaceID, id)
	if err != nil {
		return nil, err
	}
	clone := proto.Clone(box).(*agentsv1.ButterBox)
	clone.CreatedAt = prev.GetCreatedAt()
	clone.UpdatedAt = timestamppb.Now()
	spec, err := encode(clone)
	if err != nil {
		return nil, err
	}
	row, err := s.client.ButterBox.UpdateOneID(id).Where(entbox.WorkspaceID(workspaceID)).SetName(clone.GetName()).SetSpec(spec).Save(ctx)
	if err != nil {
		return nil, mapError(id, err)
	}
	return decode(row)
}

func (s *Store) Delete(ctx context.Context, workspaceID, id string) error {
	if err := s.client.ButterBox.DeleteOneID(id).Where(entbox.WorkspaceID(workspaceID)).Exec(ctx); err != nil {
		return mapError(id, err)
	}
	return nil
}

func (s *Store) SetCredential(ctx context.Context, workspaceID, id string, cred butterboxrepo.Credential) (*agentsv1.ButterBox, error) {
	update := s.client.ButterBox.UpdateOneID(id).Where(entbox.WorkspaceID(workspaceID))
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

func (s *Store) GetCredential(ctx context.Context, workspaceID, id string) (butterboxrepo.Credential, error) {
	row, err := s.find(ctx, workspaceID, id)
	if err != nil {
		return butterboxrepo.Credential{}, err
	}
	if row.Credential == "" {
		return butterboxrepo.Credential{}, mapError(id, butterboxrepo.ErrNoCredential)
	}
	return butterboxrepo.Credential{Ciphertext: row.Credential, KeyID: row.CredentialKeyID}, nil
}
