package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"testing"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"go.orx.me/apps/butter/internal/repo/auth"
	configmemory "go.orx.me/apps/butter/internal/repo/config/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	skillmemory "go.orx.me/apps/butter/internal/repo/skill/memory"
	workspacememory "go.orx.me/apps/butter/internal/repo/workspace/memory"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	quotaAgents      = agentsv1.QuotaResource_QUOTA_RESOURCE_AGENTS
	quotaAutomations = agentsv1.QuotaResource_QUOTA_RESOURCE_AUTOMATIONS
	quotaSkills      = agentsv1.QuotaResource_QUOTA_RESOURCE_SKILLS
)

// wantExceeded checks that a limit refused the request, and that clients can tell.
func wantExceeded(t *testing.T, err error, want *agentsv1.QuotaExceeded) {
	t.Helper()
	wantCode(t, err, connect.CodeResourceExhausted)
	var cerr *connect.Error
	errors.As(err, &cerr)
	for _, detail := range cerr.Details() {
		if value, err := detail.Value(); err == nil && proto.Equal(value, want) {
			return
		}
	}
	t.Errorf("%v has no detail %v", err, want)
}

func atMost(resource agentsv1.QuotaResource, n int64) *agentsv1.QuotaLimit {
	return limitToProto(resource, quota.Limit{Max: n})
}

func unlimited(resource agentsv1.QuotaResource) *agentsv1.QuotaLimit {
	return limitToProto(resource, quota.Limit{Unlimited: true})
}

type quotaFixture struct {
	*QuotaServiceServer
	limits     *quotamemory.Store
	workspaces *workspacememory.Store
	agents     map[string]int64 // by workspace
}

func newQuotaFixture(t *testing.T, workspaces ...string) *quotaFixture {
	t.Helper()
	f := &quotaFixture{QuotaServiceServer: NewQuotaServiceServer(), limits: quotamemory.New(), workspaces: workspacememory.New(), agents: map[string]int64{}}
	f.workspaces.SetLimits(f.limits)
	for _, id := range workspaces {
		if _, err := f.workspaces.CreateWorkspace(t.Context(), &agentsv1.Workspace{Id: id, Name: "Name of " + id, Slug: "slug-" + id}); err != nil {
			t.Fatal(err)
		}
	}
	none := func(context.Context, string) (map[string]int64, error) { return nil, nil }
	f.SetRepos(f.limits, f.workspaces, map[agentsv1.QuotaResource]CountByWorkspace{
		quotaAgents: func(_ context.Context, id string) (map[string]int64, error) {
			out := maps.Clone(f.agents)
			maps.DeleteFunc(out, func(ws string, _ int64) bool { return id != "" && id != ws })
			return out, nil
		},
		quotaAutomations: none,
		quotaSkills:      none,
	})
	return f
}

func usageOf(t *testing.T, usage []*agentsv1.QuotaUsage, resource agentsv1.QuotaResource) *agentsv1.QuotaUsage {
	t.Helper()
	i := slices.IndexFunc(usage, func(u *agentsv1.QuotaUsage) bool { return u.GetLimit().GetResource() == resource })
	if i < 0 {
		t.Fatalf("%v has nothing about %s", usage, resource)
	}
	return usage[i]
}

func TestQuotaLimitsAndUsage(t *testing.T) {
	f := newQuotaFixture(t, "a", "b")
	f.agents = map[string]int64{"a": 7, "b": 2}
	admin := ctxAsUser("admin", "root")
	check := func(what string, got, want proto.Message) {
		t.Helper()
		if !proto.Equal(got, want) {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}

	// Nothing is limited until an admin says so, and that is said for everything.
	got, err := f.GetQuotaLimits(admin, connect.NewRequest(&agentsv1.GetQuotaLimitsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	check("the first limits", got.Msg, &agentsv1.GetQuotaLimitsResponse{Limits: []*agentsv1.QuotaLimit{
		unlimited(workspacesPerUser), unlimited(quotaAgents), unlimited(quotaAutomations), unlimited(quotaSkills),
	}})

	updated, err := f.UpdateQuotaLimits(admin, connect.NewRequest(&agentsv1.UpdateQuotaLimitsRequest{Limits: []*agentsv1.QuotaLimit{atMost(quotaAgents, 5), atMost(workspacesPerUser, 3)}}))
	if err != nil {
		t.Fatal(err)
	}
	check("the changed limits", updated.Msg, &agentsv1.UpdateQuotaLimitsResponse{Limits: []*agentsv1.QuotaLimit{
		atMost(workspacesPerUser, 3), atMost(quotaAgents, 5), unlimited(quotaAutomations), unlimited(quotaSkills),
	}})

	own, err := f.UpdateWorkspaceQuotaLimits(admin, connect.NewRequest(&agentsv1.UpdateWorkspaceQuotaLimitsRequest{
		WorkspaceId: "a", Limits: []*agentsv1.QuotaLimit{unlimited(quotaAgents), atMost(quotaSkills, 1)},
	}))
	if err != nil {
		t.Fatal(err)
	}
	const fromGlobal, fromWorkspace = agentsv1.QuotaLimitSource_QUOTA_LIMIT_SOURCE_GLOBAL, agentsv1.QuotaLimitSource_QUOTA_LIMIT_SOURCE_WORKSPACE
	usage := []*agentsv1.QuotaUsage{
		{Limit: unlimited(quotaAgents), Source: fromWorkspace, Used: 7},
		{Limit: unlimited(quotaAutomations), Source: fromGlobal},
		{Limit: atMost(quotaSkills, 1), Source: fromWorkspace},
	}
	check("the workspace with limits of its own", own.Msg.GetWorkspace(), &agentsv1.WorkspaceUsage{
		WorkspaceId: "a", WorkspaceName: "Name of a", WorkspaceSlug: "slug-a", Usage: usage,
	})
	seen, err := f.GetWorkspaceUsage(workspace.WithID(ctxAsUser("user", "u"), "a"), connect.NewRequest(&agentsv1.GetWorkspaceUsageRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	check("what a member sees", seen.Msg, &agentsv1.GetWorkspaceUsageResponse{Usage: usage})
	if seen, err = f.GetWorkspaceUsage(workspace.WithID(t.Context(), "b"), connect.NewRequest(&agentsv1.GetWorkspaceUsageRequest{})); err != nil {
		t.Fatal(err)
	}
	check("the other workspace", usageOf(t, seen.Msg.GetUsage(), quotaAgents), &agentsv1.QuotaUsage{Limit: atMost(quotaAgents, 5), Source: fromGlobal, Used: 2})

	// It can follow the global limit again, with more in use than that allows.
	own, err = f.UpdateWorkspaceQuotaLimits(admin, connect.NewRequest(&agentsv1.UpdateWorkspaceQuotaLimitsRequest{WorkspaceId: "a", FollowGlobal: []agentsv1.QuotaResource{quotaAgents}}))
	if err != nil {
		t.Fatal(err)
	}
	check("after following", usageOf(t, own.Msg.GetWorkspace().GetUsage(), quotaAgents), &agentsv1.QuotaUsage{Limit: atMost(quotaAgents, 5), Source: fromGlobal, Used: 7})
	check("what was not changed", usageOf(t, own.Msg.GetWorkspace().GetUsage(), quotaSkills), usage[2])
}

// One count that is out of reach does not take the others with it, and is not shown as 0.
func TestUsageThatIsNotKnown(t *testing.T) {
	f := newQuotaFixture(t, "a")
	f.SetRepos(f.limits, f.workspaces, map[agentsv1.QuotaResource]CountByWorkspace{
		quotaAgents: func(context.Context, string) (map[string]int64, error) { return map[string]int64{"a": 7}, nil },
		quotaSkills: func(context.Context, string) (map[string]int64, error) {
			return nil, fmt.Errorf("%w: down", quota.ErrUnknown)
		},
	})
	seen, err := f.GetWorkspaceUsage(workspace.WithID(t.Context(), "a"), connect.NewRequest(&agentsv1.GetWorkspaceUsageRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	all, err := f.ListWorkspaceUsage(ctxAsUser("admin", "root"), connect.NewRequest(&agentsv1.ListWorkspaceUsageRequest{}))
	if err != nil || len(all.Msg.GetWorkspaces()) != 1 {
		t.Fatalf("ListWorkspaceUsage = %v, %v", all, err)
	}
	for _, usage := range [][]*agentsv1.QuotaUsage{seen.Msg.GetUsage(), all.Msg.GetWorkspaces()[0].GetUsage()} {
		if agents := usageOf(t, usage, quotaAgents); agents.GetUsed() != 7 || agents.GetUsedUnknown() {
			t.Errorf("agents = %v", agents)
		}
		if skills := usageOf(t, usage, quotaSkills); !skills.GetUsedUnknown() {
			t.Errorf("skills = %v", skills)
		}
	}
}

// A script can cause any number of refusals, which are nothing to look into.
func TestRefusalsAreNotLoggedAsErrors(t *testing.T) {
	var out strings.Builder
	ctx := log.WithLogger(t.Context(), slog.New(slog.NewTextHandler(&out, nil)))
	logFailure(ctx, "refused", fmt.Errorf("run: %w", &quota.ExceededError{Resource: quotaAgents, Max: 1}))
	logFailure(ctx, "broken", errors.New("down"))
	if got := out.String(); !strings.Contains(got, "level=INFO msg=refused") || !strings.Contains(got, "level=ERROR msg=broken") {
		t.Errorf("logged %s", got)
	}
}

func TestQuotaLimitsAreChecked(t *testing.T) {
	f := newQuotaFixture(t, "a")
	admin := ctxAsUser("admin", "root")
	noLimit := &agentsv1.QuotaLimit{Resource: quotaAgents}
	notUnlimited := &agentsv1.QuotaLimit{Resource: quotaAgents, Limit: &agentsv1.QuotaLimit_Unlimited{}}
	for name, limits := range map[string][]*agentsv1.QuotaLimit{
		"none": nil, "negative": {atMost(quotaAgents, -1)}, "without a value": {noLimit}, "not unlimited": {notUnlimited},
		"for nothing": {atMost(0, 1)}, "for something unknown": {atMost(99, 1)}, "twice": {atMost(quotaAgents, 1), atMost(quotaAgents, 2)},
	} {
		if _, err := f.UpdateQuotaLimits(admin, connect.NewRequest(&agentsv1.UpdateQuotaLimitsRequest{Limits: limits})); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("global, %s: %v", name, err)
		}
		if _, err := f.UpdateWorkspaceQuotaLimits(admin, connect.NewRequest(&agentsv1.UpdateWorkspaceQuotaLimitsRequest{WorkspaceId: "a", Limits: limits})); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("of a workspace, %s: %v", name, err)
		}
		if len(limits) == 0 {
			continue
		}
		if _, err := f.ListWorkspaceUsage(admin, connect.NewRequest(&agentsv1.ListWorkspaceUsageRequest{ProposedLimits: limits})); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("proposed, %s: %v", name, err)
		}
	}
	for name, req := range map[string]*agentsv1.UpdateWorkspaceQuotaLimitsRequest{
		"a limit for users":             {WorkspaceId: "a", Limits: []*agentsv1.QuotaLimit{atMost(workspacesPerUser, 1)}},
		"to follow a limit for users":   {WorkspaceId: "a", FollowGlobal: []agentsv1.QuotaResource{workspacesPerUser}},
		"to follow nothing":             {WorkspaceId: "a", FollowGlobal: []agentsv1.QuotaResource{0}},
		"both":                          {WorkspaceId: "a", Limits: []*agentsv1.QuotaLimit{atMost(quotaAgents, 1)}, FollowGlobal: []agentsv1.QuotaResource{quotaAgents}},
		"no workspace, which is global": {Limits: []*agentsv1.QuotaLimit{atMost(quotaAgents, 1)}},
	} {
		if _, err := f.UpdateWorkspaceQuotaLimits(admin, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := f.UpdateWorkspaceQuotaLimits(admin, connect.NewRequest(&agentsv1.UpdateWorkspaceQuotaLimitsRequest{WorkspaceId: "nope", Limits: []*agentsv1.QuotaLimit{atMost(quotaAgents, 1)}}))
	wantCode(t, err, connect.CodeNotFound)
	if all, err := f.limits.List(t.Context()); err != nil || len(all) != 0 {
		t.Errorf("limits were set: %v, %v", all, err)
	}
}

func TestQuotaLimitsAreForAdmins(t *testing.T) {
	f := newQuotaFixture(t, "a")
	for name, ctx := range map[string]context.Context{"a user": ctxAsUser("user", "u"), "an API token": auth.WithAPIToken(workspace.WithID(t.Context(), "a"), "token"), "nobody": t.Context()} {
		_, get := f.GetQuotaLimits(ctx, connect.NewRequest(&agentsv1.GetQuotaLimitsRequest{}))
		_, update := f.UpdateQuotaLimits(ctx, connect.NewRequest(&agentsv1.UpdateQuotaLimitsRequest{Limits: []*agentsv1.QuotaLimit{atMost(quotaAgents, 1)}}))
		_, own := f.UpdateWorkspaceQuotaLimits(ctx, connect.NewRequest(&agentsv1.UpdateWorkspaceQuotaLimitsRequest{WorkspaceId: "a", Limits: []*agentsv1.QuotaLimit{atMost(quotaAgents, 1)}}))
		_, list := f.ListWorkspaceUsage(ctx, connect.NewRequest(&agentsv1.ListWorkspaceUsageRequest{}))
		for what, err := range map[string]error{"get": get, "update": update, "update those of a workspace": own, "list": list} {
			if connect.CodeOf(err) != connect.CodePermissionDenied {
				t.Errorf("%s can %s: %v", name, what, err)
			}
		}
	}
}

func TestListWorkspaceUsage(t *testing.T) {
	f := newQuotaFixture(t, "c", "a", "e", "b", "d")
	f.agents = map[string]int64{"a": 10, "b": 5, "c": 6, "d": 20, "e": 30}
	admin := ctxAsUser("admin", "root")
	for id, limits := range map[string]quota.Limits{"": {quotaAgents: {Max: 100}}, "d": {quotaAgents: {Unlimited: true}}} {
		if _, err := f.limits.Change(t.Context(), id, limits, nil); err != nil {
			t.Fatal(err)
		}
	}
	list := func(req *agentsv1.ListWorkspaceUsageRequest) (pages []string) {
		t.Helper()
		for {
			resp, err := f.ListWorkspaceUsage(admin, connect.NewRequest(req))
			if err != nil {
				t.Fatal(err)
			}
			page := ""
			for _, ws := range resp.Msg.GetWorkspaces() {
				u := usageOf(t, ws.GetUsage(), quotaAgents)
				page += fmt.Sprintf("%s %d/%d ", ws.GetWorkspaceId(), u.GetUsed(), u.GetLimit().GetMax())
			}
			pages = append(pages, strings.TrimSpace(page))
			if req.PageToken = resp.Msg.GetNextPageToken(); req.PageToken == "" {
				return pages
			}
		}
	}
	for name, tc := range map[string]struct {
		req  *agentsv1.ListWorkspaceUsageRequest
		want []string
	}{
		"all":      {&agentsv1.ListWorkspaceUsageRequest{}, []string{"a 10/100 b 5/100 c 6/100 d 20/0 e 30/100"}},
		"in pages": {&agentsv1.ListWorkspaceUsageRequest{PageSize: 2}, []string{"a 10/100 b 5/100", "c 6/100 d 20/0", "e 30/100"}},
		// b has exactly that many, and d a limit of its own.
		"over a proposed limit": {&agentsv1.ListWorkspaceUsageRequest{PageSize: 2, ProposedLimits: []*agentsv1.QuotaLimit{atMost(quotaAgents, 5)}}, []string{"a 10/5 c 6/5", "e 30/5"}},
		"per user":              {&agentsv1.ListWorkspaceUsageRequest{ProposedLimits: []*agentsv1.QuotaLimit{atMost(workspacesPerUser, 0)}}, []string{""}},
		"without a limit":       {&agentsv1.ListWorkspaceUsageRequest{ProposedLimits: []*agentsv1.QuotaLimit{unlimited(quotaAgents)}}, []string{""}},
	} {
		if got := list(tc.req); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	if all, err := f.limits.Get(t.Context(), ""); err != nil || all[quotaAgents].Max != 100 {
		t.Errorf("a proposed limit was set: %v, %v", all, err)
	}
	_, err := f.ListWorkspaceUsage(admin, connect.NewRequest(&agentsv1.ListWorkspaceUsageRequest{PageToken: "!"}))
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestQuotaChangesAreLogged(t *testing.T) {
	f := newQuotaFixture(t, "a")
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	defer slog.SetDefault(old)
	admin := ctxAsUser("admin", "u-admin")
	for range 2 { // the second time nothing changes
		if _, err := f.UpdateQuotaLimits(admin, connect.NewRequest(&agentsv1.UpdateQuotaLimitsRequest{Limits: []*agentsv1.QuotaLimit{atMost(quotaAgents, 5)}})); err != nil {
			t.Fatal(err)
		}
	}
	for _, req := range []*agentsv1.UpdateWorkspaceQuotaLimitsRequest{
		{WorkspaceId: "a", Limits: []*agentsv1.QuotaLimit{unlimited(quotaAgents)}},
		{WorkspaceId: "a", FollowGlobal: []agentsv1.QuotaResource{quotaAgents, quotaAgents}},
	} {
		if _, err := f.UpdateWorkspaceQuotaLimits(admin, connect.NewRequest(req)); err != nil {
			t.Fatal(err)
		}
	}
	lines := strings.Split(strings.TrimSpace(logged.String()), "\n")
	want := []string{
		`user_id=u-admin workspace_id="" resource=QUOTA_RESOURCE_AGENTS old="not set" new=5`,
		`user_id=u-admin workspace_id=a resource=QUOTA_RESOURCE_AGENTS old="not set" new=unlimited`,
		`user_id=u-admin workspace_id=a resource=QUOTA_RESOURCE_AGENTS old=unlimited new="not set"`,
	}
	if !slices.EqualFunc(lines, want, strings.HasSuffix) {
		t.Errorf("logged\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestWorkspacesPerUser(t *testing.T) {
	f := newQuotaFixture(t)
	if _, err := f.limits.Change(t.Context(), "", quota.Limits{workspacesPerUser: {Max: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	svc := NewWorkspaceServiceServer(f.workspaces)
	create := func(ctx context.Context, slug string) error {
		_, err := svc.CreateWorkspace(ctx, connect.NewRequest(&agentsv1.CreateWorkspaceRequest{Workspace: &agentsv1.Workspace{Name: slug, Slug: slug}}))
		return err
	}
	mine := func(ctx context.Context, want *agentsv1.QuotaUsage) {
		t.Helper()
		resp, err := f.GetMyUsage(ctx, connect.NewRequest(&agentsv1.GetMyUsageRequest{}))
		want.Source = agentsv1.QuotaLimitSource_QUOTA_LIMIT_SOURCE_GLOBAL
		if err != nil || len(resp.Msg.GetUsage()) != 1 || !proto.Equal(resp.Msg.GetUsage()[0], want) {
			t.Errorf("GetMyUsage = %v, %v, want %v", resp, err, want)
		}
	}
	user, admin := ctxAsUser("user", "ann"), ctxAsUser("admin", "root")
	mine(user, &agentsv1.QuotaUsage{Limit: atMost(workspacesPerUser, 1)})
	if err := create(user, "first"); err != nil {
		t.Fatal(err)
	}
	wantExceeded(t, create(user, "second"), &agentsv1.QuotaExceeded{Resource: workspacesPerUser, Used: 1, Max: 1})
	mine(user, &agentsv1.QuotaUsage{Limit: atMost(workspacesPerUser, 1), Used: 1})

	// Whom she makes an owner does not matter while she does the rest alone.
	all, err := f.workspaces.ListMembershipsForUser(t.Context(), "ann")
	if err != nil {
		t.Fatal(err)
	}
	first := all[0].GetWorkspaceId()
	change := func(ctx context.Context, id, role string) {
		t.Helper()
		if _, err := svc.UpdateWorkspaceMember(ctx, connect.NewRequest(&agentsv1.UpdateWorkspaceMemberRequest{WorkspaceId: first, UserId: id, Role: role})); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.AddWorkspaceMember(user, connect.NewRequest(&agentsv1.AddWorkspaceMemberRequest{WorkspaceId: first, UserId: "bob", Role: "owner"})); err != nil {
		t.Fatal(err)
	}
	change(user, "ann", "admin")
	wantCode(t, create(user, "third"), connect.CodeResourceExhausted)
	change(ctxAsUser("user", "bob"), "ann", "member")
	if err := create(user, "fourth"); err != nil {
		t.Errorf("after bob took the first over: %v", err)
	}

	// Global admins are not limited, with an account or with the root token.
	for ctx, slug := range map[context.Context]string{admin: "of an admin", auth.WithAdmin(t.Context()): "of the root token"} {
		for i := range 2 {
			if err := create(ctx, fmt.Sprint(slug, i)); err != nil {
				t.Errorf("%s: %v", slug, err)
			}
		}
	}
	mine(admin, &agentsv1.QuotaUsage{Limit: unlimited(workspacesPerUser), Used: 2})

	// An API token has no user that the workspace could count for.
	token := auth.WithAPIToken(workspace.WithID(t.Context(), "first"), "token")
	wantCode(t, create(token, "of a token"), connect.CodePermissionDenied)
	_, err = f.GetMyUsage(token, connect.NewRequest(&agentsv1.GetMyUsageRequest{}))
	wantCode(t, err, connect.CodePermissionDenied)
}

func TestCreatingOneTooMany(t *testing.T) {
	limits := quotamemory.New()
	if _, err := limits.Change(t.Context(), "", quota.Limits{quotaAgents: {Max: 1}, quotaAutomations: {Max: 1}, quotaSkills: {Max: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	ctx := workspace.WithID(t.Context(), "ws")
	agents := configmemory.New()
	agents.SetLimits(limits)
	skills := skillmemory.New()
	skills.SetLimits(limits)
	automations, definitions, _, _, _ := newAutomationTestService()
	definitions.SetLimits(limits)
	for resource, create := range map[agentsv1.QuotaResource]func(name string) error{
		quotaAgents: func(name string) error {
			_, err := NewAgentServiceServer(agents).CreateAgent(ctx, connect.NewRequest(&agentsv1.CreateAgentRequest{Agent: &agentsv1.Agent{Name: name, AgentId: name}}))
			return err
		},
		quotaAutomations: func(name string) error {
			_, err := automations.CreateAutomation(ctx, connect.NewRequest(&agentsv1.CreateAutomationRequest{Automation: &agentsv1.Automation{
				Name:    name,
				Trigger: &agentsv1.AutomationTrigger{Type: agentsv1.AutomationTriggerType_AUTOMATION_TRIGGER_TYPE_MANUAL},
				Steps: []*agentsv1.AutomationStep{{
					Name: "call", Type: agentsv1.AutomationStepType_AUTOMATION_STEP_TYPE_CALL_WEBHOOK,
					CallWebhook: &agentsv1.AutomationCallWebhookStep{Url: "https://example.test"},
				}},
			}}))
			return err
		},
		quotaSkills: func(name string) error {
			_, err := NewSkillServiceServer(skills).CreateSkill(ctx, connect.NewRequest(&agentsv1.CreateSkillRequest{
				Name: name, SkillMd: "---\nname: " + name + "\ndescription: d\n---\n",
			}))
			return err
		},
	} {
		t.Run(resource.String(), func(t *testing.T) {
			if err := create("first"); err != nil {
				t.Fatal(err)
			}
			wantExceeded(t, create("second"), &agentsv1.QuotaExceeded{Resource: resource, Used: 1, Max: 1})
			wantCode(t, create("first"), connect.CodeAlreadyExists)
		})
	}
}
