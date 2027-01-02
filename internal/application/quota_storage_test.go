package application

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/adk/v2/session"
	"google.golang.org/genai"
	"google.golang.org/protobuf/proto"

	agentfilememory "go.orx.me/apps/butter/internal/repo/agentfile/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	skillmemory "go.orx.me/apps/butter/internal/repo/skill/memory"
	sessionmemory "go.orx.me/apps/butter/internal/runtime/session/memory"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const quotaStorage = agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES

func TestGetWorkspaceStorage(t *testing.T) {
	files, skills, sessions := agentfilememory.New(), skillmemory.New(), sessionmemory.New()
	svc := NewQuotaServiceServer()
	svc.SetStorage(files, skills, sessions, newSessionPolicyFixture(t).svc)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	const image = 20 << 10
	draw := func(workspaceID, app, user, id string, images int) {
		t.Helper()
		created, err := sessions.Create(workspace.WithID(t.Context(), workspaceID), &session.CreateRequest{AppName: app, UserID: user, SessionID: id})
		must(err)
		for range images {
			evt := session.NewEvent(t.Context(), "i")
			evt.Content = genai.NewContentFromBytes(make([]byte, image), "image/png", genai.RoleUser)
			must(sessions.AppendEvent(t.Context(), created.Session, evt))
		}
	}
	draw("ws-a", "agui", "alice", "s-alice", 1)
	draw("ws-a", "agui", "bob", "s-bob", 3)
	draw("ws-a", "automation:report", "automation", "s-automation", 2)
	draw("ws-b", "agui", "alice", "s-alice-b", 4)
	write := func(space, path string, size int) {
		t.Helper()
		_, err := files.WriteFile(t.Context(), "ws-a", space, path, strings.Repeat("x", size), "", nil)
		must(err)
	}
	for i := range 21 {
		id := fmt.Sprintf("space-%02d", i)
		_, err := files.CreateSpace(t.Context(), "ws-a", &agentsv1.AgentFileSpace{Id: id, Name: "Name of " + id})
		must(err)
		write(id, "/a", 100+i)
	}
	write("space-20", "/a", 7)
	for i := range 21 {
		_, err := skills.Create(t.Context(), "ws-a", &agentsv1.Skill{Name: fmt.Sprintf("skill-%02d", i)}, "ten bytes.")
		must(err)
	}

	alice, bob, automation := []string{"s-alice"}, []string{"s-bob"}, []string{"s-automation"}
	for _, tc := range []struct {
		who  sessionCaller
		sees []string
	}{
		{olgaInA, slices.Concat(bob, automation, alice)},
		{adamInA, slices.Concat(bob, automation, alice)},
		{globalAdminInA, slices.Concat(bob, automation, alice)},
		{tokenA, slices.Concat(bob, automation, alice)},
		{aliceInA, slices.Concat(automation, alice)},
	} {
		resp, err := svc.GetWorkspaceStorage(tc.who.ctx(), connect.NewRequest(&agentsv1.GetWorkspaceStorageRequest{}))
		if err != nil {
			t.Errorf("%s: %v", tc.who.name, err)
			continue
		}
		var got []string
		for _, s := range resp.Msg.GetSessions() {
			got = append(got, s.GetSessionId())
		}
		if !slices.Equal(got, tc.sees) {
			t.Errorf("%s sees the sessions %v, want %v", tc.who.name, got, tc.sees)
		}
		// The first 20 files have 100 to 119 bytes, the last one 120 and then 7.
		if want := (&agentsv1.StorageBreakdown{AgentFiles: 2190 + 7, AgentFileVersions: 120, Skills: 210, SessionImages: 6 * image}); !proto.Equal(resp.Msg.GetBreakdown(), want) {
			t.Errorf("%s gets %v, want %v", tc.who.name, resp.Msg.GetBreakdown(), want)
		}
		spaces := resp.Msg.GetFileSpaces()
		if len(spaces) != 20 || len(resp.Msg.GetSkills()) != 21 || !proto.Equal(spaces[0], &agentsv1.FileSpaceStorage{SpaceId: "space-20", Name: "Name of space-20", Bytes: 127, VersionBytes: 120}) {
			t.Errorf("%s gets %d file spaces, first %v, and %d skills", tc.who.name, len(spaces), spaces[0], len(resp.Msg.GetSkills()))
		}
	}
	_, err := svc.GetWorkspaceStorage(aliceNoHeader.ctx(), connect.NewRequest(&agentsv1.GetWorkspaceStorageRequest{}))
	wantCode(t, err, connect.CodeFailedPrecondition)
	_, err = svc.GetWorkspaceStorage(headerOnly.ctx(), connect.NewRequest(&agentsv1.GetWorkspaceStorageRequest{}))
	wantCode(t, err, connect.CodeUnauthenticated)
}

func TestSavingWithoutRoomSaysHowMuchThereIs(t *testing.T) {
	ctx := workspace.WithID(t.Context(), "ws")
	limits, files, skills := quotamemory.New(), agentfilememory.New(), skillmemory.New()
	files.SetStorage(limits)
	skills.SetStorage(limits)
	if _, err := limits.Change(ctx, "", quota.Limits{quotaStorage: {Max: 60}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := files.CreateSpace(ctx, "ws", &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"}); err != nil {
		t.Fatal(err)
	}
	fileSvc, skillSvc := NewAgentFileServiceServer(files), NewSkillServiceServer(skills)
	write := func(size int) error {
		_, err := fileSvc.WriteAgentFile(ctx, connect.NewRequest(&agentsv1.WriteAgentFileRequest{SpaceId: "docs", Path: "a", Content: strings.Repeat("x", size)}))
		return err
	}
	if err := write(20); err != nil {
		t.Fatal(err)
	}
	exceeded := func(requested int64) *agentsv1.QuotaExceeded {
		return &agentsv1.QuotaExceeded{Resource: quotaStorage, Used: 20, Max: 60, Requested: requested}
	}
	wantExceeded(t, write(41), exceeded(41))
	skillMD := "---\nname: pdf\ndescription: x\n---\n" // 33 bytes
	_, err := skillSvc.CreateSkill(ctx, connect.NewRequest(&agentsv1.CreateSkillRequest{Name: "pdf", SkillMd: skillMD + "more text"}))
	wantExceeded(t, err, exceeded(42))
	if _, err = skillSvc.CreateSkill(ctx, connect.NewRequest(&agentsv1.CreateSkillRequest{Name: "pdf", SkillMd: skillMD})); err != nil {
		t.Fatal(err)
	}
	_, err = skillSvc.PutSkillResource(ctx, connect.NewRequest(&agentsv1.PutSkillResourceRequest{SkillName: "pdf", Path: "assets/a", Content: []byte("too much")}))
	wantExceeded(t, err, &agentsv1.QuotaExceeded{Resource: quotaStorage, Used: 53, Max: 60, Requested: 8})
}
