package postgres_test

import (
	"context"
	"testing"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	configpostgres "go.orx.me/apps/butter/internal/repo/config/postgres"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const deleted = agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED

// The version before deleted_at writes agents without it, before an upgrade and
// while one goes on.
func TestRecordDeletions(t *testing.T) {
	client, db := pgtest.New(t)
	store := configpostgres.New(client, nil)
	at := timestamppb.New(postgres.Now())
	for _, a := range []*agentsv1.Agent{
		{AgentId: "alive"},
		{AgentId: "pretends", Description: `"lifecycleStatus":"AGENT_LIFECYCLE_STATUS_DELETED"`, Metadata: map[string]string{"lifecycleStatus": "AGENT_LIFECYCLE_STATUS_DELETED"}},
		{AgentId: "restored"},
		{AgentId: "deleted", LifecycleStatus: deleted, DeletedAt: at, Description: "\x00"},
		{AgentId: "deleted some time", LifecycleStatus: deleted},
	} {
		a.Name = a.GetAgentId()
		if _, err := store.CreateAgent(t.Context(), "ws", a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE agents SET deleted_at = CASE agent_id WHEN 'restored' THEN now() END`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.RecordDeletions(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n, err := store.CountAgents(t.Context(), "ws"); err != nil || n["ws"] != 3 {
			t.Errorf("CountAgents = %v, %v, want 3", n, err)
		}
	}
	var same bool
	if err := db.QueryRowContext(t.Context(), `SELECT deleted_at = $1 FROM agents WHERE agent_id = 'deleted'`, at.AsTime()).Scan(&same); err != nil || !same {
		t.Errorf("the time of the deletion is another one (%v)", err)
	}
}

// After an upgrade there can be any number of deleted agents.
func TestTheJanitorPurgesInBatches(t *testing.T) {
	client, db := pgtest.New(t)
	store := configpostgres.New(client, nil)
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO agents (workspace_id, agent_id, name, version, spec)
		SELECT 'ws', 'a' || i, 'a' || i, 1, json_build_object('agentId', 'a' || i, 'lifecycleStatus', 'AGENT_LIFECYCLE_STATUS_DELETED', 'deletedAt', to_char(now() + make_interval(secs => i), 'YYYY-MM-DD"T"HH24:MI:SS"Z"'))
		FROM generate_series(1, 560) i`); err != nil {
		t.Fatal(err)
	}
	var purged []string
	janitor := postgres.NewJanitor(db, store.DeletedAgentsTask(func(ctx context.Context, workspaceID string) error {
		ids, err := store.PurgeDeletedAgents(ctx, workspaceID)
		purged = append(purged, ids...)
		return err
	}))
	for _, want := range []int{500, 510, 510} {
		if _, err := janitor.RunOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(purged) != want {
			t.Errorf("%d agents are purged, want %d", len(purged), want)
		}
	}
	for id, want := range map[string]bool{"a1": false, "a510": false, "a511": true, "a560": true} {
		if _, err := store.GetAgent(t.Context(), "ws", id); (err == nil) != want {
			t.Errorf("GetAgent(%s) = %v", id, err)
		}
	}
}
