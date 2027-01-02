// Package platformsetting_test runs one suite on every store of platform
// settings.
package platformsetting_test

import (
	"testing"

	"go.orx.me/apps/butter/internal/postgres/pgtest"
	authmemory "go.orx.me/apps/butter/internal/repo/authsetting/memory"
	deploymentmemory "go.orx.me/apps/butter/internal/repo/deploymentsetting/memory"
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

// A list that is empty says that nobody may sign up. No list says nothing.
func auth(t *testing.T, repo repotest.Repository[*agentsv1.AuthSettings]) {
	ttl := int32(3600)
	repotest.Run(t, repo, &agentsv1.AuthSettings{OauthSignup: &agentsv1.OAuthSignupList{}, SessionTtlSeconds: &ttl},
		&agentsv1.AuthSettings{OauthSignup: &agentsv1.OAuthSignupList{Emails: []string{"@example.com"}}})
}

func deployment(t *testing.T, repo repotest.Repository[*agentsv1.DeploymentSettings]) {
	repotest.Run(t, repo, &agentsv1.DeploymentSettings{PublicBaseUrl: "https://d", DashboardBaseUrl: "https://e"}, &agentsv1.DeploymentSettings{DashboardBaseUrl: "https://e2"})
}

func TestMemory(t *testing.T) {
	telegram(t, telegrammemory.New())
	linear(t, linearmemory.New())
	plane(t, planememory.New())
	auth(t, authmemory.New())
	deployment(t, deploymentmemory.New())
}

// The backend keeps all settings in one table, so each must find it empty although
// the others are there already.
func TestPostgres(t *testing.T) {
	client, _ := pgtest.New(t)
	telegram(t, postgres.NewTelegram(client))
	linear(t, postgres.NewLinear(client))
	plane(t, postgres.NewPlane(client))
	auth(t, postgres.NewAuth(client))
	deployment(t, postgres.NewDeployment(client))
}
