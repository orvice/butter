package postgres_test

import (
	"fmt"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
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
	operations := func(where string) (n int) {
		t.Helper()
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM agent_operations WHERE `+where).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// A Pod of the earlier version does not fill in agent_id. The request can have
	// one, too.
	if _, err := db.ExecContext(t.Context(), `
		INSERT INTO agent_operations (workspace_id, operation_id, status, created_at, spec)
		SELECT 'ws', id, 4, now(), json_build_object('id', id, 'agentId', id, 'requestJson', '{"agentId":"a560"}') FROM unnest(ARRAY['a1', 'a560']) id`); err != nil {
		t.Fatal(err)
	}
	janitor := postgres.NewJanitor(db, store.DeletedAgentsTask())
	for _, want := range []int{60, 50, 50} {
		if _, err := janitor.RunOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		var left int
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM agents`).Scan(&left); err != nil || left != want {
			t.Errorf("%d agents are left, %v, want %d", left, err, want)
		}
	}
	if purged, kept := operations(`agent_id = 'a1'`), operations(`agent_id = 'a560'`); purged != 0 || kept != 1 || operations(`true`) != 1 {
		t.Errorf("there are %d operations of a purged agent and %d of one that is kept", purged, kept)
	}
	for id, want := range map[string]bool{"a1": false, "a510": false, "a511": true, "a560": true} {
		if _, err := store.GetAgent(t.Context(), "ws", id); (err == nil) != want {
			t.Errorf("GetAgent(%s) = %v", id, err)
		}
	}
}

// During an upgrade a Pod of the earlier version restores an agent without clearing
// deleted_at. Nothing may purge that agent.
func TestPurgingSparesWhatAnotherVersionRestored(t *testing.T) {
	client, db := pgtest.New(t)
	store := configpostgres.New(client, nil)
	for i := range configrepo.DeletedAgentsKept + 1 {
		id := fmt.Sprint("a", i)
		if _, err := store.CreateAgent(t.Context(), "ws", &agentsv1.Agent{AgentId: id, Name: id, LifecycleStatus: deleted, DeletedAt: timestamppb.New(time.Unix(int64(i), 0))}); err != nil {
			t.Fatal(err)
		}
	}
	spec, err := postgres.EncodeSpec(&agentsv1.Agent{AgentId: "a0", Name: "a0", WorkspaceId: "ws"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE agents SET spec = $1 WHERE agent_id = 'a0'`, string(spec)); err != nil {
		t.Fatal(err)
	}
	if purged, err := store.PurgeDeletedAgents(t.Context(), "ws"); err != nil || len(purged) != 0 {
		t.Errorf("PurgeDeletedAgents = %v, %v", purged, err)
	}
	if _, err := store.GetAgent(t.Context(), "ws", "a0"); err != nil {
		t.Errorf("the restored agent: %v", err)
	}
}
