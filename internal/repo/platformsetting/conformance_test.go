// Package platformsetting_test runs one suite on every store of platform
// settings.
package platformsetting_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/mongotest"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	linearmemory "go.orx.me/apps/butter/internal/repo/linearsetting/memory"
	linearmongo "go.orx.me/apps/butter/internal/repo/linearsetting/mongo"
	planememory "go.orx.me/apps/butter/internal/repo/planesetting/memory"
	planemongo "go.orx.me/apps/butter/internal/repo/planesetting/mongo"
	"go.orx.me/apps/butter/internal/repo/platformsetting/postgres"
	"go.orx.me/apps/butter/internal/repo/platformsetting/repotest"
	telegrammemory "go.orx.me/apps/butter/internal/repo/telegramsetting/memory"
	telegrammongo "go.orx.me/apps/butter/internal/repo/telegramsetting/mongo"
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

// The backends keep all settings in one place, so each must find it empty
// although the others are there already.
func TestMongo(t *testing.T) {
	db := mongotest.New(t)
	telegram(t, telegrammongo.New(db))
	linear(t, linearmongo.New(db))
	plane(t, planemongo.New(db))
}

func TestPostgres(t *testing.T) {
	client, _ := pgtest.New(t)
	telegram(t, postgres.NewTelegram(client))
	linear(t, postgres.NewLinear(client))
	plane(t, postgres.NewPlane(client))
}
