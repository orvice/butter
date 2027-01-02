// Package contract runs the client against the server's production handlers,
// as mobile/tool/contractserver serves them. It is skipped without
// BUTTER_CONTRACT, which make contract sets.
package contract

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
)

const (
	username = "mobile-test"
	password = "contract-test-password"
)

// binaries is where the fixture is built.
var binaries string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "butter-contract")
	if err != nil {
		panic(err)
	}
	binaries = dir
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// buildServer builds the fixture once for all tests: a signal to "go run"
// would not reach the server.
var buildServer = sync.OnceValues(func() (string, error) {
	bin := filepath.Join(binaries, "contractserver")
	if out, err := exec.Command("go", "build", "-C", "../../..", "-o", bin, "./mobile/tool/contractserver").CombinedOutput(); err != nil {
		return "", fmt.Errorf("building the fixture: %w\n%s", err, out)
	}
	return bin, nil
})

// startServer starts the server's fixture for one test and returns its
// address. It needs neither Redis nor PostgreSQL. With BUTTER_TEST_SERVER it
// uses one that runs already, which is also a way to fill one for the app.
func startServer(t *testing.T) string {
	t.Helper()
	if url := os.Getenv("BUTTER_TEST_SERVER"); url != "" {
		return url
	}
	if os.Getenv("BUTTER_CONTRACT") == "" {
		t.Skip("run make contract")
	}
	t.Parallel()
	bin, err := buildServer()
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	cmd := exec.Command(bin)
	cmd.Stderr = &logs // read only after Wait
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		kill := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
		defer kill.Stop()
		_ = cmd.Wait()
		if t.Failed() {
			t.Logf("fixture log:\n%s", logs.String())
		}
	})
	ready := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		ready <- strings.TrimSpace(line)
	}()
	select {
	case url := <-ready:
		if !strings.HasPrefix(url, "http://") {
			t.Fatalf("the fixture ended before it announced its address: %q", url)
		}
		return url
	case <-time.After(30 * time.Second):
		t.Fatal("the fixture did not announce its address")
		return ""
	}
}

// seeder writes what the client then reads. It is not the client under test.
type seeder struct {
	t         *testing.T
	url       string
	token     string
	workspace string
	agents    agentsv1connect.AgentServiceClient
	boxes     agentsv1connect.ButterBoxServiceClient
	files     agentsv1connect.AgentFileServiceClient
	sessions  agentsv1connect.SessionServiceClient
}

func newSeeder(t *testing.T, url, token, workspace string) *seeder {
	auth := connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", "Bearer "+token)
			req.Header().Set("X-Workspace-ID", workspace)
			return next(ctx, req)
		}
	}))
	return &seeder{
		t: t, url: url, token: token, workspace: workspace,
		agents:   agentsv1connect.NewAgentServiceClient(http.DefaultClient, url+"/api", auth),
		boxes:    agentsv1connect.NewButterBoxServiceClient(http.DefaultClient, url+"/api", auth),
		files:    agentsv1connect.NewAgentFileServiceClient(http.DefaultClient, url+"/api", auth),
		sessions: agentsv1connect.NewSessionServiceClient(http.DefaultClient, url+"/api", auth),
	}
}

func (s *seeder) agent(a *agentsv1.Agent) {
	s.t.Helper()
	if _, err := s.agents.CreateAgent(s.t.Context(), connect.NewRequest(&agentsv1.CreateAgentRequest{Agent: a})); err != nil {
		s.t.Fatalf("CreateAgent(%s): %v", a.GetAgentId(), err)
	}
}

// fileAgent creates an agent with the tools agent_files_read_file and so on,
// over a space with one file, /docs/guide.md.
func (s *seeder) fileAgent(id string) {
	s.t.Helper()
	ctx := s.t.Context()
	if _, err := s.files.CreateAgentFileSpace(ctx, connect.NewRequest(&agentsv1.CreateAgentFileSpaceRequest{
		Space: &agentsv1.AgentFileSpace{Id: "docs", Name: "Docs"},
	})); err != nil {
		s.t.Fatal(err)
	}
	if _, err := s.files.WriteAgentFile(ctx, connect.NewRequest(&agentsv1.WriteAgentFileRequest{
		SpaceId: "docs", Path: "/guide.md", Content: "mounted content",
	})); err != nil {
		s.t.Fatal(err)
	}
	s.agent(&agentsv1.Agent{AgentId: id, Name: id, Type: agentsv1.AgentType_AGENT_TYPE_LLM, Config: &agentsv1.AgentConfig{
		Model: "fixture-model",
		FileMounts: []*agentsv1.AgentFileMount{{
			SpaceId: "docs", MountPath: "/docs",
			Permission: agentsv1.AgentFileMountPermission_AGENT_FILE_MOUNT_PERMISSION_READ,
		}},
	}})
}

// formAgent creates a workflow that asks with a form and waits.
func (s *seeder) formAgent(id string) {
	s.t.Helper()
	s.agent(&agentsv1.Agent{AgentId: id + "-draft", Name: id + "-draft", Type: agentsv1.AgentType_AGENT_TYPE_LLM,
		Config: &agentsv1.AgentConfig{Model: "fixture-model"}})
	s.agent(&agentsv1.Agent{
		AgentId: id, Name: id, Type: agentsv1.AgentType_AGENT_TYPE_WORKFLOW, ChildAgentIds: []string{id + "-draft"},
		Config: &agentsv1.AgentConfig{Workflow: &agentsv1.WorkflowConfig{
			Nodes: []*agentsv1.WorkflowNode{
				{Name: "draft", Kind: agentsv1.WorkflowNodeKind_WORKFLOW_NODE_KIND_AGENT, AgentId: id + "-draft"},
				{Name: "ask", Kind: agentsv1.WorkflowNodeKind_WORKFLOW_NODE_KIND_HUMAN_INPUT, Question: "Deploy this draft?",
					Form: &agentsv1.HumanInputForm{Title: "Deploy approval", Fields: []*agentsv1.HumanInputFormField{{
						Name: "env", Label: "Environment", Required: true,
						Type:    agentsv1.HumanInputFormFieldType_HUMAN_INPUT_FORM_FIELD_TYPE_SINGLE_CHOICE,
						Options: []*agentsv1.HumanInputFormOption{{Value: "prod", Label: "Production"}, {Value: "staging", Label: "Staging"}},
					}, {
						Name: "why", Label: "Reason", MaxLength: 5,
						Type: agentsv1.HumanInputFormFieldType_HUMAN_INPUT_FORM_FIELD_TYPE_TEXT,
					}}}},
			},
			Edges: []*agentsv1.WorkflowEdge{{From: "START", To: "draft"}, {From: "draft", To: "ask"}},
		}},
	})
}

// boxAgent creates a Cursor agent whose box is served by this test. Its runs
// last until the box answers, and the box answers every call with an error
// once release is called.
func (s *seeder) boxAgent(id string) (release func()) {
	s.t.Helper()
	released := make(chan struct{})
	box := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body) // else the server cannot see the client leave
		select {
		case <-released:
		case <-r.Context().Done():
		}
		http.Error(w, "the box is broken", http.StatusInternalServerError)
	}))
	var done bool
	release = func() {
		if !done {
			done = true
			close(released)
		}
	}
	s.t.Cleanup(func() { release(); box.Close() })
	created, err := s.boxes.CreateButterBox(s.t.Context(), connect.NewRequest(&agentsv1.CreateButterBoxRequest{
		Name: id + "-box", BaseUrl: box.URL, Enabled: true,
	}))
	if err != nil {
		s.t.Fatal(err)
	}
	s.agent(&agentsv1.Agent{AgentId: id, Name: id, Type: agentsv1.AgentType_AGENT_TYPE_CURSOR,
		Config: &agentsv1.AgentConfig{Cursor: &agentsv1.CursorAgentConfig{ButterboxId: created.Msg.GetButterBox().GetId()}}})
	return release
}

// start sends one message as a Detached Run and returns the stream.
// content is a string or AG-UI content parts.
func (s *seeder) start(agentID, threadID string, content any) io.ReadCloser {
	s.t.Helper()
	body, err := json.Marshal(map[string]any{
		"threadId": threadID, "runId": fmt.Sprintf("run-%s-%d", threadID, time.Now().UnixNano()),
		"messages": []any{map[string]any{"id": "m1", "role": "user", "content": content}},
		"tools":    []any{}, "context": []any{}, "state": map[string]any{},
		"forwardedProps": map[string]any{
			"butterRun":  map[string]any{"detach": true},
			"butterA2UI": map[string]any{"version": "v0.9.1", "catalogs": []string{"butter-basic-v1"}},
		},
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return s.do(http.MethodPost, "/api/agui/"+agentID, body, http.StatusOK)
}

// say runs one turn to its end and returns the stream's text.
func (s *seeder) say(agentID, threadID string, content any) string {
	s.t.Helper()
	stream := s.start(agentID, threadID, content)
	defer stream.Close()
	all, err := io.ReadAll(stream)
	if err != nil {
		s.t.Fatal(err)
	}
	return string(all)
}

func (s *seeder) do(method, path string, body []byte, want int) io.ReadCloser {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), method, s.url+path, bytes.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.token)
	req.Header.Set("X-Workspace-ID", s.workspace)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatal(err)
	}
	if res.StatusCode != want {
		text, _ := io.ReadAll(res.Body)
		res.Body.Close()
		s.t.Fatalf("%s %s: %d %s, want %d", method, path, res.StatusCode, text, want)
	}
	return res.Body
}
