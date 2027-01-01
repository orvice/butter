package application

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/auth"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	"go.orx.me/apps/butter/internal/repo/mcpgateway/memory"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// newMCPGatewayTestService seeds ws-self with an owner, an admin and a member,
// and with the MCP servers notion and github; ws-other has the server linear.
func newMCPGatewayTestService(t *testing.T) (*MCPGatewayServiceServer, *memory.Store, *configmemory.Store) {
	t.Helper()
	wsRepo := workspacememory.New()
	for _, id := range []string{"ws-self", "ws-other"} {
		if _, err := wsRepo.CreateWorkspace(t.Context(), &agentsv1.Workspace{Id: id, Name: id, Slug: id}); err != nil {
			t.Fatalf("seed workspace: %v", err)
		}
	}
	for _, m := range []struct{ ws, user, role string }{
		{"ws-self", "owner-1", "owner"}, {"ws-self", "admin-1", "admin"}, {"ws-self", "member-1", "member"}, {"ws-other", "owner-2", "owner"},
	} {
		if _, err := wsRepo.AddMember(t.Context(), &agentsv1.WorkspaceMember{WorkspaceId: m.ws, UserId: m.user, Role: m.role}); err != nil {
			t.Fatalf("seed member: %v", err)
		}
	}
	servers := configmemory.New()
	for _, s := range []struct{ ws, id string }{{"ws-self", "notion"}, {"ws-self", "github"}, {"ws-other", "linear"}} {
		if _, err := servers.CreateMCPServer(t.Context(), s.ws, &agentsv1.MCPServer{Id: s.id, Name: s.id}); err != nil {
			t.Fatalf("seed mcp server: %v", err)
		}
	}
	store := memory.New()
	svc := NewMCPGatewayServiceServer()
	svc.SetRepo(store, store)
	svc.SetWorkspaceRepo(wsRepo)
	svc.SetMCPServers(servers)
	return svc, store, servers
}

func allTools(serverID string) *agentsv1.MCPGatewayGrant {
	return &agentsv1.MCPGatewayGrant{ServerId: serverID, AllTools: true}
}

func createGatewayKey(t *testing.T, svc *MCPGatewayServiceServer, ctx context.Context, grants ...*agentsv1.MCPGatewayGrant) *agentsv1.CreateMCPGatewayKeyResponse {
	t.Helper()
	res, err := svc.CreateMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.CreateMCPGatewayKeyRequest{Name: "laptop", Grants: grants}))
	if err != nil {
		t.Fatalf("CreateMCPGatewayKey: %v", err)
	}
	return res.Msg
}

func TestMCPGateway_WhoMayDoWhat(t *testing.T) {
	denied, unauth, notFound := connect.CodePermissionDenied, connect.CodeUnauthenticated, connect.CodeNotFound
	cases := []struct {
		name      string
		ctx       context.Context
		want      connect.Code // of everything but listing keys
		createdBy string
	}{
		{"owner", testPersonContext("ws-self", "owner-1"), okCode(), "owner-1"},
		{"admin", testPersonContext("ws-self", "admin-1"), okCode(), "admin-1"},
		{"global admin", testGlobalAdminContextIn("ws-self"), okCode(), "root"},
		{"root token", auth.WithAdmin(workspace.WithID(context.Background(), "ws-self")), okCode(), ""},
		{"member", testPersonContext("ws-self", "member-1"), denied, ""},
		{"API token", testAPITokenContext("ws-self"), unauth, ""},
		{"MCP automation token", auth.WithMCPAutomationEditor(testAPITokenContext("ws-self")), unauth, ""},
		{"owner of another workspace", testPersonContext("ws-self", "owner-2"), notFound, ""},
	}
	for _, tc := range cases {
		svc, store, _ := newMCPGatewayTestService(t)
		if err := store.CreateKey(t.Context(), &agentsv1.MCPGatewayKey{Id: "k", WorkspaceId: "ws-self"}, "hash"); err != nil {
			t.Fatal(err)
		}
		created, create := svc.CreateMCPGatewayKey(tc.ctx, connect.NewRequest(&agentsv1.CreateMCPGatewayKeyRequest{Name: "new"}))
		_, update := svc.UpdateMCPGatewayKey(tc.ctx, connect.NewRequest(&agentsv1.UpdateMCPGatewayKeyRequest{Id: "k", Grants: []*agentsv1.MCPGatewayGrant{allTools("notion")}}))
		_, revoke := svc.RevokeMCPGatewayKey(tc.ctx, connect.NewRequest(&agentsv1.RevokeMCPGatewayKeyRequest{Id: "k"}))
		_, calls := svc.ListMCPGatewayCalls(tc.ctx, connect.NewRequest(&agentsv1.ListMCPGatewayCallsRequest{}))
		for name, err := range map[string]error{"create": create, "update": update, "revoke": revoke, "list calls": calls} {
			if allowed := tc.want == okCode(); allowed != (err == nil) || (!allowed && codeOf(err) != tc.want) {
				t.Errorf("%s, %s: err = %v, want %v", tc.name, name, err, tc.want)
			}
		}
		if create == nil && created.Msg.GetKey().GetCreatedBy() != tc.createdBy {
			t.Errorf("%s: created_by = %q, want %q", tc.name, created.Msg.GetKey().GetCreatedBy(), tc.createdBy)
		}

		// The middleware lets only members name the workspace, so listing keys
		// asks for nothing more.
		keys, err := svc.ListMCPGatewayKeys(tc.ctx, connect.NewRequest(&agentsv1.ListMCPGatewayKeysRequest{}))
		if err != nil {
			t.Errorf("%s, list keys: %v", tc.name, err)
			continue
		}
		allowed := tc.want == okCode()
		for _, key := range keys.Msg.GetKeys() {
			if key.GetId() == "k" && (key.GetRevoked() != allowed || (len(key.GetGrants()) == 1) != allowed) {
				t.Errorf("%s: the key became %v, want changed = %v", tc.name, key, allowed)
			}
		}
		if want := map[bool]int{true: 2, false: 1}[allowed]; len(keys.Msg.GetKeys()) != want {
			t.Errorf("%s: %d keys, want %d", tc.name, len(keys.Msg.GetKeys()), want)
		}
	}
}

func TestMCPGateway_NeedsItsRepositoriesAndAWorkspace(t *testing.T) {
	precondition := connect.CodeFailedPrecondition
	check := func(name string, svc *MCPGatewayServiceServer, ctx context.Context) {
		t.Helper()
		_, list := svc.ListMCPGatewayKeys(ctx, connect.NewRequest(&agentsv1.ListMCPGatewayKeysRequest{}))
		_, create := svc.CreateMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.CreateMCPGatewayKeyRequest{Name: "new"}))
		_, update := svc.UpdateMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.UpdateMCPGatewayKeyRequest{Id: "k"}))
		_, revoke := svc.RevokeMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.RevokeMCPGatewayKeyRequest{Id: "k"}))
		_, calls := svc.ListMCPGatewayCalls(ctx, connect.NewRequest(&agentsv1.ListMCPGatewayCallsRequest{}))
		for rpc, err := range map[string]error{"list": list, "create": create, "update": update, "revoke": revoke, "list calls": calls} {
			if codeOf(err) != precondition {
				t.Errorf("%s, %s: err = %v, want FailedPrecondition", name, rpc, err)
			}
		}
	}
	check("before SetRepo", NewMCPGatewayServiceServer(), testGlobalAdminContextIn("ws-self"))
	svc, store, _ := newMCPGatewayTestService(t)
	check("without a workspace", svc, testPersonContext("", "owner-1"))

	svc = NewMCPGatewayServiceServer()
	svc.SetRepo(store, store)
	_, err := svc.CreateMCPGatewayKey(testGlobalAdminContextIn("ws-self"), connect.NewRequest(&agentsv1.CreateMCPGatewayKeyRequest{
		Name: "new", Grants: []*agentsv1.MCPGatewayGrant{allTools("notion")},
	}))
	if codeOf(err) != precondition {
		t.Errorf("a grant before SetMCPServers: err = %v, want FailedPrecondition", err)
	}
}

func TestMCPGateway_TheSecretIsReturnedOnce(t *testing.T) {
	svc, store, _ := newMCPGatewayTestService(t)
	ctx := testPersonContext("ws-self", "owner-1")
	expires := timestamppb.New(time.Now().Add(time.Hour).UTC().Truncate(time.Millisecond))
	grants := []*agentsv1.MCPGatewayGrant{allTools("notion"), {ServerId: "github", Tools: []string{"search"}}}
	res, err := svc.CreateMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.CreateMCPGatewayKeyRequest{Name: " laptop ", Grants: grants, ExpiresAt: expires}))
	if err != nil {
		t.Fatal(err)
	}
	secret, key := res.Msg.GetSecret(), res.Msg.GetKey()
	if !regexp.MustCompile(`^mgw_[0-9a-f]{48}$`).MatchString(secret) {
		t.Errorf("secret = %q", secret)
	}
	if other := createGatewayKey(t, svc, ctx); other.GetSecret() == secret {
		t.Error("two keys have the same secret")
	}
	if want := (&agentsv1.MCPGatewayKey{
		Id: key.GetId(), WorkspaceId: "ws-self", Name: "laptop", Prefix: secret[:12], Grants: grants, CreatedBy: "owner-1",
		CreatedAt: key.GetCreatedAt(), ExpiresAt: expires,
	}); key.GetId() == "" || time.Since(key.GetCreatedAt().AsTime()).Abs() > time.Minute || !proto.Equal(key, want) {
		t.Errorf("key = %v, want %v", key, want)
	}

	// The gateway finds the key by the hash, and no other answer holds either.
	hash := HashAPITokenSecret(secret)
	if stored, err := store.LookupKey(ctx, hash, time.Now()); err != nil || !proto.Equal(stored, key) {
		t.Errorf("LookupKey = %v, %v, want %v", stored, err, key)
	}
	listed, err := svc.ListMCPGatewayKeys(ctx, connect.NewRequest(&agentsv1.ListMCPGatewayKeysRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := svc.UpdateMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.UpdateMCPGatewayKeyRequest{Id: key.GetId()}))
	if err != nil {
		t.Fatal(err)
	}
	revoked, err := svc.RevokeMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.RevokeMCPGatewayKeyRequest{Id: key.GetId()}))
	if err != nil {
		t.Fatal(err)
	}
	for name, m := range map[string]proto.Message{"list": listed.Msg, "update": updated.Msg, "revoke": revoked.Msg, "the created key": key} {
		body, err := protojson.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(body), secret) || strings.Contains(string(body), hash) {
			t.Errorf("%s holds the secret or its hash: %s", name, body)
		}
	}
}

func TestCreateMCPGatewayKey_Validation(t *testing.T) {
	svc, _, _ := newMCPGatewayTestService(t)
	ctx := testPersonContext("ws-self", "owner-1")
	tools := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("tool-%d", i)
		}
		return out
	}
	named := func(name string) *agentsv1.CreateMCPGatewayKeyRequest {
		return &agentsv1.CreateMCPGatewayKeyRequest{Name: name}
	}
	expiring := func(at *timestamppb.Timestamp) *agentsv1.CreateMCPGatewayKeyRequest {
		return &agentsv1.CreateMCPGatewayKeyRequest{Name: "ci", ExpiresAt: at}
	}
	granting := func(grants ...*agentsv1.MCPGatewayGrant) *agentsv1.CreateMCPGatewayKeyRequest {
		return &agentsv1.CreateMCPGatewayKeyRequest{Name: "ci", Grants: grants}
	}
	github := func(tools ...string) *agentsv1.CreateMCPGatewayKeyRequest {
		return granting(&agentsv1.MCPGatewayGrant{ServerId: "github", Tools: tools})
	}
	many := make([]*agentsv1.MCPGatewayGrant, 101)
	for i := range many {
		many[i] = allTools(fmt.Sprintf("s-%d", i))
	}
	for name, c := range map[string]struct {
		req   *agentsv1.CreateMCPGatewayKeyRequest
		valid bool
	}{
		"no name":                {named(""), false},
		"a blank name":           {named(" \t"), false},
		"100 characters":         {named(strings.Repeat("工", 100)), true},
		"101 characters":         {named(strings.Repeat("工", 101)), false},
		"trimmed to 100":         {named(" " + strings.Repeat("x", 100) + " "), true},
		"a NUL in the name":      {named("a\x00b"), false},
		"expired already":        {expiring(timestamppb.New(time.Now().Add(-time.Second))), false},
		"expires at the epoch":   {expiring(&timestamppb.Timestamp{}), false},
		"expires at no time":     {expiring(&timestamppb.Timestamp{Seconds: 1 << 60}), false},
		"expires later":          {expiring(timestamppb.New(time.Now().Add(time.Hour))), true},
		"no grants":              {granting(), true},
		"a grant of nothing":     {github(), true},
		"500 tools":              {github(tools(500)...), true},
		"501 tools":              {github(tools(501)...), false},
		"an empty tool":          {github("a", ""), false},
		"a repeated tool":        {github("a", "b", "a"), false},
		"names differ in case":   {github("a", "A"), true},
		"a control character":    {github("a\nb"), false},
		"101 grants":             {granting(many...), false},
		"no server":              {granting(allTools("")), false},
		"a NUL in the server":    {granting(allTools("notion\x00")), false},
		"a server twice":         {granting(allTools("notion"), allTools("github"), allTools("notion")), false},
		"all tools and some":     {granting(&agentsv1.MCPGatewayGrant{ServerId: "github", AllTools: true, Tools: []string{"a"}}), false},
		"an unknown server":      {granting(allTools("notion"), allTools("nope")), false},
		"another workspace's":    {granting(allTools("linear")), false},
		"a grant that is absent": {granting(nil), false},
	} {
		res, err := svc.CreateMCPGatewayKey(ctx, connect.NewRequest(c.req))
		if c.valid && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if !c.valid && codeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v, %v, want InvalidArgument", name, res, err)
		}
	}
}

func TestUpdateMCPGatewayKey(t *testing.T) {
	svc, store, servers := newMCPGatewayTestService(t)
	ctx := testPersonContext("ws-self", "owner-1")
	key := createGatewayKey(t, svc, ctx, allTools("notion"), allTools("github")).GetKey()
	update := func(ctx context.Context, id string, grants ...*agentsv1.MCPGatewayGrant) (*agentsv1.MCPGatewayKey, error) {
		res, err := svc.UpdateMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.UpdateMCPGatewayKeyRequest{Id: id, Grants: grants}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetKey(), nil
	}

	// The key still names a server that is gone. It can be edited by leaving the
	// server out, not by granting it again.
	if err := servers.DeleteMCPServer(ctx, "ws-self", "github"); err != nil {
		t.Fatal(err)
	}
	if _, err := update(ctx, key.GetId(), allTools("notion"), allTools("github")); codeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("granting a server that is gone: err = %v, want InvalidArgument", err)
	}
	narrow := &agentsv1.MCPGatewayGrant{ServerId: "notion", Tools: []string{"search"}}
	key.Grants = []*agentsv1.MCPGatewayGrant{narrow}
	if got, err := update(ctx, key.GetId(), narrow); err != nil || !proto.Equal(got, key) {
		t.Errorf("leaving it out = %v, %v, want %v", got, err, key)
	}

	if _, err := update(ctx, ""); codeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("without an id: err = %v, want InvalidArgument", err)
	}
	if _, err := update(ctx, "nope"); codeOf(err) != connect.CodeNotFound {
		t.Errorf("a missing key: err = %v, want NotFound", err)
	}
	other := testPersonContext("ws-other", "owner-2")
	if _, err := update(other, key.GetId(), allTools("linear")); codeOf(err) != connect.CodeNotFound {
		t.Errorf("another workspace's key: err = %v, want NotFound", err)
	}
	if _, err := svc.RevokeMCPGatewayKey(other, connect.NewRequest(&agentsv1.RevokeMCPGatewayKeyRequest{Id: key.GetId()})); codeOf(err) != connect.CodeNotFound {
		t.Errorf("revoking another workspace's key: err = %v, want NotFound", err)
	}
	if keys, err := store.ListKeys(ctx, "ws-self"); err != nil || len(keys) != 1 || !proto.Equal(keys[0], key) {
		t.Errorf("keys = %v, %v, want %v", keys, err, key)
	}

	for range 2 {
		if res, err := svc.RevokeMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.RevokeMCPGatewayKeyRequest{Id: key.GetId()})); err != nil || !res.Msg.GetKey().GetRevoked() {
			t.Errorf("RevokeMCPGatewayKey = %v, %v", res, err)
		}
	}
	if _, err := update(ctx, key.GetId()); codeOf(err) != connect.CodeNotFound {
		t.Errorf("updating a revoked key: err = %v, want NotFound", err)
	}
	if _, err := svc.RevokeMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.RevokeMCPGatewayKeyRequest{})); codeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("revoking without an id: err = %v, want InvalidArgument", err)
	}
}

// vanishingServers deletes a server as soon as it was seen once, as a deletion
// does that comes between the check of a key and its write.
type vanishingServers struct {
	*configmemory.Store
	id string
}

func (v vanishingServers) GetMCPServer(ctx context.Context, workspaceID, id string) (*agentsv1.MCPServer, error) {
	server, err := v.Store.GetMCPServer(ctx, workspaceID, id)
	if err == nil && id == v.id {
		err = v.DeleteMCPServer(ctx, workspaceID, id)
	}
	return server, err
}

func TestMCPGateway_AServerDeletedMeanwhileIsNotGranted(t *testing.T) {
	ctx := testPersonContext("ws-self", "owner-1")
	grants := []*agentsv1.MCPGatewayGrant{allTools("notion"), allTools("github")}
	for name, save := range map[string]func(*MCPGatewayServiceServer, string) (*agentsv1.MCPGatewayKey, error){
		"create": func(svc *MCPGatewayServiceServer, _ string) (*agentsv1.MCPGatewayKey, error) {
			res, err := svc.CreateMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.CreateMCPGatewayKeyRequest{Name: "ci", Grants: grants}))
			if err != nil {
				return nil, err
			}
			return res.Msg.GetKey(), nil
		},
		"update": func(svc *MCPGatewayServiceServer, id string) (*agentsv1.MCPGatewayKey, error) {
			res, err := svc.UpdateMCPGatewayKey(ctx, connect.NewRequest(&agentsv1.UpdateMCPGatewayKeyRequest{Id: id, Grants: grants}))
			if err != nil {
				return nil, err
			}
			return res.Msg.GetKey(), nil
		},
	} {
		svc, store, servers := newMCPGatewayTestService(t)
		existing := createGatewayKey(t, svc, ctx).GetKey()
		svc.SetMCPServers(vanishingServers{servers, "github"})
		key, err := save(svc, existing.GetId())
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		stored, err := store.ListKeys(ctx, "ws-self")
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range stored {
			if k.GetId() == key.GetId() && !proto.Equal(k, key) {
				t.Errorf("%s: answered %v, stored %v", name, key, k)
			}
		}
		if len(key.GetGrants()) != 1 || key.GetGrants()[0].GetServerId() != "notion" {
			t.Errorf("%s: grants = %v, want only notion", name, key.GetGrants())
		}
	}
}

func TestListMCPGatewayCalls(t *testing.T) {
	svc, store, _ := newMCPGatewayTestService(t)
	ctx := testPersonContext("ws-self", "owner-1")
	now := time.Now().UTC().Truncate(time.Millisecond)
	const n = 230
	for i := range n {
		call := &agentsv1.MCPGatewayCall{
			Id: fmt.Sprintf("%03d", i), WorkspaceId: "ws-self", KeyId: "k", ServerId: "notion", Tool: "search", Method: "tools/call",
			Result:    agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_SUCCESS,
			StartedAt: timestamppb.New(now.Add(-time.Duration(i) * time.Second)), ExpiresAt: timestamppb.New(now.Add(time.Hour)),
		}
		if i == 7 {
			call.KeyId, call.ServerId, call.Tool = "k7", "github", "seven"
			call.Result = agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_DENIED
		}
		if err := store.RecordCall(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	for _, call := range []*agentsv1.MCPGatewayCall{
		{Id: "expired", WorkspaceId: "ws-self", ExpiresAt: timestamppb.New(now.Add(-time.Second))},
		{Id: "other", WorkspaceId: "ws-other", ExpiresAt: timestamppb.New(now.Add(time.Hour))},
	} {
		if err := store.RecordCall(ctx, call); err != nil {
			t.Fatal(err)
		}
	}
	list := func(req *agentsv1.ListMCPGatewayCallsRequest) *agentsv1.ListMCPGatewayCallsResponse {
		t.Helper()
		res, err := svc.ListMCPGatewayCalls(ctx, connect.NewRequest(req))
		if err != nil {
			t.Fatalf("ListMCPGatewayCalls(%v): %v", req, err)
		}
		return res.Msg
	}

	for size, want := range map[int32]int{0: 50, -1: 50, 1: 1, 200: 200, 201: 200, 1 << 30: 200} {
		if got := len(list(&agentsv1.ListMCPGatewayCallsRequest{PageSize: size}).GetCalls()); got != want {
			t.Errorf("page_size %d: %d calls, want %d", size, got, want)
		}
	}
	var got, want []string
	for i := range n {
		want = append(want, fmt.Sprintf("%03d", i))
	}
	for token, pages := "", 0; ; pages++ {
		page := list(&agentsv1.ListMCPGatewayCallsRequest{PageSize: 100, PageToken: token})
		for _, call := range page.GetCalls() {
			got = append(got, call.GetId())
		}
		if token = page.GetNextPageToken(); token == "" || pages > 3 {
			break
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the pages hold %v", got)
	}

	at := func(i int) *timestamppb.Timestamp { return timestamppb.New(now.Add(-time.Duration(i) * time.Second)) }
	for name, req := range map[string]*agentsv1.ListMCPGatewayCallsRequest{
		"key":    {KeyId: "k7"},
		"server": {ServerId: "github"},
		"tool":   {Tool: "seven"},
		"result": {Result: agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_DENIED},
		"time":   {From: at(7), To: at(6)},
	} {
		if calls := list(req).GetCalls(); len(calls) != 1 || calls[0].GetId() != "007" {
			t.Errorf("by %s: %v, want call 007", name, calls)
		}
	}

	invalid := &timestamppb.Timestamp{Nanos: -1}
	for name, req := range map[string]*agentsv1.ListMCPGatewayCallsRequest{
		"page token": {PageToken: "20"}, "from": {From: invalid}, "to": {To: invalid},
	} {
		if _, err := svc.ListMCPGatewayCalls(ctx, connect.NewRequest(req)); codeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("an invalid %s: err = %v, want InvalidArgument", name, err)
		}
	}
}
