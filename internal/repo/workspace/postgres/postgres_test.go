package postgres_test

import (
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	quotapostgres "go.orx.me/apps/butter/internal/repo/quota/postgres"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/repo/workspace/postgres"
	"go.orx.me/apps/butter/internal/repo/workspace/repotest"
)

func TestPostgresRepositoryConformance(t *testing.T) {
	repotest.Run(t, func(t *testing.T) workspacerepo.Repository {
		client, _ := pgtest.New(t)
		return postgres.New(client)
	})
}

func TestPostgresLimits(t *testing.T) {
	repotest.RunLimits(t, func(t *testing.T) repotest.Limited {
		client, db := pgtest.New(t)
		return repotest.Limited{Repo: postgres.New(client), Limits: quotapostgres.New(client), Age: func(t *testing.T, by time.Duration) {
			if _, err := db.ExecContext(t.Context(), `UPDATE workspace_deletions SET deleted_at = deleted_at - make_interval(secs => $1)`, by.Seconds()); err != nil {
				t.Fatal(err)
			}
		}}
	})
}
