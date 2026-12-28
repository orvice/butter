package postgres_test

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/invocation"
	"go.orx.me/apps/butter/internal/repo/invocation/postgres"
	"go.orx.me/apps/butter/internal/repo/invocation/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	running   = agentsv1.InvocationStatus_INVOCATION_STATUS_RUNNING
	succeeded = agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED
	failed    = agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repotest.Open {
		client, _ := pgtest.New(t)
		return func(owner string) invocation.Repository { return postgres.New(client).WithOwner(owner) }
	})
}

func invocationOf(id string, status agentsv1.InvocationStatus) *agentsv1.Invocation {
	return &agentsv1.Invocation{Id: id, WorkspaceId: "ws", AppName: "plane", Status: status, StartedAt: timestamppb.Now()}
}

func TestInvocationsExpireOnceTheyEnded(t *testing.T) {
	ctx := t.Context()
	client, db := pgtest.New(t)
	s := postgres.New(client)
	for id, status := range map[string]agentsv1.InvocationStatus{"ended": succeeded, "stuck": running, "changed": failed, "recent": succeeded} {
		if err := s.Save(ctx, invocationOf(id, status)); err != nil {
			t.Fatal(err)
		}
	}
	// Fences a save that may still come, although it never started.
	if err := s.FailActive(ctx, "ws", "placeholder", "plane", "lease lost"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE invocations SET started_at = now() - interval '91 days' WHERE id IN ('ended', 'stuck', 'changed')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE invocations SET updated_at = now() - interval '91 days' WHERE id IN ('ended', 'stuck')`); err != nil {
		t.Fatal(err)
	}
	left := func(retention time.Duration) string {
		t.Helper()
		if _, err := pgplumbing.NewJanitor(db, postgres.CleanupTasks(retention)...).RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		var ids string
		if err := db.QueryRow("SELECT string_agg(id, ' ' ORDER BY id) FROM invocations").Scan(&ids); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if got := left(0); got != "changed ended placeholder recent stuck" {
		t.Errorf("without retention: %s", got)
	}
	if got := left(90 * 24 * time.Hour); got != "changed placeholder recent stuck" {
		t.Errorf("after 90 days: %s", got)
	}
}

func TestManyLostRunsAreFailedInOneSweep(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	lost := postgres.New(client).WithOwner("gone")
	const runs = 450
	for i := range runs {
		if err := lost.Save(ctx, invocationOf(fmt.Sprint(i), running)); err != nil {
			t.Fatal(err)
		}
	}
	// Every Pod sweeps; each record is failed once.
	var (
		mu    sync.Mutex
		total int64
		wg    sync.WaitGroup
	)
	for range 3 {
		wg.Go(func() {
			n, err := postgres.New(client).MarkStaleRunning(ctx, invocation.StaleSelection{LostOwners: []string{"gone"}})
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += n
			mu.Unlock()
		})
	}
	wg.Wait()
	if total != runs {
		t.Errorf("%d records failed, want %d", total, runs)
	}
}

// The recovery of a lost lease and the former holder's last save race; whatever
// the order, the record ends as the recovery left it or as it already had ended.
func TestRecoveryRacesWithALateSave(t *testing.T) {
	ctx := t.Context()
	client, _ := pgtest.New(t)
	s := postgres.New(client)
	for round := range 40 {
		id := fmt.Sprint(round)
		if round%2 == 0 { // the holder may not have saved anything yet
			if err := s.Save(ctx, invocationOf(id, running)); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := s.FailActive(ctx, "ws", id, "plane", "lease lost"); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if err := s.Save(ctx, invocationOf(id, succeeded)); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
		settled, err := s.GetAcrossWorkspaces(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Save(ctx, invocationOf(id, running)); err != nil {
			t.Fatal(err)
		}
		after, err := s.GetAcrossWorkspaces(ctx, id)
		if err != nil || after.GetStatus() != settled.GetStatus() || (after.GetStatus() != failed && after.GetStatus() != succeeded) {
			t.Fatalf("round %d: %v became %v, %v", round, settled.GetStatus(), after.GetStatus(), err)
		}
	}
}

func TestTheOwnerStaysOutOfTheRecord(t *testing.T) {
	client, db := pgtest.New(t)
	if err := postgres.New(client).WithOwner("pod-a").Save(t.Context(), invocationOf("a", running)); err != nil {
		t.Fatal(err)
	}
	var owner, spec string
	if err := db.QueryRow("SELECT owner, spec FROM invocations").Scan(&owner, &spec); err != nil || owner != "pod-a" || strings.Contains(spec, "pod-a") {
		t.Errorf("owner = %q, spec = %s, %v", owner, spec, err)
	}
}
