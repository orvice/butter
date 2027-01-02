package app

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/postgres/pgtest"
	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/avatar"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	"go.orx.me/apps/butter/internal/runtime/plane"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// flakyContent is a content store that can be out of reach.
type flakyContent struct {
	skillrepo.ContentStore
	down bool
}

func (c *flakyContent) Delete(ctx context.Context, keys []string) error {
	if c.down {
		return errors.New("out of reach")
	}
	return c.ContentStore.Delete(ctx, keys)
}

func TestEraseWorkspace(t *testing.T) {
	client, db := pgtest.New(t)
	objects, avatars, skills := objectstore.NewMemory(), objectstore.NewMemory(), &flakyContent{ContentStore: skillrepo.NewMemoryContentStore()}
	st, cleanup := newPostgresStorage(client, nil, "owner", &config.AppConfig{}, postgresContent{
		sessions: objects, skills: skills, agentFiles: agentfile.NewMemoryContentStore(), avatars: avatars,
	})
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// What is left of a workspace, by table.
	left := func(id string) map[string]int {
		t.Helper()
		out := map[string]int{}
		for table, where := range map[string]string{
			"workspaces": "id = $1", "api_tokens": "workspace_id = $1", "invocations": "workspace_id = $1", "adk_sessions": "workspace_id = $1",
			"skills": "workspace_id = $1", "agent_file_spaces": "workspace_id = $1", "workspace_deletions": "id = $1",
			"adk_events": "workspace_id = $1", "adk_blobs": "workspace_id = $1", "avatars": "workspace_id = $1", "plane_deliveries": "id = 'delivery of ' || $1",
		} {
			var n int
			must(db.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE `+where, id).Scan(&n))
			if n > 0 {
				out[table] = n
			}
		}
		return out
	}
	run := func(id, workspaceID string) *agentsv1.Invocation {
		return &agentsv1.Invocation{Id: id, WorkspaceId: workspaceID, StartedAt: timestamppb.Now()}
	}
	for _, id := range []string{"gone", "stays"} {
		_, err := st.wsRepo.CreateWorkspace(ctx, &agentsv1.Workspace{Id: id, Name: id, Slug: id, CreatedAt: timestamppb.Now(), UpdatedAt: timestamppb.Now()})
		must(err)
		must(st.tokenRepo.Create(ctx, &agentsv1.APIToken{Id: "token of " + id, WorkspaceId: id, CreatedAt: timestamppb.Now()}, "hash of "+id))
		must(st.invRepo.Save(ctx, run("run in "+id, id)))
		must(st.planeDeliveryStore.Create(ctx, &plane.DeliveryAttempt{Key: "delivery of " + id, WorkspaceID: id, Reply: "binary \x00 output", Status: plane.DeliveryDelivered}))
		created, err := st.sessions.Create(workspace.WithID(ctx, id), &session.CreateRequest{AppName: "api", UserID: "u", SessionID: "main"})
		must(err)
		image := session.NewEvent(ctx, "i")
		image.Content = genai.NewContentFromBytes(bytes.Repeat([]byte{1}, 20<<10), "image/png", genai.RoleUser)
		must(st.sessions.AppendEvent(ctx, created.Session, image))
		must(st.avatarRepo.Store(ctx, avatar.Owner{WorkspaceID: id}, avatar.Picture{Key: "icon of " + id, Data: []byte("x")}, nil))
		_, err = st.skillRepo.Create(ctx, id, &agentsv1.Skill{Name: "skill"}, "content")
		must(err)
		_, err = st.fileRepo.CreateSpace(ctx, id, &agentsv1.AgentFileSpace{Id: "space", Name: "space"})
		must(err)
	}
	untouched := left("stays")
	if len(untouched) != 10 || objects.Len() != 2 {
		t.Fatalf("the workspace has only %v and there are %d images", untouched, objects.Len())
	}

	// The store of the skills is out of reach. Everything else goes.
	must(st.wsRepo.DeleteWorkspace(ctx, "gone"))
	if n := left("gone"); n["api_tokens"] > 0 || n["workspace_deletions"] != 1 {
		t.Errorf("right after the deletion there is %v", n)
	}
	skills.down = true
	if err := st.eraseWorkspace(ctx, "gone"); err == nil || !strings.Contains(err.Error(), "out of reach") {
		t.Errorf("eraseWorkspace = %v", err)
	}
	if n := left("gone"); n["skills"] != 1 || n["adk_blobs"] != 1 || n["avatars"] != 1 || len(n) != 4 {
		t.Errorf("without the store of the skills there is %v", n)
	}

	// The janitor completes it, now and when a turn that still ran writes its end.
	janitor := postgres.NewJanitor(db, cleanup...)
	if _, err := janitor.RunOnce(ctx); err == nil {
		t.Error("the janitor does not report that the store is out of reach")
	}
	skills.down = false
	for range 2 {
		must(st.invRepo.Save(ctx, run("late run", "gone")))
		_, err := janitor.RunOnce(ctx)
		must(err)
		if n := left("gone"); n["workspace_deletions"] != 1 || len(n) != 1 {
			t.Errorf("after the janitor there is %v", n)
		}
	}
	if objects.Len() != 1 || avatars.Len() != 1 {
		t.Errorf("there are %d images and %d icons, want those of the other workspace", objects.Len(), avatars.Len())
	}

	// After a day nothing is left to be written, and the deletion is forgotten.
	_, err := db.ExecContext(ctx, `UPDATE workspace_deletions SET deleted_at = $1`, time.Now().Add(-25*time.Hour))
	must(err)
	_, err = janitor.RunOnce(ctx)
	must(err)
	if n := left("gone"); len(n) != 0 {
		t.Errorf("after a day there is %v", n)
	}

	// A workspace that exists is not erased, whatever the record says.
	_, err = db.ExecContext(ctx, `INSERT INTO workspace_deletions VALUES ('stays', now())`)
	must(err)
	_, err = janitor.RunOnce(ctx)
	must(err)
	_, err = db.ExecContext(ctx, `DELETE FROM workspace_deletions`)
	must(err)
	if n := left("stays"); len(n) != len(untouched) {
		t.Errorf("the other workspace has %v, want %v", n, untouched)
	}
}
