// Package platformsetting_test runs one suite on every store of platform
// settings.
package platformsetting_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	linearmemory "go.orx.me/apps/butter/internal/repo/linearsetting/memory"
	planememory "go.orx.me/apps/butter/internal/repo/planesetting/memory"
	"go.orx.me/apps/butter/internal/repo/platformsetting/postgres"
	"go.orx.me/apps/butter/internal/repo/platformsetting/repotest"
	telegrammemory "go.orx.me/apps/butter/internal/repo/telegramsetting/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func telegram(t *testing.T, repo repotest.Repository[*agentsv1.TelegramSettings]) {
	repotest.Run(t, repo, &agentsv1.TelegramSettings{WebhookBaseUrl: "https://a"}, &agentsv1.TelegramSettings{})
}

func linear(t *testing.T, repo repotest.Repository[*agentsv1.LinearSettings]) {
	repotest.Run(t, repo, &agentsv1.LinearSettings{PublicBaseUrl: "https://b"}, &agentsv1.LinearSettings{PublicBaseUrl: "https://b2"})
}

func plane(t *testing.T, repo repotest.Repository[*agentsv1.PlaneSettings]) {
	repotest.Run(t, repo, &agentsv1.PlaneSettings{PublicBaseUrl: "https://c"}, &agentsv1.PlaneSettings{PublicBaseUrl: "https://c2"})
}

func TestMemory(t *testing.T) {
	telegram(t, telegrammemory.New())
	linear(t, linearmemory.New())
	plane(t, planememory.New())
}

// The backend keeps all settings in one table, so each must find it empty although
// the others are there already.
func TestPostgres(t *testing.T) {
	client, _ := pgtest.New(t)
	telegram(t, postgres.NewTelegram(client))
	linear(t, postgres.NewLinear(client))
	plane(t, postgres.NewPlane(client))
}
