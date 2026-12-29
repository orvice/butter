package http

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"google.golang.org/genai"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/apitoken"
	apitokenmemory "go.orx.me/apps/butter/internal/repo/apitoken/memory"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/workspace"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
	"go.orx.me/apps/butter/internal/runtime/runner"
	wsctx "go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// a2aSessionAuth is an auth.Repository that knows session tokens only; every
// other method is unused by the middleware and panics via the nil embed.
type a2aSessionAuth struct {
	auth.Repository
	users map[string]*agentsv1.User // session token -> user
}

func (a *a2aSessionAuth) LookupSession(_ context.Context, tokenHash string, _ time.Time) (*auth.Session, *agentsv1.User, error) {
	for token, user := range a.users {
		if hashSecret(token) == tokenHash {
			return &auth.Session{ID: "sess-" + user.GetId(), UserID: user.GetId()}, user, nil
		}
	}
	return nil, nil, auth.ErrSessionNotFound
}

func (a *a2aSessionAuth) TouchSession(context.Context, string, time.Time) error { return nil }

// a2aRunCall records one dispatch to the runner.
type a2aRunCall struct {
	agentName   string
	workspaceID string
	appName     string
}

type fakeA2ARunner struct {
	mu    sync.Mutex
	calls []a2aRunCall
}

func (f *fakeA2ARunner) Run(_ context.Context, agentName string, _ []*genai.Part, _ string, ctxInfo *agentsv1.ContextInfo, _ runner.EventCallback, _ runner.CompactionCallback) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, a2aRunCall{agentName: agentName, workspaceID: ctxInfo.GetWorkspaceId(), appName: ctxInfo.GetChannelName()})
	return "reply from " + agentName, nil
}

func (f *fakeA2ARunner) recorded() []a2aRunCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]a2aRunCall(nil), f.calls...)
}

const (
	a2aRootToken  = "root-secret"
	a2aMemberA    = "session-member-a"
	a2aMemberB    = "session-member-b"
	a2aOutsider   = "session-outsider"
	a2aAdmin      = "session-admin"
	a2aTokenWSA   = "bt_ws_a"
	a2aTokenWSB   = "bt_ws_b"
	a2aTestAgents = "shared"
)

// newA2AWorkspaceRouter wires the real AuthMiddleware (sessions, root token,
// API tokens, workspace membership) in front of the A2A handler. Workspaces
// ws-a and ws-b both own an A2A-enabled agent with the same agent_id
// ("shared"), so only workspace scoping can tell them apart.
func newA2AWorkspaceRouter(t *testing.T) (*gin.Engine, *fakeA2ARunner) {
	t.Helper()
	ctx := t.Context()

	wsRepo := workspacememory.New()
	for _, id := range []string{"ws-a", "ws-b"} {
		if _, err := wsRepo.CreateWorkspace(ctx, &agentsv1.Workspace{Id: id, Slug: id, Name: id}); err != nil {
			t.Fatalf("create workspace %s: %v", id, err)
		}
	}
	for ws, user := range map[string]string{"ws-a": "user-a", "ws-b": "user-b"} {
		if _, err := wsRepo.AddMember(ctx, &agentsv1.WorkspaceMember{WorkspaceId: ws, UserId: user}); err != nil {
			t.Fatalf("add member %s: %v", user, err)
		}
	}

	tokens := apitokenmemory.New()
	for token, ws := range map[string]string{a2aTokenWSA: "ws-a", a2aTokenWSB: "ws-b"} {
		if err := tokens.Create(ctx, &agentsv1.APIToken{
			Id: "id-" + ws, WorkspaceId: ws,
			Kind: agentsv1.APITokenKind_API_TOKEN_KIND_USER, Scopes: []string{"api:*"},
		}, hashSecret(token)); err != nil {
			t.Fatalf("create token for %s: %v", ws, err)
		}
	}

	sessions := &a2aSessionAuth{users: map[string]*agentsv1.User{
		a2aMemberA:  {Id: "user-a", Role: "member"},
		a2aMemberB:  {Id: "user-b", Role: "member"},
		a2aOutsider: {Id: "user-x", Role: "member"},
		a2aAdmin:    {Id: "user-admin", Role: "admin"},
	}}

	cfg := &config.AppConfig{
		APIToken: a2aRootToken,
		Agents: []agentsv1.Agent{
			{Name: "alpha", AgentId: a2aTestAgents, WorkspaceId: "ws-a", Description: "alpha agent", EnableA2A: true},
			{Name: "beta", AgentId: a2aTestAgents, WorkspaceId: "ws-b", Description: "beta agent", EnableA2A: true},
			{Name: "only-b", AgentId: "only-b", WorkspaceId: "ws-b", EnableA2A: true},
			{Name: "off-a", AgentId: "off-a", WorkspaceId: "ws-a", EnableA2A: false},
		},
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(AuthMiddleware(cfg,
		func() auth.Repository { return sessions },
		func() apitoken.Repository { return tokens },
		func() workspace.Repository { return wsRepo },
	))
	h := NewA2AHandler(cfg)
	rn := &fakeA2ARunner{}
	h.SetRunnerService(rn)
	h.Register(r)
	return r, rn
}

func a2aGet(r *gin.Engine, path, token, workspaceID string) *httptest.ResponseRecorder {
	req, _ := http.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if workspaceID != "" {
		req.Header.Set(wsctx.HeaderName, workspaceID)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func a2aSend(t *testing.T, r *gin.Engine, agentRef, token, workspaceID string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(JSONRPCRequest{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "tasks/send",
		Params: TaskSendParams{Message: Message{
			Role:  "user",
			Parts: []MessagePart{{Type: "text", Text: "hello"}},
		}},
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req, _ := http.NewRequest(http.MethodPost, "/a2a/"+agentRef, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if workspaceID != "" {
		req.Header.Set(wsctx.HeaderName, workspaceID)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

// rpcOutcome decodes a tasks/send response into its error message (empty on
// success) and the agent's reply text.
func rpcOutcome(t *testing.T, w *httptest.ResponseRecorder) (errMsg, reply string) {
	t.Helper()
	var resp struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Result *struct {
			Output struct {
				Parts []MessagePart `json:"parts"`
			} `json:"output"`
		} `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode response %q: %v", w.Body.String(), err)
	}
	if resp.Error != nil {
		return resp.Error.Message, ""
	}
	if resp.Result != nil && len(resp.Result.Output.Parts) > 0 {
		reply = resp.Result.Output.Parts[0].Text
	}
	return "", reply
}

func TestA2AWorkspace_AgentCardSameWorkspace(t *testing.T) {
	cases := []struct {
		name, token, workspace string
	}{
		{"member session", a2aMemberA, "ws-a"},
		{"api token", a2aTokenWSA, ""},
		{"admin session", a2aAdmin, "ws-a"},
		{"root token", a2aRootToken, "ws-a"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, _ := newA2AWorkspaceRouter(t)
			w := a2aGet(r, "/a2a/shared/.well-known/agent.json", tc.token, tc.workspace)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
			var card AgentCard
			if err := json.Unmarshal(w.Body.Bytes(), &card); err != nil {
				t.Fatalf("decode card: %v", err)
			}
			if card.Name != "alpha" || card.Description != "alpha agent" {
				t.Fatalf("card = %+v, want ws-a's agent", card)
			}
		})
	}
}

func TestA2AWorkspace_TaskSendSameWorkspace(t *testing.T) {
	cases := []struct {
		name, token, workspace string
	}{
		{"member session", a2aMemberA, "ws-a"},
		{"api token", a2aTokenWSA, ""},
		{"api token ignores a foreign header", a2aTokenWSA, "ws-b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, rn := newA2AWorkspaceRouter(t)
			w := a2aSend(t, r, "shared", tc.token, tc.workspace)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
			}
			if errMsg, reply := rpcOutcome(t, w); errMsg != "" || reply != "reply from alpha" {
				t.Fatalf("outcome = (%q, %q), want reply from alpha", errMsg, reply)
			}
			want := []a2aRunCall{{agentName: "alpha", workspaceID: "ws-a", appName: "a2a:ws-a:alpha"}}
			if got := rn.recorded(); len(got) != 1 || got[0] != want[0] {
				t.Fatalf("runner calls = %+v, want %+v", got, want)
			}
		})
	}
}

// Two workspaces expose an A2A agent with the same agent_id: each caller must
// reach the agent of its own workspace and never the other's.
func TestA2AWorkspace_SameAgentIDRoutesToOwnWorkspace(t *testing.T) {
	r, rn := newA2AWorkspaceRouter(t)

	for _, tc := range []struct {
		token, workspace, wantName, wantWS string
	}{
		{a2aMemberA, "ws-a", "alpha", "ws-a"},
		{a2aMemberB, "ws-b", "beta", "ws-b"},
		{a2aTokenWSA, "", "alpha", "ws-a"},
		{a2aTokenWSB, "", "beta", "ws-b"},
		// A global admin may select either workspace, and gets that one's agent.
		{a2aAdmin, "ws-a", "alpha", "ws-a"},
		{a2aAdmin, "ws-b", "beta", "ws-b"},
	} {
		card := a2aGet(r, "/a2a/shared/.well-known/agent.json", tc.token, tc.workspace)
		if card.Code != http.StatusOK {
			t.Fatalf("%s/%s card status = %d: %s", tc.token, tc.workspace, card.Code, card.Body.String())
		}
		var got AgentCard
		if err := json.Unmarshal(card.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode card: %v", err)
		}
		if got.Name != tc.wantName {
			t.Fatalf("%s/%s card name = %q, want %q", tc.token, tc.workspace, got.Name, tc.wantName)
		}

		before := len(rn.recorded())
		w := a2aSend(t, r, "shared", tc.token, tc.workspace)
		if errMsg, reply := rpcOutcome(t, w); errMsg != "" || reply != "reply from "+tc.wantName {
			t.Fatalf("%s/%s outcome = (%q, %q), want reply from %s", tc.token, tc.workspace, errMsg, reply, tc.wantName)
		}
		calls := rn.recorded()
		if len(calls) != before+1 {
			t.Fatalf("%s/%s runner calls = %d, want %d", tc.token, tc.workspace, len(calls), before+1)
		}
		if last := calls[len(calls)-1]; last.agentName != tc.wantName || last.workspaceID != tc.wantWS || !strings.Contains(last.appName, tc.wantWS) {
			t.Fatalf("%s/%s dispatched %+v, want agent %q in %q", tc.token, tc.workspace, last, tc.wantName, tc.wantWS)
		}
	}
}

func TestA2AWorkspace_CrossWorkspaceCannotReadOrCall(t *testing.T) {
	cases := []struct {
		name, token, workspace string
		wantStatus             int // agent card status
	}{
		// ws-b's member naming ws-a is refused by the middleware.
		{"other workspace's member selects ws-a", a2aMemberB, "ws-a", http.StatusForbidden},
		{"non-member selects ws-a", a2aOutsider, "ws-a", http.StatusForbidden},
		// Inside their own workspace, ws-a's callers do not see ws-b's agent.
		{"member of ws-a asks for ws-b only agent", a2aMemberA, "ws-a", http.StatusNotFound},
		{"ws-a api token asks for ws-b only agent", a2aTokenWSA, "", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, rn := newA2AWorkspaceRouter(t)

			// The 404 cases probe an agent that exists only in ws-b; the 403
			// cases probe the id both workspaces share.
			ref := "shared"
			if tc.wantStatus == http.StatusNotFound {
				ref = "only-b"
			}

			card := a2aGet(r, "/a2a/"+ref+"/.well-known/agent.json", tc.token, tc.workspace)
			if card.Code != tc.wantStatus {
				t.Fatalf("card status = %d, want %d: %s", card.Code, tc.wantStatus, card.Body.String())
			}

			w := a2aSend(t, r, ref, tc.token, tc.workspace)
			switch tc.wantStatus {
			case http.StatusForbidden:
				if w.Code != http.StatusForbidden {
					t.Fatalf("send status = %d, want 403", w.Code)
				}
			default:
				if errMsg, _ := rpcOutcome(t, w); errMsg != "agent not found" {
					t.Fatalf("send error = %q, want agent not found", errMsg)
				}
			}
			if calls := rn.recorded(); len(calls) != 0 {
				t.Fatalf("runner was called for a cross-workspace request: %+v", calls)
			}
		})
	}
}

// A caller cannot tell a disabled agent in its own workspace from an agent
// that lives in another workspace.
func TestA2AWorkspace_DisabledAndForeignAreIndistinguishable(t *testing.T) {
	r, _ := newA2AWorkspaceRouter(t)
	disabled := a2aGet(r, "/a2a/off-a/.well-known/agent.json", a2aMemberA, "ws-a")
	foreign := a2aGet(r, "/a2a/only-b/.well-known/agent.json", a2aMemberA, "ws-a")
	missing := a2aGet(r, "/a2a/nope/.well-known/agent.json", a2aMemberA, "ws-a")
	for name, w := range map[string]*httptest.ResponseRecorder{"disabled": disabled, "foreign": foreign, "missing": missing} {
		if w.Code != http.StatusNotFound || w.Body.String() != missing.Body.String() {
			t.Fatalf("%s: %d %q, want the same 404 as a missing agent (%q)", name, w.Code, w.Body.String(), missing.Body.String())
		}
	}
}

func TestA2AWorkspace_MissingOrInvalidWorkspaceContext(t *testing.T) {
	t.Run("session without header is rejected", func(t *testing.T) {
		r, rn := newA2AWorkspaceRouter(t)
		for _, token := range []string{a2aMemberA, a2aAdmin, a2aRootToken} {
			card := a2aGet(r, "/a2a/shared/.well-known/agent.json", token, "")
			if card.Code != http.StatusBadRequest {
				t.Fatalf("%s card status = %d, want 400: %s", token, card.Code, card.Body.String())
			}
			send := a2aSend(t, r, "shared", token, "")
			if send.Code != http.StatusBadRequest {
				t.Fatalf("%s send status = %d, want 400: %s", token, send.Code, send.Body.String())
			}
		}
		if calls := rn.recorded(); len(calls) != 0 {
			t.Fatalf("runner was called without a workspace: %+v", calls)
		}
	})

	t.Run("unknown workspace header is forbidden", func(t *testing.T) {
		r, rn := newA2AWorkspaceRouter(t)
		for _, token := range []string{a2aMemberA, a2aAdmin, a2aRootToken} {
			if w := a2aGet(r, "/a2a/shared/.well-known/agent.json", token, "ws-missing"); w.Code != http.StatusForbidden {
				t.Fatalf("%s card status = %d, want 403", token, w.Code)
			}
			if w := a2aSend(t, r, "shared", token, "ws-missing"); w.Code != http.StatusForbidden {
				t.Fatalf("%s send status = %d, want 403", token, w.Code)
			}
		}
		if calls := rn.recorded(); len(calls) != 0 {
			t.Fatalf("runner was called for an unknown workspace: %+v", calls)
		}
	})

	t.Run("unauthenticated dev mode without header is rejected", func(t *testing.T) {
		cfg := newTestConfig(agentsv1.Agent{Name: "alpha", AgentId: "shared", WorkspaceId: "ws-a", EnableA2A: true})
		r := setupTestRouter(cfg)
		req, _ := http.NewRequest(http.MethodGet, "/a2a/shared/.well-known/agent.json", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", w.Code)
		}
	})

	t.Run("agent without a workspace is never reachable", func(t *testing.T) {
		cfg := newTestConfig(agentsv1.Agent{Name: "legacy", AgentId: "legacy", EnableA2A: true})
		r := setupTestRouter(cfg)
		req, _ := http.NewRequest(http.MethodGet, "/a2a/legacy/.well-known/agent.json", nil)
		req.Header.Set(wsctx.HeaderName, "ws-a")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", w.Code)
		}
	})

	t.Run("no credentials", func(t *testing.T) {
		r, _ := newA2AWorkspaceRouter(t)
		if w := a2aGet(r, "/a2a/shared/.well-known/agent.json", "", "ws-a"); w.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", w.Code)
		}
	})
}
