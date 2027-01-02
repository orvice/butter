// Package postgres implements avatar.Repository with the record in PostgreSQL.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"butterfly.orx.me/core/log"
	entsql "entgo.io/ent/dialect/sql"

	"go.orx.me/apps/butter/internal/ent"
	entavatar "go.orx.me/apps/butter/internal/ent/avatar"
	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/avatar"
)

// The object store and the database share no transaction, so each object has a row
// for as long as it can be there, as in the store of sessions:
//
//	before the upload    a row that expires after uploadGrace
//	after it             the row stops expiring
//	when it is surplus   the row expires at once
//
// The cleanup task deletes the objects of expired rows, then the rows.
const (
	// uploadGrace is how long an upload may take if the process does not see its end.
	uploadGrace = time.Hour
	// uploadTimeout bounds an upload, and what follows it.
	uploadTimeout = time.Minute
	// deleteBatch is how many objects the cleanup task deletes at a time.
	deleteBatch = 500
)

type Store struct {
	client  *ent.Client
	objects objectstore.Store
}

var _ avatar.Repository = (*Store)(nil)

// New returns a store for the pictures in objects, which is nil without a bucket.
func New(client *ent.Client, objects objectstore.Store) *Store {
	return &Store{client: client, objects: objects}
}

// Store goes on without its client. Otherwise clients that leave could have any number
// of objects stored, which would stay until their rows expire.
func (s *Store) Store(ctx context.Context, owner avatar.Owner, picture avatar.Picture, inUse []string) error {
	if s.objects == nil {
		return avatar.ErrNoBucket
	}
	now := postgres.Now()
	if err := s.client.Avatar.Create().
		SetID(picture.Key).SetWorkspaceID(owner.WorkspaceID).SetUserID(owner.UserID).SetSize(int64(len(picture.Data))).
		SetCreatedAt(now).SetDeleteAfter(now.Add(uploadGrace)).Exec(ctx); err != nil {
		return fmt.Errorf("register avatar: %w", err)
	}
	ctx = context.WithoutCancel(ctx)
	upload, cancel := context.WithTimeout(ctx, uploadTimeout)
	defer cancel()
	err := s.objects.Put(upload, picture.Key, picture.ContentType, picture.Data)
	if err == nil {
		err = s.keep(upload, owner, picture, inUse)
	}
	if err != nil {
		s.expire(ctx, picture.Key) // it can be there even so
		return fmt.Errorf("store avatar: %w", err)
	}
	return nil
}

// keep has a picture that was uploaded stay, and those expire that are surplus now.
func (s *Store) keep(ctx context.Context, owner avatar.Owner, picture avatar.Picture, inUse []string) error {
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// One at a time, or uploads at the same time would not see each other.
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "avatars "+owner.WorkspaceID+"/"+owner.UserID); err != nil {
			return err
		}
		n, err := tx.Avatar.Update().Where(entavatar.ID(picture.Key)).ClearDeleteAfter().Save(ctx)
		if err != nil {
			return err
		}
		if n != 1 {
			return errors.New("it was cleaned up: storing it took too long")
		}
		keys, err := tx.Avatar.Query().
			Where(entavatar.WorkspaceID(owner.WorkspaceID), entavatar.UserID(owner.UserID), entavatar.DeleteAfterIsNil()).
			Order(entavatar.ByCreatedAt(entsql.OrderDesc()), entavatar.ByID(entsql.OrderDesc())).IDs(ctx)
		if err != nil {
			return err
		}
		surplus := avatar.Surplus(keys, inUse)
		if len(surplus) == 0 {
			return nil
		}
		return tx.Avatar.Update().Where(entavatar.IDIn(surplus...)).SetDeleteAfter(postgres.Now()).Exec(ctx)
	})
}

// expire has the cleanup task delete an object with its next pass.
func (s *Store) expire(ctx context.Context, key string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := s.client.Avatar.Update().Where(entavatar.ID(key)).SetDeleteAfter(postgres.Now()).Exec(ctx); err != nil {
		log.FromContext(ctx).Warn("the object of a failed avatar upload stays for an hour", "key", key, "err", err)
	}
}

// DeleteWorkspace leaves an upload that is under way alone. Its row expires by itself,
// or a later call finds it: deleted workspaces are erased again for a day.
func (s *Store) DeleteWorkspace(ctx context.Context, workspaceID string) error {
	if workspaceID == "" {
		return errors.New("delete avatars: a workspace is required") // the empty one has those of the users
	}
	if err := s.client.Avatar.Update().Where(entavatar.WorkspaceID(workspaceID), entavatar.DeleteAfterIsNil()).
		SetDeleteAfter(postgres.Now()).Exec(ctx); err != nil {
		return fmt.Errorf("delete avatars of workspace %q: %w", workspaceID, err)
	}
	return nil
}

// CleanupTasks delete the pictures that are due.
func (s *Store) CleanupTasks() []postgres.CleanupTask {
	return []postgres.CleanupTask{{Name: "surplus avatars", Run: func(ctx context.Context, conn *sql.Conn) (int64, error) {
		var total int64
		for {
			n, err := s.deleteExpired(ctx, conn)
			total += int64(n)
			if err != nil || n < deleteBatch {
				return total, err
			}
		}
	}}}
}

// deleteExpired deletes objects, then their rows, which stay locked in between, so that
// an upload does not keep an object that is being deleted.
func (s *Store) deleteExpired(ctx context.Context, conn *sql.Conn) (int, error) {
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM avatars WHERE delete_after <= now() ORDER BY delete_after LIMIT $1 FOR UPDATE SKIP LOCKED`, deleteBatch)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return 0, err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil || len(keys) == 0 {
		return 0, err
	}
	if s.objects == nil {
		return 0, avatar.ErrNoBucket
	}
	if err := s.objects.Delete(ctx, keys); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM avatars WHERE id = ANY($1)`, keys); err != nil {
		return 0, err
	}
	return len(keys), tx.Commit()
}
