package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/repo/workspace/postgres"
	"go.orx.me/apps/butter/internal/repo/workspace/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) workspacerepo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
