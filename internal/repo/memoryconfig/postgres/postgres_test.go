package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	memoryconfigrepo "go.orx.me/apps/butter/internal/repo/memoryconfig"
	"go.orx.me/apps/butter/internal/repo/memoryconfig/postgres"
	"go.orx.me/apps/butter/internal/repo/memoryconfig/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) memoryconfigrepo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
