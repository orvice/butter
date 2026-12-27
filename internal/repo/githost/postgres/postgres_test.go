package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	githostrepo "go.orx.me/apps/butter/internal/repo/githost"
	githostpg "go.orx.me/apps/butter/internal/repo/githost/postgres"
	"go.orx.me/apps/butter/internal/repo/githost/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) githostrepo.Repository {
		client, _ := pgtest.New(t)
		return githostpg.New(client)
	})
}
