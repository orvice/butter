package application

import (
	"testing"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/publicurl"
	"go.orx.me/apps/butter/internal/repo/auth"
	deploymentmemory "go.orx.me/apps/butter/internal/repo/deploymentsetting/memory"
	linearmemory "go.orx.me/apps/butter/internal/repo/linearsetting/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestDeploymentAdmin(t *testing.T) {
	repo, linear := deploymentmemory.New(), linearmemory.New()
	urls := publicurl.New(publicurl.Stores{Deployment: repo, Linear: linear})
	srv := NewDeploymentAdminServiceServer(urls)
	srv.SetRepo(repo)
	admin := auth.WithAdmin(t.Context())
	update := func(settings *agentsv1.DeploymentSettings) (*agentsv1.UpdateDeploymentSettingsResponse, error) {
		res, err := srv.UpdateDeploymentSettings(admin, connect.NewRequest(&agentsv1.UpdateDeploymentSettingsRequest{Settings: settings}))
		if err != nil {
			return nil, err
		}
		return res.Msg, nil
	}

	member := auth.WithAuthenticated(t.Context(), &agentsv1.User{Id: "bob", Role: "user"}, nil)
	if _, err := srv.GetDeploymentSettings(member, connect.NewRequest(&agentsv1.GetDeploymentSettingsRequest{})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("a member reads the settings: %v", err)
	}
	if _, err := srv.UpdateDeploymentSettings(member, connect.NewRequest(&agentsv1.UpdateDeploymentSettingsRequest{Settings: &agentsv1.DeploymentSettings{}})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Errorf("a member changes the settings: %v", err)
	}

	got, err := update(&agentsv1.DeploymentSettings{PublicBaseUrl: " https://butter.example.com/ ", DashboardBaseUrl: "http://localhost:5173"})
	if err != nil || got.GetSettings().GetPublicBaseUrl() != "https://butter.example.com" || got.GetSettings().GetDashboardBaseUrl() != "http://localhost:5173" {
		t.Fatalf("UpdateDeploymentSettings = %v, %v", got, err)
	}
	if len(got.GetAddresses()) != 5 || got.GetAddresses()[1].GetBaseUrl() != "https://butter.example.com" {
		t.Errorf("addresses = %v", got.GetAddresses())
	}
	for name, settings := range map[string]*agentsv1.DeploymentSettings{
		"no settings": nil, "no scheme": {PublicBaseUrl: "butter.example.com"}, "plain http": {PublicBaseUrl: "http://butter.example.com"},
		"another scheme": {PublicBaseUrl: "javascript://localhost"}, "a path": {PublicBaseUrl: "https://butter.example.com/app"},
		"a query": {PublicBaseUrl: "https://butter.example.com?x"}, "a fragment": {PublicBaseUrl: "https://butter.example.com#x"},
		"a user": {PublicBaseUrl: "https://butter.example.com@evil.example"}, "a bad dashboard": {PublicBaseUrl: "https://a.example", DashboardBaseUrl: "https://a.example/app"},
	} {
		if _, err := update(settings); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v, want invalid_argument", name, err)
		}
	}
	res, err := srv.GetDeploymentSettings(admin, connect.NewRequest(&agentsv1.GetDeploymentSettingsRequest{}))
	if err != nil || res.Msg.GetSettings().GetPublicBaseUrl() != "https://butter.example.com" || len(res.Msg.GetAddresses()) != 5 {
		t.Errorf("after the refusals: %v, %v", res, err)
	}

	// Linear's own settings stay empty, and say which address it uses.
	linearAdmin := NewLinearAdminServiceServer(linear)
	linearAdmin.SetBaseURL(urls.Linear)
	settings, err := linearAdmin.GetLinearSettings(admin, connect.NewRequest(&agentsv1.GetLinearSettingsRequest{}))
	if err != nil || settings.Msg.GetSettings().GetPublicBaseUrl() != "" || settings.Msg.GetEffectiveBaseUrl() != "https://butter.example.com" {
		t.Errorf("GetLinearSettings = %v, %v", settings, err)
	}
	if got, err = update(&agentsv1.DeploymentSettings{}); err != nil || got.GetAddresses()[1].GetBaseUrl() != "" {
		t.Errorf("after clearing it: %v, %v", got, err)
	}
}
