package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/agentfile/postgres"
	"go.orx.me/apps/butter/internal/repo/agentfile/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) agentfile.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client, agentfile.NewMemoryContentStore())
	})
}

// contents is a content store that knows its keys and can fail or run code.
type contents struct {
	agentfile.ContentStore
	mu        sync.Mutex
	keys      map[string]bool
	afterPut  func()
	deleteErr error
}

func newContents() *contents {
	return &contents{ContentStore: agentfile.NewMemoryContentStore(), keys: map[string]bool{}}
}

func (c *contents) Put(ctx context.Context, key, content, contentType string) error {
	c.mu.Lock()
	c.keys[key] = true
	c.mu.Unlock()
	err := c.ContentStore.Put(ctx, key, content, contentType)
	if c.afterPut != nil {
		c.afterPut()
	}
	return err
}

func (c *contents) Delete(ctx context.Context, keys []string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := errors.Join(c.deleteErr, ctx.Err()); err != nil {
		return err
	}
	for _, key := range keys {
		delete(c.keys, key)
	}
	return c.ContentStore.Delete(ctx, keys)
}

// orphans returns the keys no version refers to, and those that are missing.
func (c *contents) orphans(t *testing.T, db *sql.DB) (extra, missing []string) {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT content_key FROM agent_file_versions`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	left := map[string]bool{}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key := range c.keys {
		left[key] = true
	}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			t.Fatal(err)
		}
		if !left[key] {
			missing = append(missing, key)
		}
		delete(left, key)
	}
	for key := range left {
		extra = append(extra, key)
	}
	return extra, missing
}

func setup(t *testing.T) (*postgres.Store, *contents, *sql.DB) {
	t.Helper()
	client, db := pgtest.New(t)
	c := newContents()
	s := postgres.New(client, c)
	if _, err := s.CreateSpace(t.Context(), "ws", &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"}); err != nil {
		t.Fatal(err)
	}
	return s, c, db
}

func write(t *testing.T, s *postgres.Store, path, content string) {
	t.Helper()
	if _, err := s.WriteFile(t.Context(), "ws", "docs", path, content, "", nil); err != nil {
		t.Fatalf("WriteFile %s: %v", path, err)
	}
}

func TestDeletingAlsoDeletesTheText(t *testing.T) {
	s, c, db := setup(t)
	for _, path := range []string{"/a", "/a", "/b", "/c", "/c"} {
		write(t, s, path, "text")
	}
	if len(c.keys) != 5 {
		t.Fatalf("5 versions have %d objects", len(c.keys))
	}
	if err := s.DeleteFile(t.Context(), "ws", "docs", "/a"); err != nil {
		t.Fatal(err)
	}
	if extra, missing := c.orphans(t, db); len(c.keys) != 3 || len(extra)+len(missing) != 0 {
		t.Errorf("after DeleteFile: %d objects, %d without a version, %d missing", len(c.keys), len(extra), len(missing))
	}
	if err := s.DeleteSpace(t.Context(), "ws", "docs"); err != nil {
		t.Fatal(err)
	}
	if len(c.keys) != 0 {
		t.Errorf("after DeleteSpace: %d objects", len(c.keys))
	}
}

func TestNothingIsDeletedIfTheTextCannotBe(t *testing.T) {
	s, c, db := setup(t)
	write(t, s, "/a", "text")
	c.deleteErr = errors.New("object store down")
	if err := s.DeleteFile(t.Context(), "ws", "docs", "/a"); !errors.Is(err, c.deleteErr) {
		t.Errorf("DeleteFile: %v", err)
	}
	if err := s.DeleteSpace(t.Context(), "ws", "docs"); !errors.Is(err, c.deleteErr) {
		t.Errorf("DeleteSpace: %v", err)
	}
	if _, content, err := s.ReadFile(t.Context(), "ws", "docs", "/a", 0); err != nil || content != "text" {
		t.Errorf("ReadFile = %q, %v", content, err)
	}
	c.deleteErr = nil
	if err := s.DeleteSpace(t.Context(), "ws", "docs"); err != nil {
		t.Errorf("DeleteSpace, tried again: %v", err)
	}
	if extra, _ := c.orphans(t, db); len(extra) != 0 {
		t.Errorf("objects left: %q", extra)
	}
}

func TestAFailedWriteLeavesNoText(t *testing.T) {
	s, c, _ := setup(t)
	c.afterPut = func() {
		if err := s.DeleteSpace(t.Context(), "ws", "docs"); err != nil {
			t.Error(err)
		}
	}
	if _, err := s.WriteFile(t.Context(), "ws", "docs", "/a", "text", "", nil); !errors.Is(err, agentfile.ErrNotFound) {
		t.Errorf("WriteFile into a space deleted meanwhile: %v, want ErrNotFound", err)
	}
	if len(c.keys) != 0 {
		t.Errorf("%d objects left", len(c.keys))
	}

	s, c, _ = setup(t)
	ctx, cancel := context.WithCancel(t.Context())
	c.afterPut = cancel
	if _, err := s.WriteFile(ctx, "ws", "docs", "/a", "text", "", nil); err == nil {
		t.Error("WriteFile succeeded after its context ended")
	}
	if len(c.keys) != 0 {
		t.Errorf("%d objects left by a cancelled write", len(c.keys))
	}
}

// Writes and deletions of the same files at once must leave every version with
// its text, and no text without a version.
func TestWritesAndDeletionsAtOnce(t *testing.T) {
	s, c, db := setup(t)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			for range 15 {
				path := []string{"/a", "/b"}[i%2]
				var err error
				switch {
				case i < 4:
					_, err = s.WriteFile(t.Context(), "ws", "docs", path, "text", "", nil)
				case i == 4:
					err = s.DeleteFile(t.Context(), "ws", "docs", path)
				default:
					if err = s.DeleteSpace(t.Context(), "ws", "docs"); err == nil {
						_, err = s.CreateSpace(t.Context(), "ws", &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"})
					}
				}
				if err != nil && !errors.Is(err, agentfile.ErrNotFound) {
					t.Errorf("worker %d: %v", i, err)
				}
			}
		})
	}
	wg.Wait()
	if extra, missing := c.orphans(t, db); len(extra)+len(missing) != 0 {
		slices.Sort(extra)
		t.Errorf("%d objects without a version, %d versions without an object: %q %q", len(extra), len(missing), extra, missing)
	}
}
