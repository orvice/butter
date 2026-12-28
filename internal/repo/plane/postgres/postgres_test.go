package postgres

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	"go.orx.me/apps/butter/internal/repo/plane/repotest"
)

func TestConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) planerepo.Repository {
		client, _ := pgtest.New(t)
		return New(client)
	})
}
