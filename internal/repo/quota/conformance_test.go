package quota_test

import (
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/quota"
	"go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/repo/quota/postgres"
	"go.orx.me/apps/butter/internal/repo/quota/repotest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestMemory(t *testing.T) {
	repotest.Run(t, func(*testing.T) quota.Repository { return memory.New() })
}

func TestPostgres(t *testing.T) {
	repotest.Run(t, func(t *testing.T) quota.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

// A limit of a newer version may be there after a rollback.
func TestPostgresSkipsLimitsItDoesNotKnow(t *testing.T) {
	client, db := pgtest.New(t)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO quota_limits (workspace_id, resource, max) VALUES ('', 'QUOTA_RESOURCE_FROM_TOMORROW', 1)`); err != nil {
		t.Fatal(err)
	}
	if got, err := postgres.New(client).Get(t.Context(), ""); err != nil || len(got) != 0 {
		t.Errorf("Get = %v, %v", got, err)
	}
}

func TestExceededError(t *testing.T) {
	limit := quota.Limit{Max: 2}
	if err := limit.Check(agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS, 1); err != nil {
		t.Errorf("the last one is refused: %v", err)
	}
	err := limit.Check(agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS, 2)
	if err == nil || err.Error() != "limit reached: at most 2 agents per workspace, and 2 are in use" {
		t.Errorf("Check = %v", err)
	}
	for resource := range agentsv1.QuotaResource_name {
		if got := (&quota.ExceededError{Resource: agentsv1.QuotaResource(resource)}).Error(); resource != 0 && strings.Contains(got, "QUOTA_RESOURCE") {
			t.Errorf("%d has no name of its own: %s", resource, got)
		}
	}
	if err := (quota.Limit{Unlimited: true}).Check(agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS, 1<<40); err != nil {
		t.Error(err)
	}
}
