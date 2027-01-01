package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"go.orx.me/apps/butter/internal/testsupport/s3fake"
)

// toolServer is an MCP server whose tools say whose it is.
func toolServer(t *testing.T, owner string) (url string, arrived <-chan struct{}, release func()) {
	t.Helper()
	server := mcp.NewServer(&mcp.Implementation{Name: owner}, nil)
	waiting, goOn := make(chan struct{}, 8), make(chan struct{})
	for _, name := range []string{"whoami", "delete_all", "slow"} {
		mcp.AddTool(server, &mcp.Tool{Name: name}, func(ctx context.Context, _ *mcp.CallToolRequest, _ map[string]any) (*mcp.CallToolResult, any, error) {
			if name == "slow" {
				waiting <- struct{}{}
				select {
				case <-goOn:
				case <-ctx.Done():
				}
			}
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: name + " of " + owner}}}, nil, nil
		})
	}
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{Stateless: true})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Upstream") != "secret-of-"+owner {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/mcp", waiting, func() { close(goOn) }
}

func toolCall(name string) string {
	return `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"` + name + `","arguments":{"q":"hello","api_key":"ARGUMENT-SECRET"}}}`
}

const toolList = `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`

// h2cListening is the line in which a server says where it speaks HTTP/2.
var h2cListening = regexp.MustCompile(`msg="h2c server listening".* addr=(\S+)`)

func (s *server) h2c(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile(s.log)
	check(t, err)
	found := h2cListening.FindSubmatch(text)
	if found == nil {
		t.Fatal("the log does not say where HTTP/2 is served")
	}
	return "http://" + string(found[1]) + "/api"
}

func TestMCPGateway(t *testing.T) {
	cfg := configure(t, s3fake.New(t).URL(), object{"outbound": object{"allow": []string{"127.0.0.1"}}, "api_token": "the-root-token"})
	admin := launch(t, cfg)
	admin.ready(t)
	admin.login(t)
	second := launch(t, cfg)
	second.ready(t)
	db := openPostgres(t, cfg)

	alice, bob, carol := newParty(t, admin, "alice"), newParty(t, admin, "bob"), newParty(t, admin, "carol")
	alice.must(t, "WorkspaceService/AddWorkspaceMember", `{"workspace_id":"`+alice.workspace+`","username":"carol","role":"member"}`)
	member := carol.as(carol.token, alice.workspace)
	elsewhere := *alice // the same, at the other process
	elsewhere.url = second.url

	url, arrived, release := toolServer(t, "alice")
	bobs, _, _ := toolServer(t, "bob")
	config := func(owner, url, more string) string {
		return `{"mcp_server":{"id":"tools","name":"tools","transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","url":"` + url + `","headers":{"X-Upstream":"secret-of-` + owner + `"}` + more + `}}`
	}
	alice.must(t, "MCPServerService/CreateMCPServer", config("alice", url, ""))
	bob.must(t, "MCPServerService/CreateMCPServer", config("bob", bobs, ""))

	newKey := func(p *party, grants string) (id, secret string) {
		t.Helper()
		key := p.must(t, "MCPGatewayService/CreateMCPGatewayKey", `{"name":"laptop","grants":[`+grants+`]}`)
		return at(t, key, "key", "id"), at(t, key, "secret")
	}
	id, key := newKey(alice, `{"server_id":"tools","tools":["whoami","slow"]}`)

	t.Run("a key uses what it was given, at every process", func(t *testing.T) {
		for _, p := range []*party{alice, &elsewhere} {
			if got := p.gateway(t, key, "tools", toolCall("whoami")); !strings.Contains(got, "whoami of alice") {
				t.Errorf("call = %s", got)
			}
			if got := p.gateway(t, key, "tools", toolList); !strings.Contains(got, "whoami") || strings.Contains(got, "delete_all") {
				t.Errorf("tools = %s", got)
			}
			if got := p.gateway(t, key, "tools", toolCall("delete_all")); !strings.Contains(got, "-32602") || strings.Contains(got, "of alice") {
				t.Errorf("another tool = %s", got)
			}
		}
		_, bobsKey := newKey(bob, `{"server_id":"tools","all_tools":true}`)
		if got := bob.gateway(t, bobsKey, "tools", toolCall("whoami")); !strings.Contains(got, "whoami of bob") {
			t.Errorf("bob's server of the same name = %s", got)
		}
		if got := bob.gateway(t, key, "tools", toolCall("whoami")); !strings.HasPrefix(got, "401 ") {
			t.Errorf("alice's key at bob's server = %s", got)
		}
		_, nothing := newKey(alice, "")
		if got := alice.gateway(t, nothing, "tools", toolList); !strings.HasPrefix(got, "404 ") {
			t.Errorf("a key without grants = %s", got)
		}
	})

	t.Run("keys and other credentials do not stand in for each other", func(t *testing.T) {
		withKey := alice.as(key, alice.workspace)
		for _, name := range []string{"AgentService/ListAgents", "MCPServerService/ListMCPServers", "MCPGatewayService/ListMCPGatewayKeys", "DaemonConnectorService/Poll"} {
			if got := withKey.rpc(t, name, `{}`); !strings.HasPrefix(got, "401 ") {
				t.Errorf("%s with a gateway key = %s", name, got)
			}
		}
		if got := withKey.send(t, http.MethodPost, "/api/workspaces/"+alice.workspace+"/mcp", toolList, "application/json"); !strings.HasPrefix(got, "401 ") {
			t.Errorf("the workspace's own MCP server with a gateway key = %s", got)
		}
		token := at(t, alice.must(t, "APITokenService/CreateAPIToken", `{"name":"x"}`), "secret")
		for name, secret := range map[string]string{"session": alice.token, "API token": token, "automation token": alice.editor, "root token": "the-root-token", "nothing": ""} {
			if got := alice.gateway(t, secret, "tools", toolList); !strings.HasPrefix(got, "401 ") {
				t.Errorf("the gateway with a %s = %s", name, got)
			}
		}
		for name, s := range map[string]*server{"member": member, "API token": alice.as(token, "")} {
			for _, rpc := range []string{"CreateMCPGatewayKey|{\"name\":\"x\"}", "UpdateMCPGatewayKey|{\"id\":\"" + id + "\"}", "RevokeMCPGatewayKey|{\"id\":\"" + id + "\"}", "ListMCPGatewayCalls|{}"} {
				method, body, _ := strings.Cut(rpc, "|")
				if got := s.rpc(t, "MCPGatewayService/"+method, body); !strings.HasPrefix(got, "401 ") && !strings.HasPrefix(got, "403 ") {
					t.Errorf("%s as %s = %s", method, name, got)
				}
			}
		}
	})

	calls := func(filter string) string {
		t.Helper()
		got := alice.rpc(t, "MCPGatewayService/ListMCPGatewayCalls", filter)
		if !strings.HasPrefix(got, "200 ") {
			t.Fatalf("calls %s = %s", filter, got)
		}
		return strings.ReplaceAll(got, " ", "")
	}
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s did not happen", what)
			}
		}
	}

	t.Run("calls are on record", func(t *testing.T) {
		eventually("six records", func() bool { return strings.Count(calls(`{"key_id":"`+id+`"}`), `"started_at"`) == 6 })
		got := calls(`{"key_id":"` + id + `","result":"MCP_GATEWAY_CALL_RESULT_DENIED"}`)
		if strings.Count(got, `"tool":"delete_all"`) != 2 || strings.Contains(got, "whoami") || !strings.Contains(got, `\"q\":\"hello\"`) {
			t.Errorf("denied calls = %s", got)
		}
		if got := calls(`{"tool":"whoami","page_size":1}`); strings.Count(got, `"started_at"`) != 1 || !strings.Contains(got, "next_page_token") || !strings.Contains(got, "RESULT_SUCCESS") {
			t.Errorf("a page = %s", got)
		}
		// Neither secrets nor what the tools said.
		for _, table := range []string{"mcp_gateway_calls", "mcp_gateway_keys"} {
			rows, err := db.QueryContext(t.Context(), `SELECT row_to_json(x)::text FROM `+table+` x`)
			check(t, err)
			for rows.Next() {
				var row string
				check(t, rows.Scan(&row))
				for _, secret := range []string{key, "ARGUMENT-SECRET", "secret-of-alice", "of alice"} {
					if strings.Contains(row, secret) {
						t.Errorf("%s holds %q: %s", table, secret, row)
					}
				}
			}
			check(t, rows.Close())
		}
		if got := bob.rpc(t, "MCPGatewayService/ListMCPGatewayCalls", `{"key_id":"`+id+`"}`); strings.Contains(got, "whoami") {
			t.Errorf("bob reads alice's calls: %s", got)
		}
	})

	t.Run("a change holds from the next request on, at the other process", func(t *testing.T) {
		alice.must(t, "MCPServerService/UpdateMCPServer", config("alice", url, `,"tool_filter":["slow"]`))
		if got := elsewhere.gateway(t, key, "tools", toolCall("whoami")); !strings.Contains(got, "-32602") {
			t.Errorf("a tool that the filter now leaves out = %s", got)
		}
		alice.must(t, "MCPServerService/UpdateMCPServer", config("alice", url, ``))
		other, secret := newKey(alice, `{"server_id":"tools","all_tools":true}`)
		if got := elsewhere.gateway(t, secret, "tools", toolCall("whoami")); !strings.HasPrefix(got, "200 ") {
			t.Fatalf("the key does not work: %s", got)
		}
		alice.must(t, "MCPGatewayService/UpdateMCPGatewayKey", `{"id":"`+other+`","grants":[{"server_id":"tools","tools":["slow"]}]}`)
		if got := elsewhere.gateway(t, secret, "tools", toolCall("whoami")); !strings.Contains(got, "-32602") {
			t.Errorf("a tool that was taken from the key = %s", got)
		}
		alice.must(t, "MCPGatewayService/RevokeMCPGatewayKey", `{"id":"`+other+`"}`)
		if got := elsewhere.gateway(t, secret, "tools", toolList); !strings.HasPrefix(got, "401 ") {
			t.Errorf("a revoked key = %s", got)
		}
	})

	t.Run("a new server does not inherit the access to an old one", func(t *testing.T) {
		old := strings.ReplaceAll(config("alice", url, ""), `"tools"`, `"old"`)
		alice.must(t, "MCPServerService/CreateMCPServer", old)
		_, secret := newKey(alice, `{"server_id":"old","all_tools":true}`)
		// An agent needs the server, so it stays, and so does the access.
		alice.must(t, "ModelProviderService/CreateModelProvider", `{"model_provider":{"name":"m","type":"openai","base_url":"http://127.0.0.1:1","api_key":"k","models":[{"name":"model-a"}]}}`)
		alice.must(t, "AgentService/CreateAgent", `{"agent":{"name":"a","agent_id":"a","type":"AGENT_TYPE_LLM","config":{"model":"model-a","mcp_server_ids":["old"]}}}`)
		if got := alice.rpc(t, "MCPServerService/DeleteMCPServer", `{"id":"old"}`); strings.HasPrefix(got, "200 ") {
			t.Fatalf("a server that an agent needs was deleted: %s", got)
		}
		if got := alice.gateway(t, secret, "old", toolCall("whoami")); !strings.Contains(got, "whoami of alice") {
			t.Errorf("after a delete that failed = %s", got)
		}
		alice.must(t, "AgentService/UpdateAgent", `{"agent":{"name":"a","agent_id":"a","type":"AGENT_TYPE_LLM","config":{"model":"model-a"}}}`)
		alice.must(t, "MCPServerService/DeleteMCPServer", `{"id":"old"}`)
		alice.must(t, "MCPServerService/CreateMCPServer", old)
		if got := alice.gateway(t, secret, "old", toolList); !strings.HasPrefix(got, "404 ") {
			t.Errorf("the new server = %s", got)
		}
	})

	t.Run("a shutdown waits for calls", func(t *testing.T) {
		// Over HTTP/2 without TLS, where the HTTP server itself would not wait.
		protocols := new(http.Protocols)
		protocols.SetUnencryptedHTTP2(true)
		client := &http.Client{Transport: &http.Transport{Protocols: protocols, DialContext: (&net.Dialer{}).DialContext}}
		answers := make(chan string, 1)
		go func() {
			req, _ := http.NewRequest(http.MethodPost, second.h2c(t)+"/workspaces/"+alice.workspace+"/mcp-gateway/tools", bytes.NewReader([]byte(toolCall("slow"))))
			req.Header.Set("X-MCP-Key", key)
			resp, err := client.Do(req)
			if err != nil {
				answers <- err.Error()
				return
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			answers <- fmt.Sprint(resp.ProtoMajor, " ", string(body), err)
		}()
		<-arrived
		time.AfterFunc(500*time.Millisecond, release)
		second.stop(t)
		if got := <-answers; !strings.HasPrefix(got, "2 ") || !strings.Contains(got, "slow of alice") {
			t.Errorf("the call in flight = %s", got)
		}
		if got := calls(`{"tool":"slow"}`); !strings.Contains(got, "RESULT_SUCCESS") {
			t.Errorf("its record = %s", got)
		}
	})

	t.Run("nothing is left of a deleted workspace", func(t *testing.T) {
		alice.must(t, "WorkspaceService/DeleteWorkspace", `{"id":"`+alice.workspace+`"}`)
		if got := alice.gateway(t, key, "tools", toolList); !strings.HasPrefix(got, "401 ") {
			t.Errorf("its key = %s", got)
		}
		if left := traces(t, db, alice.workspace); slices.ContainsFunc(left, func(table string) bool { return strings.HasPrefix(table, "mcp_gateway") }) {
			t.Errorf("left in %v", left)
		}
	})
}
