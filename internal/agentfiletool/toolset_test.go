package agentfiletool

import (
	"context"
	"fmt"
	"iter"
	"strings"
	"testing"

	"google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/session"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"

	agentfilememory "go.orx.me/apps/butter/internal/repo/agentfile/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	"go.orx.me/apps/butter/internal/testsupport/tooltest"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestResolveMountPermissions(t *testing.T) {
	ts := &Toolset{mounts: normalizeMounts([]*agentsv1.AgentFileMount{
		{
			SpaceId:    "docs",
			MountPath:  "/docs",
			Permission: agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ,
		},
	})}

	if _, err := ts.resolve("/docs/readme.md", agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ); err != nil {
		t.Fatalf("read resolve failed: %v", err)
	}
	if _, err := ts.resolve("/docs/readme.md", agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ_WRITE); err == nil {
		t.Fatal("write resolve should fail on read-only mount")
	}
	if _, err := ts.resolve("/other/readme.md", agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ); err == nil {
		t.Fatal("resolve should fail outside mounts")
	}
}

func TestToolsetReadWrite(t *testing.T) {
	ctx := context.Background()
	repo := agentfilememory.New()
	space, err := repo.CreateSpace(ctx, "ws-1", &agentsv1.AgentFileSpace{Name: "Notes"})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	raw, err := NewToolset(repo, []*agentsv1.AgentFileMount{
		{
			SpaceId:    space.GetId(),
			MountPath:  "/notes",
			Permission: agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ_WRITE,
		},
	}, 1024)
	if err != nil {
		t.Fatalf("NewToolset: %v", err)
	}
	ts := raw.(*Toolset)
	toolCtx := newTestToolContext(WithRuntimeContext(ctx, RuntimeContext{WorkspaceID: "ws-1", AgentName: "agent"}))
	if _, err := ts.writeFile(toolCtx, writeFileArgs{Path: "/notes/todo.md", Content: "hello"}); err != nil {
		t.Fatalf("writeFile: %v", err)
	}
	got, err := ts.readFile(toolCtx, readFileArgs{Path: "/notes/todo.md"})
	if err != nil {
		t.Fatalf("readFile: %v", err)
	}
	if got.Content != "hello" {
		t.Fatalf("content = %q, want hello", got.Content)
	}
}

func TestListFilesAllowsMountRootPrefix(t *testing.T) {
	ctx := context.Background()
	repo := agentfilememory.New()
	space, err := repo.CreateSpace(ctx, "ws-1", &agentsv1.AgentFileSpace{Name: "Docs"})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	raw, err := NewToolset(repo, []*agentsv1.AgentFileMount{
		{
			SpaceId:    space.GetId(),
			MountPath:  "/docs",
			Permission: agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ_WRITE,
		},
	}, 1024)
	if err != nil {
		t.Fatalf("NewToolset: %v", err)
	}
	ts := raw.(*Toolset)
	toolCtx := newTestToolContext(WithRuntimeContext(ctx, RuntimeContext{WorkspaceID: "ws-1", AgentName: "agent"}))
	if _, err := ts.writeFile(toolCtx, writeFileArgs{Path: "/docs/readme.md", Content: "hello"}); err != nil {
		t.Fatalf("writeFile: %v", err)
	}
	got, err := ts.listFiles(toolCtx, listFilesArgs{PathPrefix: "/docs"})
	if err != nil {
		t.Fatalf("listFiles: %v", err)
	}
	if len(got.Files) != 1 || got.Files[0].Path != "/docs/readme.md" {
		t.Fatalf("files = %#v, want /docs/readme.md", got.Files)
	}
}

func TestToolParametersAreDescribed(t *testing.T) {
	ctx := context.Background()
	repo := agentfilememory.New()
	space, err := repo.CreateSpace(ctx, "ws-1", &agentsv1.AgentFileSpace{Name: "Notes"})
	if err != nil {
		t.Fatalf("CreateSpace: %v", err)
	}
	raw, err := NewToolset(repo, []*agentsv1.AgentFileMount{
		{
			SpaceId:    space.GetId(),
			MountPath:  "/notes",
			Permission: agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ_WRITE,
		},
	}, 1024)
	if err != nil {
		t.Fatalf("NewToolset: %v", err)
	}
	tools, err := raw.Tools(nil)
	if err != nil {
		t.Fatalf("Tools: %v", err)
	}
	tooltest.RequireParamDescriptions(t, tools...)
}

// caller is a model that calls the tools, one after the other, and then says what the
// last one answered.
type caller struct{ calls []*genai.FunctionCall }

func (*caller) Name() string { return "caller" }

func (*caller) Capabilities() model.Capabilities { return model.Capabilities{} }

func (c *caller) GenerateContent(_ context.Context, req *model.LLMRequest, _ bool) iter.Seq2[*model.LLMResponse, error] {
	return func(yield func(*model.LLMResponse, error) bool) {
		var answers []string
		for _, content := range req.Contents {
			for _, part := range content.Parts {
				if part.FunctionResponse != nil {
					answers = append(answers, fmt.Sprint(part.FunctionResponse.Response))
				}
			}
		}
		content := genai.NewContentFromText("done: "+strings.Join(answers, "; "), genai.RoleModel)
		if len(answers) < len(c.calls) {
			content = genai.NewContentFromParts([]*genai.Part{{FunctionCall: c.calls[len(answers)]}}, genai.RoleModel)
		}
		yield(&model.LLMResponse{Content: content}, nil)
	}
}

func TestAFullStorageIsTheAnswerOfATool(t *testing.T) {
	repo, limits := agentfilememory.New(), quotamemory.New()
	repo.SetStorage(limits)
	if _, err := limits.Change(t.Context(), "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: 10}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateSpace(t.Context(), "ws-1", &agentsv1.AgentFileSpace{Id: "notes", Name: "Notes"}); err != nil {
		t.Fatal(err)
	}
	tools, err := NewToolset(repo, []*agentsv1.AgentFileMount{{
		SpaceId: "notes", MountPath: "/notes", Permission: agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ_WRITE,
	}}, 1024)
	if err != nil {
		t.Fatal(err)
	}
	file := func(content string) map[string]any { return map[string]any{"path": "/notes/a", "content": content} }
	a, err := llmagent.New(llmagent.Config{Name: "agent", Toolsets: []tool.Toolset{tools}, Model: &caller{calls: []*genai.FunctionCall{
		{ID: "1", Name: "agent_files_write_file", Args: file("12345678")},
		{ID: "2", Name: "agent_files_write_file", Args: file("123")},
		{ID: "3", Name: "agent_files_append_file", Args: file("9")},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := runner.New(runner.Config{AppName: "app", Agent: a, SessionService: session.InMemoryService(), AutoCreateSession: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := WithRuntimeContext(t.Context(), RuntimeContext{WorkspaceID: "ws-1", AgentName: "agent"})
	var last string
	for event, err := range r.Run(ctx, "u", "s", genai.NewContentFromText("go", genai.RoleUser), agent.RunConfig{}) {
		if err != nil {
			t.Fatalf("the run ended: %v", err)
		}
		last = event.Content.Parts[0].Text
	}
	if !strings.HasPrefix(last, "done: ") || strings.Count(last, "limit reached: at most 10 bytes of storage per workspace; 8 bytes are in use") != 2 ||
		!strings.Contains(last, "needs 3 bytes") || !strings.Contains(last, "needs 9 bytes") {
		t.Errorf("the model says %q", last)
	}
	if _, content, err := repo.ReadFile(t.Context(), "ws-1", "notes", "/a", 0); err != nil || content != "12345678" {
		t.Errorf("the file is %q, %v", content, err)
	}
}

// newTestToolContext builds an agent.Context whose context.Context payload
// carries the runtime context; handlers only read values off the context.
func newTestToolContext(ctx context.Context) agent.Context {
	mock := agent.NewStrictContextMock(ctx)
	return &mock
}

var _ agent.Context = &agent.StrictContextMock{}
