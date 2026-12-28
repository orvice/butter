package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	agentcontentrepo "go.orx.me/apps/butter/internal/repo/agentcontent"
	"go.orx.me/apps/butter/internal/repo/agentcontent/postgres"
	"go.orx.me/apps/butter/internal/repo/agentcontent/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) agentcontentrepo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
