package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	butterboxrepo "go.orx.me/apps/butter/internal/repo/butterbox"
	"go.orx.me/apps/butter/internal/repo/butterbox/postgres"
	"go.orx.me/apps/butter/internal/repo/butterbox/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) butterboxrepo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
