package app

import (
	"context"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/config"
)

func TestPostgresBackendNeedsAConfiguredDatabase(t *testing.T) {
	err := NewConfigStore().InitFromConfig(context.Background(), &config.AppConfig{
		Postgres: config.PostgresConfig{Store: "missing"}, // PostgreSQL is the default backend
	})
	if err == nil || !strings.Contains(err.Error(), "store.db.missing") {
		t.Fatalf("err = %v, want it to name store.db.missing", err)
	}
}
