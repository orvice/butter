package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	"go.orx.me/apps/butter/internal/repo/apitoken/postgres"
	"go.orx.me/apps/butter/internal/repo/apitoken/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) apitoken.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
