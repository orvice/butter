// Package postgres implements githost.Repository backed by PostgreSQL.
package postgres

import (
	"context"
	"fmt"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entgithost "go.orx.me/apps/butter/internal/ent/githost"
	"go.orx.me/apps/butter/internal/postgres"
	githostrepo "go.orx.me/apps/butter/internal/repo/githost"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements githost.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ githostrepo.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func mapError(id string, err error) error {
	if _, dup := postgres.UniqueViolation(err); dup {
		return fmt.Errorf("git host %q: %w", id, githostrepo.ErrAlreadyExists)
	}
	if ent.IsNotFound(err) {
		return fmt.Errorf("git host %q: %w", id, githostrepo.ErrNotFound)
	}
	return fmt.Errorf("git host %q: %w", id, err)
}

func decode(row *ent.GitHost) (*agentsv1.GitHost, error) {
	h := &agentsv1.GitHost{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(row.Spec, h); err != nil {
		return nil, fmt.Errorf("unmarshal git host %q: %w", row.ID, err)
	}
	return h, nil
}

func (s *Store) List(ctx context.Context) ([]*agentsv1.GitHost, error) {
	rows, err := s.client.GitHost.Query().
		Order(entgithost.ByName(), entgithost.ByID()).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list git hosts: %w", err)
	}
	out := make([]*agentsv1.GitHost, 0, len(rows))
	for _, row := range rows {
		h, err := decode(row)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, nil
}

func (s *Store) Get(ctx context.Context, id string) (*agentsv1.GitHost, error) {
	row, err := s.client.GitHost.Get(ctx, id)
	if err != nil {
		return nil, mapError(id, err)
	}
	return decode(row)
}

func (s *Store) Create(ctx context.Context, host *agentsv1.GitHost) (*agentsv1.GitHost, error) {
	clone := proto.Clone(host).(*agentsv1.GitHost)
	now := timestamppb.New(time.Now().UTC())
	clone.CreatedAt = now
	clone.UpdatedAt = now
	spec, err := protojson.Marshal(clone)
	if err != nil {
		return nil, fmt.Errorf("marshal git host %q: %w", clone.GetId(), err)
	}
	if err := s.client.GitHost.Create().
		SetID(clone.GetId()).SetName(clone.GetName()).SetSpec(spec).
		Exec(ctx); err != nil {
		return nil, mapError(clone.GetId(), err)
	}
	return clone, nil
}

func (s *Store) Update(ctx context.Context, host *agentsv1.GitHost) (*agentsv1.GitHost, error) {
	prev, err := s.Get(ctx, host.GetId())
	if err != nil {
		return nil, err
	}
	clone := proto.Clone(host).(*agentsv1.GitHost)
	clone.CreatedAt = prev.GetCreatedAt()
	clone.UpdatedAt = timestamppb.New(time.Now().UTC())
	spec, err := protojson.Marshal(clone)
	if err != nil {
		return nil, fmt.Errorf("marshal git host %q: %w", clone.GetId(), err)
	}
	if err := s.client.GitHost.UpdateOneID(clone.GetId()).
		SetName(clone.GetName()).SetSpec(spec).
		Exec(ctx); err != nil {
		return nil, mapError(clone.GetId(), err)
	}
	return clone, nil
}

func (s *Store) Delete(ctx context.Context, id string) error {
	if err := s.client.GitHost.DeleteOneID(id).Exec(ctx); err != nil {
		return mapError(id, err)
	}
	return nil
}
