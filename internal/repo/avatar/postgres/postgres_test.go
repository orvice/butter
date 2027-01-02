package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/objectstore"
	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/avatar"
	"go.orx.me/apps/butter/internal/repo/avatar/postgres"
	"go.orx.me/apps/butter/internal/repo/avatar/repotest"
)

func open(t *testing.T, objects objectstore.Store) (*postgres.Store, *sql.DB, func(*testing.T)) {
	client, db := pgtest.New(t)
	store := postgres.New(client, objects)
	janitor := pgplumbing.NewJanitor(db, store.CleanupTasks()...)
	return store, db, func(t *testing.T) {
		t.Helper()
		if _, err := janitor.RunOnce(t.Context()); err != nil {
			t.Errorf("clean up: %v", err)
		}
	}
}

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T, objects objectstore.Store) repotest.Fixture {
		store, _, cleanup := open(t, objects)
		return repotest.Fixture{Repository: store, Cleanup: cleanup}
	})
}

// hooked runs something after an upload.
type hooked struct {
	*objectstore.Memory
	stored    func()
	deleteErr error
}

func (h *hooked) Put(ctx context.Context, key, contentType string, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer h.stored()
	return h.Memory.Put(ctx, key, contentType, data)
}

func (h *hooked) Delete(ctx context.Context, keys []string) error {
	if h.deleteErr != nil {
		return h.deleteErr
	}
	return h.Memory.Delete(ctx, keys)
}

var ws = avatar.Owner{WorkspaceID: "ws"}

func count(t *testing.T, db *sql.DB, where string) (n int) {
	t.Helper()
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM avatars WHERE `+where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Otherwise clients that leave could have any number of objects stored that stay for
// as long as an upload may take.
func TestAnUploadOutlivesItsClient(t *testing.T) {
	ctx, leave := context.WithCancel(t.Context())
	objects := &hooked{Memory: objectstore.NewMemory(), stored: leave}
	store, db, cleanup := open(t, objects)
	if err := store.Store(ctx, ws, avatar.Picture{Key: "a/1.png"}, nil); err != nil {
		t.Errorf("Store = %v", err)
	}
	cleanup(t)
	if objects.Len() != 1 || count(t, db, "delete_after IS NULL") != 1 {
		t.Errorf("there are %d objects, and %d rows that are kept", objects.Len(), count(t, db, "delete_after IS NULL"))
	}
}

// A process can die between the upload and its record, and an upload can take longer
// than it may.
func TestAnUploadWithoutAnEndIsDeleted(t *testing.T) {
	objects := &hooked{Memory: objectstore.NewMemory()}
	store, db, cleanup := open(t, objects)
	objects.stored = func() {
		if count(t, db, "delete_after > now() + interval '50 minutes'") != 1 {
			t.Error("the object has no row that expires")
		}
		cleanup(t)
		if objects.Len() != 1 {
			t.Error("the object was deleted during its upload")
		}
		if _, err := db.ExecContext(t.Context(), `UPDATE avatars SET delete_after = $1`, time.Now().Add(-time.Second)); err != nil {
			t.Error(err)
		}
		cleanup(t)
	}
	if err := store.Store(t.Context(), ws, avatar.Picture{Key: "a/1.png"}, nil); err == nil {
		t.Error("an avatar that was deleted meanwhile counts as stored")
	}
	if objects.Len() != 0 || count(t, db, "true") != 0 {
		t.Errorf("there are %d objects and %d rows", objects.Len(), count(t, db, "true"))
	}
}

func TestObjectsThatCannotBeDeletedStayKnown(t *testing.T) {
	objects := &hooked{Memory: objectstore.NewMemory(), stored: func() {}, deleteErr: errors.New("out of reach")}
	store, db, cleanup := open(t, objects)
	if err := store.Store(t.Context(), ws, avatar.Picture{Key: "a/1.png"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteWorkspace(t.Context(), "ws"); err != nil {
		t.Fatal(err)
	}
	if _, err := pgplumbing.NewJanitor(db, store.CleanupTasks()...).RunOnce(t.Context()); err == nil {
		t.Error("the cleanup does not report that the object store is out of reach")
	}
	if count(t, db, "true") != 1 {
		t.Error("the row is gone, and the object is not")
	}
	objects.deleteErr = nil
	cleanup(t)
	if objects.Len() != 0 || count(t, db, "true") != 0 {
		t.Errorf("there are %d objects and %d rows", objects.Len(), count(t, db, "true"))
	}
}

// Without one, the pictures of all users would go.
func TestDeletingTheIconsOfNoWorkspaceIsRefused(t *testing.T) {
	store, _, _ := open(t, objectstore.NewMemory())
	if err := store.DeleteWorkspace(t.Context(), ""); err == nil {
		t.Error("no error")
	}
}
