package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	barkrepo "go.orx.me/apps/butter/internal/repo/bark"
	"go.orx.me/apps/butter/internal/repo/bark/postgres"
	"go.orx.me/apps/butter/internal/repo/bark/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) barkrepo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
