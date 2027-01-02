package postgres_test

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/agentfile/postgres"
	"go.orx.me/apps/butter/internal/repo/agentfile/repotest"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) agentfile.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client, agentfile.NewMemoryContentStore())
	})
}

func TestStorage(t *testing.T) {
	repotest.RunStorage(t, func(t *testing.T) (agentfile.Repository, quota.Repository) {
		client, _ := pgtest.New(t)
		return postgres.New(client, agentfile.NewMemoryContentStore()), quotapostgres.New(client)
	})
}

// contents is a content store that knows its keys and can fail or run code.
type contents struct {
	agentfile.ContentStore
	mu        sync.Mutex
	keys      map[string]bool
	afterPut  func()
	putErr    error // although the text is stored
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
	return cmp.Or(err, c.putErr, ctx.Err()) // as a client that does not read the answer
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

	c.putErr = errors.New("no answer")
	if _, err := s.WriteFile(t.Context(), "ws", "docs", "/a", "text", "", nil); !errors.Is(err, c.putErr) {
		t.Errorf("WriteFile = %v, want %v", err, c.putErr)
	}
	if len(c.keys) != 0 {
		t.Errorf("%d objects left by an upload whose end is not known", len(c.keys))
	}
}

// cleanup makes one pass of the janitor.
func cleanup(t *testing.T, s *postgres.Store, db *sql.DB) error {
	t.Helper()
	_, err := pgplumbing.NewJanitor(db, s.CleanupTasks()...).RunOnce(t.Context())
	return err
}

func TestTheTextOfDroppedVersionsIsDeleted(t *testing.T) {
	s, c, db := setup(t)
	for range 21 {
		write(t, s, "/a", "text")
	}
	c.deleteErr = errors.New("object store down")
	if err := cleanup(t, s, db); !errors.Is(err, c.deleteErr) {
		t.Errorf("the janitor says %v", err)
	}
	if extra, missing := c.orphans(t, db); len(c.keys) != 21 || len(extra)+len(missing) != 0 {
		t.Errorf("while the object store is down there are %d texts, %d of them unknown, %d missing", len(c.keys), len(extra), len(missing))
	}
	c.deleteErr = nil
	if err := cleanup(t, s, db); err != nil {
		t.Fatal(err)
	}
	if extra, missing := c.orphans(t, db); len(c.keys) != 20 || len(extra)+len(missing) != 0 {
		t.Errorf("afterwards there are %d texts, %d of them unknown, %d missing", len(c.keys), len(extra), len(missing))
	}
	if _, content, err := s.ReadFile(t.Context(), "ws", "docs", "/a", 2); err != nil || content != "text" {
		t.Errorf("the oldest version left = %q, %v", content, err)
	}

	// The janitor has not been there yet when the file is deleted.
	write(t, s, "/a", "text")
	if err := s.DeleteFile(t.Context(), "ws", "docs", "/a"); err != nil || len(c.keys) != 0 {
		t.Errorf("after DeleteFile there are %d texts, %v", len(c.keys), err)
	}
}

// A file can have any number of versions from before they were limited.
func TestOldVersionsAreDroppedAfterAnUpgrade(t *testing.T) {
	s, c, db := setup(t)
	write(t, s, "/old", "text")
	write(t, s, "/young", "text")
	const versions = 2600 // more than two batches
	if _, err := db.ExecContext(t.Context(), `WITH old AS (UPDATE agent_files SET version = $1::int, content_key = 'v' || $1::int WHERE path = '/old' RETURNING id)
		INSERT INTO agent_file_versions (file_id, created_at, version, content_key, content_type, size_bytes) SELECT id, now(), v, 'v' || v, '', 4 FROM old, generate_series(2, $1::int) v`, versions); err != nil {
		t.Fatal(err)
	}
	for v := 2; v <= versions; v++ {
		if err := c.Put(t.Context(), fmt.Sprint("v", v), "text", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := cleanup(t, s, db); err != nil {
		t.Fatal(err)
	}
	if extra, missing := c.orphans(t, db); len(c.keys) != 20+1 || len(extra)+len(missing) != 0 {
		t.Errorf("there are %d texts, %d of them unknown, %d missing", len(c.keys), len(extra), len(missing))
	}
	for version, want := range map[int64]error{versions - 20: agentfile.ErrNotFound, versions - 19: nil, versions: nil} {
		if _, _, err := s.ReadFile(t.Context(), "ws", "docs", "/old", version); !errors.Is(err, want) {
			t.Errorf("version %d: %v, want %v", version, err, want)
		}
	}
}

func TestARefusedWriteLeavesNoText(t *testing.T) {
	client, db := pgtest.New(t)
	c := newContents()
	s := postgres.New(client, c)
	if _, err := s.CreateSpace(t.Context(), "ws", &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"}); err != nil {
		t.Fatal(err)
	}
	if _, err := quotapostgres.New(client).Change(t.Context(), "ws", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: 5}}, nil); err != nil {
		t.Fatal(err)
	}
	write(t, s, "/a", "text")
	var exceeded *quota.ExceededError
	if _, err := s.WriteFile(t.Context(), "ws", "docs", "/a", "text", "", nil); !errors.As(err, &exceeded) {
		t.Errorf("WriteFile = %v", err)
	}
	if extra, missing := c.orphans(t, db); len(c.keys) != 1 || len(extra)+len(missing) != 0 {
		t.Errorf("there are %d texts, %d of them unknown, %d missing", len(c.keys), len(extra), len(missing))
	}
}

// Writes and deletions of the same files at once, and the janitor, must leave every
// version with its text, and no text without a version.
// inTurn is a store with a limit, and the turn of the workspace "ws" is taken, as by a
// write of another Pod, until done.
func inTurn(t *testing.T) (s *postgres.Store, c *contents, db *sql.DB, done func()) {
	t.Helper()
	client, db := pgtest.New(t)
	c = newContents()
	s = postgres.New(client, c)
	if _, err := quotapostgres.New(client).Change(t.Context(), "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: 1000}}, nil); err != nil {
		t.Fatal(err)
	}
	for _, ws := range []string{"ws", "other"} {
		if _, err := s.CreateSpace(t.Context(), ws, &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := client.Tx(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Rollback() })
	if err := quotapostgres.CheckStorage(t.Context(), first, "ws", 1); err != nil {
		t.Fatal(err)
	}
	return s, c, db, func() {
		if err := first.Rollback(); err != nil {
			t.Error(err)
		}
	}
}

func TestAWriteThatIsRecordedDoesNotEndWithItsClient(t *testing.T) {
	s, c, db, done := inTurn(t)
	ctx, leave := context.WithCancel(t.Context())
	written := make(chan error)
	go func() {
		_, err := s.WriteFile(ctx, "ws", "docs", "a", "text", "", nil)
		written <- err
	}()
	time.Sleep(300 * time.Millisecond) // until it waits for its turn
	leave()
	done()
	if err := <-written; err != nil {
		t.Errorf("WriteFile = %v", err)
	}
	if extra, missing := c.orphans(t, db); len(extra)+len(missing) > 0 {
		t.Errorf("there is the text of %v, and that of %v is missing", extra, missing)
	}
}

// Writes take turns in a workspace with a limit. Those who wait must leave connections
// for everybody else.
func TestWritesThatWaitLeaveConnections(t *testing.T) {
	s, _, db, done := inTurn(t)
	db.SetMaxOpenConns(5)
	var writes sync.WaitGroup
	for i := range 20 {
		writes.Go(func() {
			if _, err := s.WriteFile(t.Context(), "ws", "docs", fmt.Sprint(i), "text", "", nil); err != nil {
				t.Errorf("writing: %v", err)
			}
		})
	}
	time.Sleep(300 * time.Millisecond) // until they wait
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := s.WriteFile(ctx, "other", "docs", "a", "text", "", nil); err != nil {
		t.Errorf("another workspace has to wait: %v", err)
	}
	done()
	writes.Wait()
}

func TestWritesAndDeletionsAtOnce(t *testing.T) {
	s, c, db := setup(t)
	var wg sync.WaitGroup
	for i := range 7 {
		wg.Go(func() {
			for n := range 15 {
				path := []string{"/a", "/b"}[i%2]
				var err error
				switch {
				case i == 6:
					err = cleanup(t, s, db)
				case i >= 4 && n%5 > 0: // or no file would get to 20 versions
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
