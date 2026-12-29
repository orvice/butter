package main

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"go.orx.me/apps/butter/internal/testsupport/openaifake"
	"go.orx.me/apps/butter/internal/testsupport/s3fake"
)

// followed are the fields of the API with an address that Butter connects to for
// the user who entered it. TestOutboundAddresses tries each.
var followed = []string{
	"AutomationCallWebhookStep.url",
	"AutomationDelivery.webhook_url",
	"BarkDestination.server_url",
	"ButterBox.base_url", "CreateButterBoxRequest.base_url", "UpdateButterBoxRequest.base_url",
	"DiscordNotifyTarget.webhook_url",
	"LarkNotifyTarget.webhook_url",
	"MCPServer.url",
	"MCPServerOAuth2Config.authorization_server_url", "MCPServerOAuth2Config.resource",
	"MCPServerOAuth2Config.resource_metadata_url", "MCPServerOAuth2Config.token_url",
	"ModelProvider.base_url",
	"RemoteAgent.url",
	"WorkspaceMemoryConfig.base_url", "PutWorkspaceMemoryConfigRequest.base_url",
}

// notFollowed are the other ones.
var notFollowed = map[string][]string{
	"opened by a browser or an app": {
		"BarkDestination.url", "BarkNotifyTarget.url", "BeginLinearInstallRequest.return_url", "BeginOAuthFlowRequest.redirect_uri",
		"BeginPlaneInstallRequest.return_url", "DiscordNotifyTarget.avatar_url", "MCPServerOAuth2Config.authorization_url",
		"NativeOAuthClient.return_uri", "NativeOAuthHandoff.return_url", "StartMCPServerOAuthRequest.return_url",
		"UpdateProfileRequest.avatar_url", "User.avatar_url", "WorkspaceMember.avatar_url",
	},
	"made or read by Butter": {
		"LinearApp.callback_url", "LinearApp.webhook_url", "PlaneApp.callback_url", "PlaneApp.webhook_url", "SessionEvent.trace_url",
		"TelegramChannelStatus.webhook_url", "WorkStationConnection.instance_url", "WorkStationConnection.web_base_url", "WorkStationItem.url",
	},
	"the administrator's": {
		"GitHost.api_base_url", "GitHost.web_base_url", "LinearSettings.public_base_url", "PlaneProviderProfile.api_base_url",
		"PlaneProviderProfile.oauth_base_url", "PlaneProviderProfile.web_base_url", "PlaneSettings.public_base_url",
		"TelegramSettings.webhook_base_url", "WorkStationHost.api_base_url", "WorkStationHost.web_base_url",
	},
	"refused or retired": {"BarkNotifyTarget.server_url", "TelegramChannelConfig.webhook_url"},
}

func TestEveryAddressOfTheAPIIsSortedOut(t *testing.T) {
	known := slices.Concat(append(slices.Collect(maps.Values(notFollowed)), followed)...)
	seen := 0
	var walk func(protoreflect.MessageDescriptors)
	walk = func(messages protoreflect.MessageDescriptors) {
		for i := range messages.Len() {
			m := messages.Get(i)
			for j := range m.Fields().Len() {
				field := string(m.Fields().Get(j).Name())
				if m.Fields().Get(j).Kind() != protoreflect.StringKind || !strings.HasSuffix(field, "url") && !strings.HasSuffix(field, "uri") || strings.HasSuffix(string(m.Name()), "Response") {
					continue
				}
				seen++
				if name := string(m.Name()) + "." + field; !slices.Contains(known, name) {
					t.Errorf("%s is new: if Butter connects to it for the user who entered it, that has to go through internal/netguard, and into TestOutboundAddresses", name)
				}
			}
			walk(m.Messages())
		}
	}
	protoregistry.GlobalFiles.RangeFilesByPackage("agents.v1", func(file protoreflect.FileDescriptor) bool {
		walk(file.Messages())
		return true
	})
	if seen < 40 {
		t.Errorf("found only %d addresses", seen)
	}
}

// Every address that a user can enter leads through internal/netguard. The
// server here listens on one port, which is out of bounds as 127.0.0.1 and
// allowed as localhost.
func TestOutboundAddresses(t *testing.T) {
	redisAddr := os.Getenv("REDIS_ADDR")
	if redisAddr == "" {
		t.Skip("REDIS_ADDR is required for the end-to-end test")
	}
	objects, model := s3fake.New(t), openaifake.New(t)
	cfg := object{
		"redis_addr":  redisAddr,
		"store":       object{"s3": object{"main": object{"endpoint": objects.URL(), "ak": "a", "sk": "s", "region": "us-east-1", "bucket": "bucket", "use_path_style": true}}},
		"sessions":    object{"s3_bucket": "main", "key_prefix": "sessions"},
		"skills":      object{"s3_bucket": "main", "key_prefix": "skills"},
		"agent_files": object{"s3_bucket": "main", "key_prefix": "files"},
		"auth":        object{"initial_admin_username": "admin", "initial_admin_password": "e2e-password", "session_ttl": "1h"},
		"mcp_oauth":   object{"encryption_key": "0123456789abcdef0123456789abcdef", "callback_base_url": "http://localhost", "allow_insecure_http": true},
		"outbound":    object{"allow": []string{"localhost"}},
	}
	usePostgres(t, cfg)
	s := launch(t, cfg)
	s.ready(t)
	s.login(t)
	answer(model, "fine")
	s.must(t, "ModelProviderService/CreateModelProvider", `{"model_provider":{"name":"model","type":"openai","base_url":"`+strings.Replace(model.URL(), "127.0.0.1", "localhost", 1)+`","api_key":"k","models":[{"name":"model-a"}]}}`)

	var mu sync.Mutex
	var paths []string
	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, elsewhere := r.Host, strings.HasPrefix(r.URL.Path, "/elsewhere/")
		if elsewhere { // that the card is read from here is allowed
			host = strings.Split(r.URL.Path, "/")[2]
		} else {
			mu.Lock()
			paths = append(paths, r.Method+" "+r.URL.Path)
			mu.Unlock()
		}
		if strings.Contains(r.URL.Path, "agent-card") { // which says where to go on
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"name":"a","protocolVersion":"0.3.0","preferredTransport":"JSONRPC","capabilities":{},"skills":[],"defaultInputModes":["text"],"defaultOutputModes":["text"],"version":"1","url":"http://`+host+`/rpc"}`)
			return
		}
		http.Error(w, "no", http.StatusTeapot)
	}))
	t.Cleanup(inner.Close)
	arrived := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := paths
		paths = nil
		return out
	}

	agent := func(id, fields string) string {
		s.must(t, "AgentService/CreateAgent", fmt.Sprintf(`{"agent":{"name":%q,"agent_id":%q,%s}}`, id, id, fields))
		return s.rpc(t, "AgentService/InvokeAgent", fmt.Sprintf(`{"agent_id":%q,"input":"hi"}`, id))
	}
	create := func(name, body, kind string) string { return at(t, s.must(t, name, body), kind, "id") }
	run := func(id, steps, rest string) string {
		s.must(t, "AutomationService/CreateAutomation", fmt.Sprintf(`{"automation":{"name":%q,"enabled":true,"trigger":{"type":"AUTOMATION_TRIGGER_TYPE_MANUAL"},"steps":[%s]%s}}`, id, steps, rest))
		run := at(t, s.must(t, "AutomationService/RunAutomationNow", fmt.Sprintf(`{"name":%q}`, id)), "run", "id")
		for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			got := s.rpc(t, "AutomationService/GetAutomationRun", fmt.Sprintf(`{"id":%q}`, run))
			if strings.Contains(got, "finished_at") {
				time.Sleep(300 * time.Millisecond) // the delivery follows
				return got
			}
			if time.Now().After(deadline) {
				t.Fatalf("the automation %s does not finish: %s", id, got)
			}
		}
	}
	notify := func(id, target string) string {
		s.must(t, "NotifyGroupService/CreateNotifyGroup", fmt.Sprintf(`{"notify_group":{"name":%q,"enabled":true,"targets":[{"name":"x","enabled":true,%s}]}}`, id, target))
		return run(id, `{"name":"n","type":"AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP","send_notify_group":{"notify_group_name":"`+id+`","message":"hi"}}`, "")
	}
	mcp := func(id, base, more string) {
		s.must(t, "MCPServerService/CreateMCPServer", fmt.Sprintf(`{"mcp_server":{"id":%q,"name":%q,"url":"%s/mcp"%s}}`, id, id, base, more))
	}
	oauth := func(fields string) string {
		return `,"transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP","auth":{"type":"MCP_SERVER_AUTH_TYPE_OAUTH2","oauth2":{` + fields + `}}`
	}
	const streamable, sse = `,"transport":"MCP_SERVER_TRANSPORT_STREAMABLE_HTTP"`, `,"transport":"MCP_SERVER_TRANSPORT_SSE"`

	// What uses the address base. id is for the names of what it creates.
	uses := []struct {
		name string
		try  func(id, base string) string
	}{
		{"OpenAI model", func(id, base string) string {
			s.must(t, "ModelProviderService/CreateModelProvider", fmt.Sprintf(`{"model_provider":{"name":%q,"type":"openai","base_url":%q,"api_key":"k","models":[{"name":%q}]}}`, id, base, id))
			return agent(id, `"type":"AGENT_TYPE_LLM","config":{"model":"`+id+`"}`)
		}},
		{"Gemini model", func(id, base string) string {
			s.must(t, "ModelProviderService/CreateModelProvider", fmt.Sprintf(`{"model_provider":{"name":%q,"type":"gemini","base_url":%q,"api_key":"k","models":[{"name":%q}]}}`, id, base, id))
			return agent(id, `"type":"AGENT_TYPE_LLM","config":{"model":"`+id+`"}`)
		}},
		{"model group", func(id, base string) string {
			for _, kind := range []string{"openai", "gemini"} {
				s.must(t, "ModelProviderService/CreateModelProvider", fmt.Sprintf(`{"model_provider":{"name":"%s-%s","type":%q,"base_url":%q,"api_key":"k","models":[{"name":"%s-%s"}]}}`, id, kind, kind, base, id, kind))
			}
			group := at(t, s.must(t, "ModelGroupService/CreateModelGroup", fmt.Sprintf(`{"model_group":{"name":%q,"members":[{"provider":"%s-openai","model":"%s-openai"},{"provider":"%s-gemini","model":"%s-gemini"}]}}`, id, id, id, id, id)), "model_group", "group_id")
			return agent(id, `"type":"AGENT_TYPE_LLM","config":{"model":"group:`+group+`"}`)
		}},
		{"MCP server", func(id, base string) string {
			mcp(id, base, streamable)
			return s.rpc(t, "MCPServerService/GetMCPServerStatus", `{"id":"`+id+`"}`)
		}},
		{"MCP server over SSE, its tools", func(id, base string) string {
			mcp(id, base, sse)
			return s.rpc(t, "MCPServerService/ListMCPTools", `{"server_id":"`+id+`"}`)
		}},
		{"MCP server with headers and a timeout", func(id, base string) string {
			mcp(id, base, streamable+`,"timeout_seconds":5,"headers":{"X-Key":"k"}`)
			return s.rpc(t, "MCPServerService/GetMCPServerStatus", `{"id":"`+id+`"}`)
		}},
		{"MCP server of an agent", func(id, base string) string {
			mcp(id, base, streamable)
			return agent(id, `"type":"AGENT_TYPE_LLM","config":{"model":"model-a","mcp_server_ids":["`+id+`"]}`)
		}},
		{"MCP OAuth, by the resource", func(id, base string) string {
			mcp(id, base, oauth(`"resource":"`+base+`/mcp"`))
			return s.rpc(t, "MCPServerService/StartMCPServerOAuth", `{"server_id":"`+id+`"}`)
		}},
		{"MCP OAuth, by its metadata", func(id, base string) string {
			mcp(id, base, oauth(`"resource":"https://mcp.example.com","resource_metadata_url":"`+base+`/metadata"`))
			return s.rpc(t, "MCPServerService/StartMCPServerOAuth", `{"server_id":"`+id+`"}`)
		}},
		{"MCP OAuth, by the server", func(id, base string) string {
			mcp(id, base, oauth(`"resource":"https://mcp.example.com","authorization_server_url":"`+base+`"`))
			return s.rpc(t, "MCPServerService/StartMCPServerOAuth", `{"server_id":"`+id+`"}`)
		}},
		{"MCP OAuth, the token", func(id, base string) string {
			mcp(id, base, oauth(`"resource":"https://mcp.example.com","authorization_url":"https://auth.example.com/authorize","token_url":"`+base+`/token","client_id":"c"`))
			flow := s.must(t, "MCPServerService/StartMCPServerOAuth", `{"server_id":"`+id+`"}`)
			login, err := url.Parse(at(t, flow, "authorization_url"))
			check(t, err)
			arrived() // only the token counts here
			return s.rpc(t, "MCPServerService/CompleteMCPServerOAuth", fmt.Sprintf(`{"flow_id":%q,"code":"c","state":%q}`, at(t, flow, "flow_id"), login.Query().Get("state")))
		}},
		{"A2A agent, its status", func(id, base string) string {
			s.must(t, "RemoteAgentService/CreateRemoteAgent", fmt.Sprintf(`{"remote_agent":{"id":%q,"name":%q,"protocol":"REMOTE_AGENT_PROTOCOL_A2A","url":%q}}`, id, id, base))
			return s.rpc(t, "RemoteAgentService/GetRemoteAgentStatus", `{"id":"`+id+`"}`)
		}},
		{"A2A agent", func(id, base string) string {
			s.must(t, "RemoteAgentService/CreateRemoteAgent", fmt.Sprintf(`{"remote_agent":{"id":%q,"name":"remote_%s","protocol":"REMOTE_AGENT_PROTOCOL_A2A","url":%q}}`, id, strings.ReplaceAll(id, "-", "_"), base))
			return agent(id, `"type":"AGENT_TYPE_SEQUENTIAL","config":{"remote_agent_ids":["`+id+`"]}`)
		}},
		{"A2A agent whose card names the address", func(id, base string) string {
			allowed := strings.Replace(inner.URL, "127.0.0.1", "localhost", 1) + "/elsewhere/" + strings.TrimPrefix(base, "http://")
			s.must(t, "RemoteAgentService/CreateRemoteAgent", fmt.Sprintf(`{"remote_agent":{"id":%q,"name":"remote_%s","protocol":"REMOTE_AGENT_PROTOCOL_A2A","url":%q}}`, id, strings.ReplaceAll(id, "-", "_"), allowed))
			return agent(id, `"type":"AGENT_TYPE_SEQUENTIAL","config":{"remote_agent_ids":["`+id+`"]}`)
		}},
		{"OpenCode agent, its status", func(id, base string) string {
			s.must(t, "RemoteAgentService/CreateRemoteAgent", fmt.Sprintf(`{"remote_agent":{"id":%q,"name":%q,"protocol":"REMOTE_AGENT_PROTOCOL_OPENCODE_HTTP","url":%q}}`, id, id, base))
			return s.rpc(t, "RemoteAgentService/GetRemoteAgentStatus", `{"id":"`+id+`"}`)
		}},
		{"OpenCode agent", func(id, base string) string {
			s.must(t, "RemoteAgentService/CreateRemoteAgent", fmt.Sprintf(`{"remote_agent":{"id":%q,"name":"remote_%s","protocol":"REMOTE_AGENT_PROTOCOL_OPENCODE_HTTP","url":%q}}`, id, strings.ReplaceAll(id, "-", "_"), base))
			return agent(id, `"type":"AGENT_TYPE_SEQUENTIAL","config":{"remote_agent_ids":["`+id+`"]}`)
		}},
		{"ButterBox", func(id, base string) string {
			box := create("ButterBoxService/CreateButterBox", fmt.Sprintf(`{"name":%q,"base_url":%q,"enabled":true}`, id, base), "butter_box")
			return s.rpc(t, "ButterBoxService/GetButterBoxStatus", `{"id":"`+box+`"}`)
		}},
		{"ButterBox, its Cursor models", func(id, base string) string {
			box := create("ButterBoxService/CreateButterBox", fmt.Sprintf(`{"name":%q,"base_url":%q,"enabled":true,"token":"t"}`, id, base), "butter_box")
			return s.rpc(t, "ButterBoxService/ListButterBoxCursorModels", `{"id":"`+box+`"}`)
		}},
		{"Pi agent", func(id, base string) string {
			box := create("ButterBoxService/CreateButterBox", fmt.Sprintf(`{"name":%q,"base_url":%q,"enabled":true}`, id, base), "butter_box")
			return agent(id, `"type":"AGENT_TYPE_PI","config":{"pi":{"butterbox_id":"`+box+`","working_dir":"/tmp"}}`)
		}},
		{"Cursor agent", func(id, base string) string {
			box := create("ButterBoxService/CreateButterBox", fmt.Sprintf(`{"name":%q,"base_url":%q,"enabled":true}`, id, base), "butter_box")
			return agent(id, `"type":"AGENT_TYPE_CURSOR","config":{"cursor":{"butterbox_id":"`+box+`","working_dir":"/tmp"}}`)
		}},
		{"mem0 server, when it is entered", func(id, base string) string {
			return s.rpc(t, "WorkspaceMemoryConfigService/PutWorkspaceMemoryConfig", `{"base_url":"`+base+`","enabled":true}`)
		}},
		{"mem0 server", func(id, base string) string {
			return s.rpc(t, "WorkspaceMemoryService/SearchWorkspaceMemories", `{"query":"x","scope":"WORKSPACE_MEMORY_SCOPE_WORKSPACE"}`)
		}},
		{"Bark", func(id, base string) string {
			destination := create("BarkDestinationService/CreateBarkDestination", fmt.Sprintf(`{"destination":{"key":%q,"name":%q,"server_url":%q,"outbound_enabled":true},"device_key":"k"}`, id, id, base), "destination")
			return s.rpc(t, "BarkDestinationService/SendBarkTestMessage", `{"id":"`+destination+`","text":"hi"}`)
		}},
		{"Lark", func(id, base string) string {
			return notify(id, `"type":"NOTIFY_TARGET_TYPE_LARK_WEBHOOK","lark":{"webhook_url":"`+base+`"}`)
		}},
		{"Discord", func(id, base string) string {
			return notify(id, `"type":"NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK","discord":{"webhook_url":"`+base+`"}`)
		}},
		{"webhook step", func(id, base string) string {
			return run(id, `{"name":"w","type":"AUTOMATION_STEP_TYPE_CALL_WEBHOOK","call_webhook":{"url":"`+base+`","method":"GET"}}`, "")
		}},
		{"webhook delivery", func(id, base string) string {
			return run(id, `{"name":"a","type":"AUTOMATION_STEP_TYPE_INVOKE_AGENT","invoke_agent":{"agent_id":"plain","input":"hi"}}`, `,"delivery":{"type":"AUTOMATION_DELIVERY_TYPE_WEBHOOK","webhook_url":"`+base+`"}`)
		}},
	}
	agent("plain", `"type":"AGENT_TYPE_LLM","config":{"model":"model-a"}`)
	// The mem0 server is one per workspace, so all of one host come first.
	for prefix, host := range map[string]string{"in": "127.0.0.1", "out": "localhost"} {
		base := strings.Replace(inner.URL, "127.0.0.1", host, 1)
		for i, use := range uses {
			got := use.try(fmt.Sprintf("%s-%d", prefix, i), base)
			paths := arrived()
			if host == "localhost" && len(paths) == 0 {
				t.Errorf("%s does not use the address, so this proves nothing: %.300s", use.name, got)
			}
			if host != "localhost" && len(paths) > 0 {
				t.Errorf("%s reached an address inside: %v", use.name, paths)
			}
		}
	}
}
