package postgres_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	repobindingrepo "go.orx.me/apps/butter/internal/repo/repobinding"
	"go.orx.me/apps/butter/internal/repo/repobinding/postgres"
	"go.orx.me/apps/butter/internal/repo/repobinding/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) repobindingrepo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}
