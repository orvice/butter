package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	"go.orx.me/apps/butter/internal/repo/mcpoauth/postgres"
	"go.orx.me/apps/butter/internal/repo/mcpoauth/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
