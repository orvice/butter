package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/auth/postgres"
	"go.orx.me/apps/butter/internal/repo/auth/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) auth.UserRepository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
