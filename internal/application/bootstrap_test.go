package application

import (
	"context"
	"testing"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/auth"
	authmemory "go.orx.me/apps/butter/internal/repo/auth/memory"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
)

// lateUsers and lateWorkspaces count as a process does that looked before
// another one created the first user and workspace.
type lateUsers struct{ auth.UserRepository }

func (lateUsers) CountUsers(context.Context) (int64, error) { return 0, nil }

type lateWorkspaces struct{ workspacerepo.Repository }

func (lateWorkspaces) CountWorkspaces(context.Context) (int64, error) { return 0, nil }

func TestTwoProcessesMayStartForTheFirstTimeAtOnce(t *testing.T) {
	users, workspaces := authmemory.New(), workspacememory.New()
	cfg := config.AuthConfig{InitialAdminUsername: "admin", InitialAdminPassword: "password"}
	for _, process := range []struct {
		name       string
		users      auth.UserRepository
		workspaces workspacerepo.Repository
	}{{"first", users, workspaces}, {"second", lateUsers{users}, lateWorkspaces{workspaces}}} {
		if err := BootstrapInitialAdmin(t.Context(), process.users, cfg); err != nil {
			t.Errorf("%s: BootstrapInitialAdmin: %v", process.name, err)
		}
		if err := BootstrapDefaultWorkspace(t.Context(), process.workspaces, nil); err != nil {
			t.Errorf("%s: BootstrapDefaultWorkspace: %v", process.name, err)
		}
	}
	if n, err := users.CountUsers(t.Context()); err != nil || n != 1 {
		t.Errorf("%d users, %v, want 1", n, err)
	}
	if n, err := workspaces.CountWorkspaces(t.Context()); err != nil || n != 1 {
		t.Errorf("%d workspaces, %v, want 1", n, err)
	}
}
