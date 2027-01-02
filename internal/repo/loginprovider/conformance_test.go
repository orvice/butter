// Package loginprovider_test runs one suite on both stores.
package loginprovider_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/loginprovider/memory"
	"go.orx.me/apps/butter/internal/repo/loginprovider/postgres"
	"go.orx.me/apps/butter/internal/repo/loginprovider/repotest"
)

func TestMemory(t *testing.T) { repotest.Run(t, memory.New()) }

func TestPostgres(t *testing.T) {
	client, _ := pgtest.New(t)
	repotest.Run(t, postgres.New(client))
}
