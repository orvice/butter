package postgres

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	linearrepo "go.orx.me/apps/butter/internal/repo/linear"
	"go.orx.me/apps/butter/internal/repo/linear/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) linearrepo.Repository {
		client, _ := pgtest.New(t)
		return New(client)
	})
}
