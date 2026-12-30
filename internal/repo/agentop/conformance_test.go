package agentop_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	agentoprepo "go.orx.me/apps/butter/internal/repo/agentop"
	"go.orx.me/apps/butter/internal/repo/agentop/memory"
	pgstore "go.orx.me/apps/butter/internal/repo/agentop/postgres"
	"go.orx.me/apps/butter/internal/repo/agentop/repotest"
)

func TestConformance(t *testing.T) {
	t.Run("memory", func(t *testing.T) {
		repotest.Run(t, func(*testing.T) agentoprepo.Repository { return memory.New() })
	})
	t.Run("postgres", func(t *testing.T) {
		repotest.Run(t, func(t *testing.T) agentoprepo.Repository {
			client, _ := pgtest.New(t)
			return pgstore.New(client)
		})
	})
}
