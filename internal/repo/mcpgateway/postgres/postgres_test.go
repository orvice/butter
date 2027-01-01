package postgres_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	pgplumbing "go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/mcpgateway/postgres"
	"go.orx.me/apps/butter/internal/repo/mcpgateway/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repotest.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

func TestCleanupDeletesExpiredCalls(t *testing.T) {
	client, db := pgtest.New(t)
	store := postgres.New(client)
	now := time.Now()
	// When a call started does not matter: servers keep their calls for
	// different times.
	for id, expiresAt := range map[string]time.Time{"expired": now.Add(-time.Minute), "kept": now.Add(time.Minute)} {
		if err := store.RecordCall(t.Context(), &agentsv1.MCPGatewayCall{
			Id: id, WorkspaceId: "ws", StartedAt: timestamppb.New(now.AddDate(0, 0, -40)), ExpiresAt: timestamppb.New(expiresAt),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if ran, err := pgplumbing.NewJanitor(db, postgres.CleanupTasks()...).RunOnce(t.Context()); err != nil || !ran {
		t.Fatalf("RunOnce = %v, %v", ran, err)
	}
	if left, err := client.MCPGatewayCall.Query().IDs(t.Context()); err != nil || len(left) != 1 || left[0] != "kept" {
		t.Errorf("calls left = %v, %v, want only the one that has not expired", left, err)
	}
}
