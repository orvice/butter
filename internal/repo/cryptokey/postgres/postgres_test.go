package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/cryptokey"
	"go.orx.me/apps/butter/internal/repo/cryptokey/postgres"
	"go.orx.me/apps/butter/internal/repo/cryptokey/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) cryptokey.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
