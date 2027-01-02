package application

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func ctxAs(userID, role, workspaceID string) context.Context {
	ctx := workspace.WithID(context.Background(), workspaceID)
	return auth.WithAuthenticated(ctx, &agentsv1.User{Id: userID, Role: role}, nil)
}

func ownerCtx() context.Context   { return ctxAs("owner-user", "user", "ws-a") }
func wsAdminCtx() context.Context { return ctxAs("admin-user", "user", "ws-a") }
func memberCtx() context.Context  { return ctxAs("member-user", "user", "ws-a") }

func wantCode(t *testing.T, err error, code connect.Code) {
	t.Helper()
	if connect.CodeOf(err) != code {
		t.Fatalf("err = %v (code %v), want code %v", err, connect.CodeOf(err), code)
	}
}

type fakeConfigRuntime struct {
	reloadErr error
}

func (f *fakeConfigRuntime) ReloadRunner(context.Context) error   { return f.reloadErr }
func (f *fakeConfigRuntime) ReloadChannels(context.Context) error { return nil }
