package application

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/repo/agentfile"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/quota"
	skillrepo "go.orx.me/apps/butter/internal/repo/skill"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/runtime/sessionstore"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
)

const workspacesPerUser = agentsv1.QuotaResource_QUOTA_RESOURCE_WORKSPACES_PER_USER

// quotaExceeded returns the error for a request that a limit refused, with what
// clients need to say so in their own words, or nil if err is something else.
func quotaExceeded(err error) *connect.Error {
	var exceeded *quota.ExceededError
	if !errors.As(err, &exceeded) {
		return nil
	}
	cerr := connect.NewError(connect.CodeResourceExhausted, errors.New(exceeded.Error()))
	if detail, err := connect.NewErrorDetail(&agentsv1.QuotaExceeded{Resource: exceeded.Resource, Used: exceeded.Used, Max: exceeded.Max, Requested: exceeded.Requested}); err == nil {
		cerr.AddDetail(detail)
	}
	return cerr
}

// CountByWorkspace counts something in every workspace, or in one if workspaceID
// is not empty. The error quota.ErrUnknown leaves out only this usage.
type CountByWorkspace func(ctx context.Context, workspaceID string) (map[string]int64, error)

// QuotaServiceServer implements QuotaService, for users, and QuotaAdminService,
// for global admins (ADR-0024). It sets and shows the limits; the stores that
// create what is limited keep to them.
type QuotaServiceServer struct {
	limits     quota.Repository
	workspaces workspacerepo.Repository
	counts     map[agentsv1.QuotaResource]CountByWorkspace

	files    agentfile.Repository
	skills   skillrepo.Repository
	images   SessionImages
	sessions *SessionServiceServer
}

// SessionImages knows what the images of sessions take: a sessionstore.Store.
type SessionImages interface {
	ImageStorage(ctx context.Context, workspaceID string, reach sessionstore.Reach, limit int) (total int64, most []*agentsv1.SessionStorage, err error)
}

var (
	_ agentsv1connect.QuotaServiceHandler      = (*QuotaServiceServer)(nil)
	_ agentsv1connect.QuotaAdminServiceHandler = (*QuotaServiceServer)(nil)
)

func NewQuotaServiceServer() *QuotaServiceServer { return &QuotaServiceServer{} }

// SetRepos wires the stores. counts has everything that is limited per workspace.
func (s *QuotaServiceServer) SetRepos(limits quota.Repository, workspaces workspacerepo.Repository, counts map[agentsv1.QuotaResource]CountByWorkspace) {
	s.limits, s.workspaces, s.counts = limits, workspaces, counts
}

// SetStorage wires what GetWorkspaceStorage breaks down. sessions decides which
// sessions a caller gets to see.
func (s *QuotaServiceServer) SetStorage(files agentfile.Repository, skills skillrepo.Repository, images SessionImages, sessions *SessionServiceServer) {
	s.files, s.skills, s.images, s.sessions = files, skills, images, sessions
}

func (s *QuotaServiceServer) ready() error {
	if s.limits == nil || s.workspaces == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("quotas are not available yet"))
	}
	return nil
}

// perWorkspace lists what is limited per workspace, in the order of the enum.
func (s *QuotaServiceServer) perWorkspace() []agentsv1.QuotaResource {
	var out []agentsv1.QuotaResource
	for resource := range s.counts {
		out = append(out, resource)
	}
	slices.Sort(out)
	return out
}

func limitToProto(resource agentsv1.QuotaResource, limit quota.Limit) *agentsv1.QuotaLimit {
	if limit.Unlimited {
		return &agentsv1.QuotaLimit{Resource: resource, Limit: &agentsv1.QuotaLimit_Unlimited{Unlimited: true}}
	}
	return &agentsv1.QuotaLimit{Resource: resource, Limit: &agentsv1.QuotaLimit_Max{Max: limit.Max}}
}

// limitsFromProto reads limits that a client sent. valid lists what may be
// limited there.
func limitsFromProto(field string, in []*agentsv1.QuotaLimit, valid []agentsv1.QuotaResource) (quota.Limits, error) {
	out := quota.Limits{}
	for _, l := range in {
		resource := l.GetResource()
		if err := checkResource(field, resource, valid); err != nil {
			return nil, err
		}
		if _, ok := out[resource]; ok {
			return nil, connectx.InvalidArgument(field, "has "+resource.String()+" twice")
		}
		switch limit := l.GetLimit().(type) {
		case *agentsv1.QuotaLimit_Max:
			if limit.Max < 0 {
				return nil, connectx.InvalidArgument(field, "max must be 0 or more")
			}
			out[resource] = quota.Limit{Max: limit.Max}
		case *agentsv1.QuotaLimit_Unlimited:
			if !limit.Unlimited {
				return nil, connectx.InvalidArgument(field, "unlimited must be true; set max for a limit")
			}
			out[resource] = quota.Limit{Unlimited: true}
		default:
			return nil, connectx.InvalidArgument(field, "needs max or unlimited for "+resource.String())
		}
	}
	return out, nil
}

func checkResource(field string, resource agentsv1.QuotaResource, valid []agentsv1.QuotaResource) error {
	switch {
	case slices.Contains(valid, resource):
		return nil
	case resource == workspacesPerUser:
		return connectx.InvalidArgument(field, "workspaces per user have only a global limit")
	default:
		return connectx.InvalidArgument(field, fmt.Sprintf("has an unknown resource %d", resource))
	}
}

// usage puts together what a workspace uses. used is by resource and workspace.
func (s *QuotaServiceServer) usage(workspaceID string, global, own quota.Limits, used map[agentsv1.QuotaResource]map[string]int64) []*agentsv1.QuotaUsage {
	var out []*agentsv1.QuotaUsage
	for _, resource := range s.perWorkspace() {
		source := agentsv1.QuotaLimitSource_QUOTA_LIMIT_SOURCE_WORKSPACE
		limit, ok := own[resource]
		if !ok {
			source, limit = agentsv1.QuotaLimitSource_QUOTA_LIMIT_SOURCE_GLOBAL, orUnlimited(global, resource)
		}
		counted, known := used[resource]
		out = append(out, &agentsv1.QuotaUsage{Limit: limitToProto(resource, limit), Source: source, Used: counted[workspaceID], UsedUnknown: !known})
	}
	return out
}

func orUnlimited(limits quota.Limits, resource agentsv1.QuotaResource) quota.Limit {
	if limit, ok := limits[resource]; ok {
		return limit
	}
	return quota.Limit{Unlimited: true}
}

// used counts everything that is limited per workspace. What cannot be counted at
// the moment is missing.
func (s *QuotaServiceServer) used(ctx context.Context, workspaceID string) (map[agentsv1.QuotaResource]map[string]int64, error) {
	out := map[agentsv1.QuotaResource]map[string]int64{}
	for resource, count := range s.counts {
		n, err := count(ctx, workspaceID)
		if errors.Is(err, quota.ErrUnknown) {
			log.FromContext(ctx).Warn("a usage is not known at the moment", "resource", resource.String(), "err", err)
			continue
		}
		if err != nil {
			return nil, connectx.InternalWith(err)
		}
		out[resource] = n
	}
	return out, nil
}

func (s *QuotaServiceServer) workspaceUsage(ctx context.Context, workspaceID string) ([]*agentsv1.QuotaUsage, error) {
	global, err := s.limits.Get(ctx, "")
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	own, err := s.limits.Get(ctx, workspaceID)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	used, err := s.used(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return s.usage(workspaceID, global, own, used), nil
}

func (s *QuotaServiceServer) GetWorkspaceUsage(ctx context.Context, _ *connect.Request[agentsv1.GetWorkspaceUsageRequest]) (*connect.Response[agentsv1.GetWorkspaceUsageResponse], error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	usage, err := s.workspaceUsage(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.GetWorkspaceUsageResponse{Usage: usage}), nil
}

// largestStorage is how many sessions and file spaces GetWorkspaceStorage lists.
const largestStorage = 20

func (s *QuotaServiceServer) GetWorkspaceStorage(ctx context.Context, _ *connect.Request[agentsv1.GetWorkspaceStorageRequest]) (*connect.Response[agentsv1.GetWorkspaceStorageResponse], error) {
	if s.files == nil || s.skills == nil || s.images == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the storage is not available yet"))
	}
	workspaceID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := s.sessions.InvocationScope(ctx) // which is that of the sessions they ran in
	if err != nil {
		return nil, err
	}
	resp, breakdown := &agentsv1.GetWorkspaceStorageResponse{}, &agentsv1.StorageBreakdown{}
	resp.Breakdown = breakdown
	breakdown.SessionImages, resp.Sessions, err = s.images.ImageStorage(ctx, workspaceID, sessionstore.Reach{UserID: scope.userID, AppPrefixes: scope.appPrefixes}, largestStorage)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	if resp.FileSpaces, err = s.files.StorageBySpace(ctx, workspaceID); err != nil {
		return nil, connectx.InternalWith(err)
	}
	for _, space := range resp.FileSpaces {
		breakdown.AgentFiles += space.GetBytes() - space.GetVersionBytes()
		breakdown.AgentFileVersions += space.GetVersionBytes()
	}
	resp.FileSpaces = resp.FileSpaces[:min(largestStorage, len(resp.FileSpaces))]
	if resp.Skills, err = s.skills.StorageBySkill(ctx, workspaceID); err != nil {
		return nil, connectx.InternalWith(err)
	}
	for _, skill := range resp.Skills {
		breakdown.Skills += skill.GetBytes()
	}
	return connect.NewResponse(resp), nil
}

func (s *QuotaServiceServer) GetMyUsage(ctx context.Context, _ *connect.Request[agentsv1.GetMyUsageRequest]) (*connect.Response[agentsv1.GetMyUsageResponse], error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only a signed-in user has usage of their own"))
	}
	limit, err := s.limits.Limit(ctx, "", workspacesPerUser)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	if auth.IsAdmin(ctx) { // see CreateWorkspace
		limit = quota.Limit{Unlimited: true}
	}
	used, err := s.workspaces.CountCreated(ctx, user.GetId())
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.GetMyUsageResponse{Usage: []*agentsv1.QuotaUsage{{
		Limit: limitToProto(workspacesPerUser, limit), Source: agentsv1.QuotaLimitSource_QUOTA_LIMIT_SOURCE_GLOBAL, Used: used,
	}}}), nil
}

// --- For global admins -------------------------------------------------------

func (s *QuotaServiceServer) requireAdmin(ctx context.Context) error {
	if !auth.IsAdmin(ctx) {
		return connect.NewError(connect.CodePermissionDenied, errors.New("admin role required"))
	}
	return s.ready()
}

func (s *QuotaServiceServer) globalLimits(ctx context.Context) ([]*agentsv1.QuotaLimit, error) {
	set, err := s.limits.Get(ctx, "")
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	var out []*agentsv1.QuotaLimit
	for _, resource := range append([]agentsv1.QuotaResource{workspacesPerUser}, s.perWorkspace()...) {
		out = append(out, limitToProto(resource, orUnlimited(set, resource)))
	}
	return out, nil
}

func (s *QuotaServiceServer) GetQuotaLimits(ctx context.Context, _ *connect.Request[agentsv1.GetQuotaLimitsRequest]) (*connect.Response[agentsv1.GetQuotaLimitsResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	limits, err := s.globalLimits(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.GetQuotaLimitsResponse{Limits: limits}), nil
}

func (s *QuotaServiceServer) UpdateQuotaLimits(ctx context.Context, req *connect.Request[agentsv1.UpdateQuotaLimitsRequest]) (*connect.Response[agentsv1.UpdateQuotaLimitsResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	set, err := limitsFromProto("limits", req.Msg.GetLimits(), append(s.perWorkspace(), workspacesPerUser))
	if err != nil {
		return nil, err
	}
	if len(set) == 0 {
		return nil, connectx.RequiredArgument("limits")
	}
	if err := s.change(ctx, "", set, nil); err != nil {
		return nil, err
	}
	limits, err := s.globalLimits(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.UpdateQuotaLimitsResponse{Limits: limits}), nil
}

func (s *QuotaServiceServer) UpdateWorkspaceQuotaLimits(ctx context.Context, req *connect.Request[agentsv1.UpdateWorkspaceQuotaLimitsRequest]) (*connect.Response[agentsv1.UpdateWorkspaceQuotaLimitsResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	workspaceID := req.Msg.GetWorkspaceId()
	if workspaceID == "" { // which would be the global limits
		return nil, connectx.RequiredArgument("workspace_id")
	}
	set, err := limitsFromProto("limits", req.Msg.GetLimits(), s.perWorkspace())
	if err != nil {
		return nil, err
	}
	for _, resource := range req.Msg.GetFollowGlobal() {
		if err := checkResource("follow_global", resource, s.perWorkspace()); err != nil {
			return nil, err
		}
		if _, ok := set[resource]; ok {
			return nil, connectx.InvalidArgument("follow_global", "has "+resource.String()+", which limits has, too")
		}
	}
	if len(set) == 0 && len(req.Msg.GetFollowGlobal()) == 0 {
		return nil, connectx.RequiredArgument("limits")
	}
	ws, err := s.workspaces.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, mapWorkspaceErr(err)
	}
	if err := s.change(ctx, workspaceID, set, req.Msg.GetFollowGlobal()); err != nil {
		return nil, err
	}
	usage, err := s.workspaceUsage(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&agentsv1.UpdateWorkspaceQuotaLimitsResponse{Workspace: &agentsv1.WorkspaceUsage{
		WorkspaceId: ws.GetId(), WorkspaceName: ws.GetName(), WorkspaceSlug: ws.GetSlug(), Usage: usage,
	}}), nil
}

// change changes the limits and logs who changed what.
func (s *QuotaServiceServer) change(ctx context.Context, workspaceID string, set quota.Limits, remove []agentsv1.QuotaResource) error {
	before, err := s.limits.Change(ctx, workspaceID, set, remove)
	if err != nil {
		return connectx.InternalWith(err)
	}
	show := func(limits quota.Limits, resource agentsv1.QuotaResource) string {
		limit, ok := limits[resource]
		switch {
		case !ok:
			return "not set"
		case limit.Unlimited:
			return "unlimited"
		}
		return strconv.FormatInt(limit.Max, 10)
	}
	user, _ := auth.UserFromContext(ctx) // none with the root token
	changed := slices.Clone(remove)
	for resource := range set {
		changed = append(changed, resource)
	}
	slices.Sort(changed)
	for _, resource := range slices.Compact(changed) {
		from, to := show(before, resource), show(set, resource)
		if from != to {
			log.FromContext(ctx).Info("quota limit changed", "audit", "quota_limit_update",
				"user_id", user.GetId(), "workspace_id", workspaceID, "resource", resource.String(), "old", from, "new", to)
		}
	}
	return nil
}

func (s *QuotaServiceServer) ListWorkspaceUsage(ctx context.Context, req *connect.Request[agentsv1.ListWorkspaceUsageRequest]) (*connect.Response[agentsv1.ListWorkspaceUsageResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	proposed, err := limitsFromProto("proposed_limits", req.Msg.GetProposedLimits(), append(s.perWorkspace(), workspacesPerUser))
	if err != nil {
		return nil, err
	}
	delete(proposed, workspacesPerUser) // says nothing about a workspace
	onlyExceeding := len(req.Msg.GetProposedLimits()) > 0
	after, err := base64.RawURLEncoding.DecodeString(req.Msg.GetPageToken())
	if err != nil {
		return nil, connectx.InvalidArgument("page_token", "is not one of this list")
	}
	size := cmp.Or(max(0, int(req.Msg.GetPageSize())), 50)
	size = min(size, 200)

	workspaces, err := s.workspaces.ListWorkspaces(ctx) // by slug
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	limits, err := s.limits.List(ctx)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	used, err := s.used(ctx, "")
	if err != nil {
		return nil, err
	}
	global := quota.Limits{}
	for _, limits := range []quota.Limits{limits[""], proposed} {
		for resource, limit := range limits {
			global[resource] = limit
		}
	}

	resp := &agentsv1.ListWorkspaceUsageResponse{}
	for _, ws := range workspaces {
		if req.Msg.GetPageToken() != "" && ws.GetSlug() <= string(after) {
			continue
		}
		own := limits[ws.GetId()]
		if onlyExceeding && !exceeds(ws.GetId(), proposed, own, used) {
			continue
		}
		if len(resp.Workspaces) == size {
			last := resp.Workspaces[size-1].GetWorkspaceSlug()
			resp.NextPageToken = base64.RawURLEncoding.EncodeToString([]byte(last))
			break
		}
		resp.Workspaces = append(resp.Workspaces, &agentsv1.WorkspaceUsage{
			WorkspaceId: ws.GetId(), WorkspaceName: ws.GetName(), WorkspaceSlug: ws.GetSlug(),
			Usage: s.usage(ws.GetId(), global, own, used),
		})
	}
	return connect.NewResponse(resp), nil
}

// exceeds reports whether a workspace uses more than one of the global limits
// allows, for what it has no limit of its own.
func exceeds(workspaceID string, global, own quota.Limits, used map[agentsv1.QuotaResource]map[string]int64) bool {
	for resource, limit := range global {
		if _, ok := own[resource]; !ok && !limit.Unlimited && used[resource][workspaceID] > limit.Max {
			return true
		}
	}
	return false
}
