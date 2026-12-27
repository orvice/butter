// Package postgres implements cryptokey.Repository backed by PostgreSQL. A
// partial unique index allows one active key, so of several Pods creating the
// first key at once, one insert wins and the others read its key.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.orx.me/apps/butter/internal/ent"
	entkey "go.orx.me/apps/butter/internal/ent/cryptomasterkey"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/cryptokey"
)

// Store implements cryptokey.Repository backed by PostgreSQL.
type Store struct {
	client *ent.Client
}

var _ cryptokey.Repository = (*Store)(nil)

func New(client *ent.Client) *Store { return &Store{client: client} }

// EnsureIndexes is a no-op: migrations create the schema.
func (s *Store) EnsureIndexes(context.Context) error { return nil }

func toKey(name string, row *ent.CryptoMasterKey, err error) (cryptokey.MasterKey, error) {
	if ent.IsNotFound(err) {
		err = cryptokey.ErrNotFound
	}
	if err != nil {
		return cryptokey.MasterKey{}, fmt.Errorf("master key %q: %w", name, err)
	}
	return cryptokey.MasterKey{ID: row.ID, Material: row.Material}, nil
}

func (s *Store) active(ctx context.Context) (cryptokey.MasterKey, error) {
	row, err := s.client.CryptoMasterKey.Query().Where(entkey.Active(true)).Only(ctx)
	return toKey("active", row, err)
}

func (s *Store) EnsureActive(ctx context.Context, generate func() (cryptokey.MasterKey, error)) (cryptokey.MasterKey, error) {
	key, err := s.active(ctx)
	if !errors.Is(err, cryptokey.ErrNotFound) {
		return key, err
	}
	key, err = generate()
	if err != nil {
		return cryptokey.MasterKey{}, fmt.Errorf("generate master key: %w", err)
	}
	err = s.client.CryptoMasterKey.Create().
		SetID(key.ID).SetMaterial(key.Material).SetActive(true).SetCreatedAt(time.Now().UTC()).
		Exec(ctx)
	if _, lost := postgres.UniqueViolation(err); lost {
		return s.active(ctx)
	}
	if err != nil {
		return cryptokey.MasterKey{}, fmt.Errorf("store master key: %w", err)
	}
	return key, nil
}

func (s *Store) Get(ctx context.Context, id string) (cryptokey.MasterKey, error) {
	row, err := s.client.CryptoMasterKey.Get(ctx, id)
	return toKey(id, row, err)
}
