// Package chat is the client for the conversations of the signed-in account:
// the list of them, one conversation with its cards, and the runs in one. It
// sends each request once; what to do next is for package live.
//
// A conversation is an AG-UI thread. On the server it is the session
// "agui-<thread>" of the app "agui", and the UI binding in that session's
// state names the agent it belongs to (ADR-0014).
package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"

	"go.orx.me/apps/butter/desktop/internal/authapi"
)

const (
	appName       = "agui"
	sessionPrefix = "agui-"
	bindingKey    = "butter:a2ui:binding"

	listTimeout = 30 * time.Second
	// A conversation holds its pictures, so it can be large.
	readTimeout = 2 * time.Minute

	maxHistoryBytes  = 256 << 20
	maxSnapshotBytes = 16 << 20
	// maxPages ends a listing whose server always names another page.
	maxPages = 1000
)

// Access is what the client sends its requests with; *account.Access is
// one. Do adds the token and the workspace.
type Access interface {
	Do(*http.Request) (*http.Response, error)
	APIBase() string
	UserID() string
	WorkspaceID() string
}

// Client reads one account's conversations in one workspace.
type Client struct {
	access   Access
	sessions agentsv1connect.SessionServiceClient
	agents   agentsv1connect.AgentServiceClient
}

// New returns the client for access.
func New(access Access) *Client {
	return &Client{
		access:   access,
		sessions: agentsv1connect.NewSessionServiceClient(access, access.APIBase()),
		agents:   agentsv1connect.NewAgentServiceClient(access, access.APIBase()),
	}
}

// Thread is one conversation in the list.
type Thread struct {
	ID        string
	AgentID   string
	AgentName string
	// AgentGone is whether the agent was deleted. The server then refuses
	// to show the conversation.
	AgentGone bool
	// Title is the conversation's own title, which can be empty.
	Title   string
	Updated time.Time
	// Running is whether a run is going on.
	Running bool
}

// Agent is one that a conversation can be started with.
type Agent struct{ ID, Name string }

// List is what the sidebar shows.
type List struct {
	// Threads are the account's conversations in the workspace, the one
	// used last first. Those from before conversations were bound to an
	// agent are left out, since they cannot be opened.
	Threads []Thread
	// Agents are in the order of their names.
	Agents []Agent
}

// List returns the conversations and the agents.
func (c *Client) List(ctx context.Context) (List, error) {
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()

	type agent struct {
		name string
		gone bool
	}
	var list List
	agents := map[string]agent{}
	err := pages(func(token string) (string, error) {
		res, err := c.agents.ListAgents(ctx, connect.NewRequest(&agentsv1.ListAgentsRequest{PageSize: 100, PageToken: token}))
		if err != nil {
			return "", authapi.Classify("list agents", err)
		}
		for _, a := range res.Msg.GetAgents() {
			name := strings.TrimSpace(a.GetDisplayName())
			if name == "" {
				name = a.GetName()
			}
			status := a.GetLifecycleStatus()
			if a.GetAgentId() != "" && (status == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_ACTIVE ||
				status == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_UNSPECIFIED) {
				list.Agents = append(list.Agents, Agent{ID: a.GetAgentId(), Name: name})
			}
			agents[a.GetAgentId()] = agent{name, status == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETING ||
				status == agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED}
		}
		return res.Msg.GetNextPageToken(), nil
	})
	if err != nil {
		return List{}, err
	}

	seen := map[string]bool{}
	err = pages(func(token string) (string, error) {
		res, err := c.sessions.ListSessions(ctx, connect.NewRequest(&agentsv1.ListSessionsRequest{
			AppName: appName,
			// A global admin gets the sessions of everybody without it.
			UserId:          c.access.UserID(),
			WorkspaceScoped: true,
			PageSize:        100,
			PageToken:       token,
		}))
		if err != nil {
			return "", authapi.Classify("list sessions", err)
		}
		for _, s := range res.Msg.GetSessions() {
			id, agentID, ok := binding(s, c.access.WorkspaceID())
			// Pages are counted from the newest, so a conversation used
			// meanwhile pushes one that was there onto the next page.
			if !ok || seen[id] {
				continue
			}
			seen[id] = true
			a, known := agents[agentID]
			list.Threads = append(list.Threads, Thread{
				ID: id, AgentID: agentID, AgentName: a.name, AgentGone: a.gone || !known,
				Title:   strings.TrimSpace(s.GetTitle()),
				Updated: s.GetLastUpdateTime().AsTime(),
				Running: s.GetLatestInvocationStatus() == agentsv1.InvocationStatus_INVOCATION_STATUS_RUNNING ||
					s.GetLatestInvocationStatus() == agentsv1.InvocationStatus_INVOCATION_STATUS_QUEUED,
			})
		}
		return res.Msg.GetNextPageToken(), nil
	})
	if err != nil {
		return List{}, err
	}
	slices.SortStableFunc(list.Threads, func(a, b Thread) int { return b.Updated.Compare(a.Updated) })
	slices.SortStableFunc(list.Agents, func(a, b Agent) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list, nil
}

// pages calls read with the token of each page, beginning with "".
func pages(read func(token string) (next string, err error)) error {
	token := ""
	for range maxPages {
		next, err := read(token)
		if err != nil || next == "" || next == token {
			return err
		}
		token = next
	}
	return nil
}

// binding returns the thread of session s and its agent, if its binding is
// for this workspace and this thread.
func binding(s *agentsv1.SessionInfo, workspaceID string) (threadID, agentID string, ok bool) {
	threadID, ok = strings.CutPrefix(s.GetSessionId(), sessionPrefix)
	if !ok || threadID == "" || s.GetAppName() != appName {
		return "", "", false
	}
	// The value is JSON in a string.
	var b struct {
		WorkspaceID string `json:"workspace_id"`
		AgentID     string `json:"agent_id"`
		ThreadID    string `json:"thread_id"`
	}
	value := s.GetState().GetFields()[bindingKey].GetStringValue()
	if json.Unmarshal([]byte(value), &b) != nil || b.WorkspaceID != workspaceID || b.ThreadID != threadID || b.AgentID == "" {
		return "", "", false
	}
	return threadID, b.AgentID, true
}

// do sends a request for resource of a thread. The caller closes the body.
func (c *Client) do(ctx context.Context, method string, t Thread, resource, accept string) (*http.Response, error) {
	address := fmt.Sprintf("%s/agui/%s/threads/%s/%s", c.access.APIBase(), url.PathEscape(t.AgentID), url.PathEscape(t.ID), resource)
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err != nil {
		return nil, authapi.Classify(resource, err)
	}
	req.Header.Set("Accept", accept)
	res, err := c.access.Do(req)
	if err != nil {
		return nil, authapi.Classify(resource, err)
	}
	return res, nil
}

// getJSON returns the JSON of a thread's resource.
func (c *Client) getJSON(ctx context.Context, t Thread, resource string, limit int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	res, err := c.do(ctx, http.MethodGet, t, resource, "application/json")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, authapi.StatusError(resource, res.StatusCode)
	}
	if !hasType(res, "application/json") {
		return nil, notButter(resource, errors.New("the answer is not JSON"))
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		// The answer broke off. HTTP/2 has errors of its own for that,
		// which do not tell that they are of the network.
		if err = authapi.Classify(resource, err); authapi.Is(err, authapi.KindNotButter) {
			err = &authapi.Error{Kind: authapi.KindNetwork, Op: resource, Err: err}
		}
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, &authapi.Error{Kind: authapi.KindUnknown, Op: resource, Err: fmt.Errorf("the answer has more than %d bytes", limit)}
	}
	return raw, nil
}

func hasType(res *http.Response, want string) bool {
	got, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	return err == nil && got == want
}

func notButter(op string, err error) error {
	return &authapi.Error{Kind: authapi.KindNotButter, Op: op, Err: err}
}
