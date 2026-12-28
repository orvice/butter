package postgres_test

import (
	"fmt"
	"sync"
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/repocache"
	"go.orx.me/apps/butter/internal/repo/repocache/postgres"
	"go.orx.me/apps/butter/internal/repo/repocache/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repocache.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

// Two synchronizations of a workspace at once leave one whole snapshot.
func TestConcurrentSynchronizationsLeaveOneSnapshot(t *testing.T) {
	ctx := t.Context()
	client, db := pgtest.New(t)
	s := postgres.New(client)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Go(func() {
			path := fmt.Sprintf("%d.md", i)
			if err := s.PutSnapshot(ctx, "ws", repocache.SnapshotMetadata{CommitSHA: path},
				[]*agentsv1.RepoCacheEntry{{Path: path}}, []repocache.CachedBlob{{Path: path, Content: []byte("x")}}); err != nil {
				t.Errorf("PutSnapshot %d: %v", i, err)
			}
		})
	}
	wg.Wait()
	metadata, err := s.GetMetadata(ctx, "ws")
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := s.ListEntries(ctx, "ws", metadata.SnapshotID, ""); err != nil || len(entries) != 1 || entries[0].GetPath() != metadata.CommitSHA {
		t.Errorf("the snapshot of %s holds %v, %v", metadata.CommitSHA, entries, err)
	}
	var files int
	if err := db.QueryRow("SELECT count(*) FROM repo_cache_files").Scan(&files); err != nil || files != 1 {
		t.Errorf("%d files left, %v, want 1", files, err)
	}
}

func TestContentWithoutAnEntryIsRefused(t *testing.T) {
	client, _ := pgtest.New(t)
	if err := postgres.New(client).PutSnapshot(t.Context(), "ws", repocache.SnapshotMetadata{}, nil, []repocache.CachedBlob{{Path: "a.md"}}); err == nil {
		t.Error("content nobody can list was accepted")
	}
}
