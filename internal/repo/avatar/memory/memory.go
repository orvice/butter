// Package memory implements avatar.Repository with the record in memory. After a
// restart nobody knows what is in the bucket.
package memory

import (
	"context"
	"errors"
	"slices"
	"sync"

	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/repo/avatar"
)

type Store struct {
	objects objectstore.Store

	mu   sync.Mutex
	keys map[avatar.Owner][]string // the newest first
}

var _ avatar.Repository = (*Store)(nil)

// New returns a store for the pictures in objects, which is nil without a bucket.
func New(objects objectstore.Store) *Store {
	return &Store{objects: objects, keys: map[avatar.Owner][]string{}}
}

func (s *Store) Store(ctx context.Context, owner avatar.Owner, picture avatar.Picture, inUse []string) error {
	if s.objects == nil {
		return avatar.ErrNoBucket
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.objects.Put(ctx, picture.Key, picture.ContentType, picture.Data); err != nil {
		// It can be there even so.
		return errors.Join(err, s.objects.Delete(context.WithoutCancel(ctx), []string{picture.Key}))
	}
	s.keys[owner] = slices.Insert(s.keys[owner], 0, picture.Key)
	return s.delete(ctx, owner, avatar.Surplus(s.keys[owner], inUse))
}

func (s *Store) delete(ctx context.Context, owner avatar.Owner, keys []string) error {
	if len(keys) == 0 {
		return nil
	}
	if err := s.objects.Delete(ctx, keys); err != nil {
		return err
	}
	s.keys[owner] = slices.DeleteFunc(s.keys[owner], func(key string) bool { return slices.Contains(keys, key) })
	return nil
}

func (s *Store) DeleteWorkspace(ctx context.Context, workspaceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	owner := avatar.Owner{WorkspaceID: workspaceID}
	return s.delete(ctx, owner, slices.Clone(s.keys[owner]))
}
