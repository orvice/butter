package application

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/auth"
	workspacerepo "go.orx.me/apps/butter/internal/repo/workspace"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// WorkspaceServiceServer implements the WorkspaceService ConnectRPC handler.
type WorkspaceServiceServer struct {
	repo  workspacerepo.Repository
	users auth.UserRepository
	erase func(ctx context.Context, workspaceID string) error
}

func NewWorkspaceServiceServer(repo workspacerepo.Repository) *WorkspaceServiceServer {
	return &WorkspaceServiceServer{repo: repo}
}

func (s *WorkspaceServiceServer) SetRepo(repo workspacerepo.Repository) { s.repo = repo }

// SetUserRepo wires the users, to name members and to find them by username.
func (s *WorkspaceServiceServer) SetUserRepo(users auth.UserRepository) { s.users = users }

// SetEraser wires what follows the deletion of a workspace: its data is erased
// and what runs for it is stopped.
func (s *WorkspaceServiceServer) SetEraser(erase func(ctx context.Context, workspaceID string) error) {
	s.erase = erase
}

// eraseTimeout bounds how long the caller waits for the data to be erased.
const eraseTimeout = 30 * time.Second

func (s *WorkspaceServiceServer) ListWorkspaces(ctx context.Context, _ *connect.Request[agentsv1.ListWorkspacesRequest]) (*connect.Response[agentsv1.ListWorkspacesResponse], error) {
	if s.repo == nil {
		return connect.NewResponse(&agentsv1.ListWorkspacesResponse{}), nil
	}
	if !auth.IsAdmin(ctx) {
		user, hasUser := auth.UserFromContext(ctx)
		if !hasUser {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
		}
		members, err := s.repo.ListMembershipsForUser(ctx, user.GetId())
		if err != nil {
			return nil, connectx.InternalWith(err)
		}
		out := make([]*agentsv1.Workspace, 0, len(members))
		for _, m := range members {
			ws, err := s.repo.GetWorkspace(ctx, m.GetWorkspaceId())
			if err != nil {
				if errors.Is(err, workspacerepo.ErrNotFound) {
					continue
				}
				return nil, connectx.InternalWith(err)
			}
			out = append(out, ws)
		}
		return connect.NewResponse(&agentsv1.ListWorkspacesResponse{Workspaces: out}), nil
	}
	all, err := s.repo.ListWorkspaces(ctx)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.ListWorkspacesResponse{Workspaces: all}), nil
}

func (s *WorkspaceServiceServer) GetWorkspace(ctx context.Context, req *connect.Request[agentsv1.GetWorkspaceRequest]) (*connect.Response[agentsv1.GetWorkspaceResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace store not available"))
	}
	if req.Msg.GetId() == "" {
		return nil, connectx.RequiredArgument("id")
	}
	if err := s.requireMembership(ctx, req.Msg.GetId()); err != nil {
		return nil, err
	}
	ws, err := s.repo.GetWorkspace(ctx, req.Msg.GetId())
	if err != nil {
		return nil, mapWorkspaceErr(err)
	}
	return connect.NewResponse(&agentsv1.GetWorkspaceResponse{Workspace: ws}), nil
}

func (s *WorkspaceServiceServer) CreateWorkspace(ctx context.Context, req *connect.Request[agentsv1.CreateWorkspaceRequest]) (*connect.Response[agentsv1.CreateWorkspaceResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace store not available"))
	}
	in := req.Msg.GetWorkspace()
	if in == nil {
		return nil, connectx.RequiredArgument("workspace")
	}
	name := strings.TrimSpace(in.GetName())
	slug := strings.TrimSpace(in.GetSlug())
	if name == "" {
		return nil, connectx.RequiredArgument("name")
	}
	if slug == "" {
		return nil, connectx.RequiredArgument("slug")
	}
	// A workspace that an API token creates would have no owner and count for
	// nobody, so there could be any number of them.
	user, hasUser := auth.UserFromContext(ctx)
	if !hasUser && !auth.IsAdmin(ctx) {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only a signed-in user can create a workspace"))
	}

	logger := log.FromContext(ctx)
	now := time.Now().UTC()
	ws := &agentsv1.Workspace{
		Id:          uuid.NewString(),
		Name:        name,
		Slug:        slug,
		Description: in.GetDescription(),
		CreatedAt:   timestamppb.New(now),
		UpdatedAt:   timestamppb.New(now),
	}
	var created *agentsv1.Workspace
	var err error
	if hasUser {
		// Global admins set the limit, so it is not for them.
		created, err = s.repo.CreateWorkspaceFor(ctx, ws, user.GetId(), auth.IsAdmin(ctx))
	} else {
		created, err = s.repo.CreateWorkspace(ctx, ws)
	}
	if err != nil {
		logFailure(ctx, "create workspace failed", err, "name", name, "slug", slug)
		return nil, mapWorkspaceErr(err)
	}

	logger.Info("workspace created", "workspace_id", created.GetId(), "name", created.GetName(), "slug", created.GetSlug())
	return connect.NewResponse(&agentsv1.CreateWorkspaceResponse{Workspace: created}), nil
}

func (s *WorkspaceServiceServer) UpdateWorkspace(ctx context.Context, req *connect.Request[agentsv1.UpdateWorkspaceRequest]) (*connect.Response[agentsv1.UpdateWorkspaceResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace store not available"))
	}
	in := req.Msg.GetWorkspace()
	if in == nil || in.GetId() == "" {
		return nil, connectx.RequiredArgument("workspace.id")
	}
	if err := requireWorkspaceRole(ctx, s.repo, in.GetId(), "owner"); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	in.UpdatedAt = timestamppb.New(time.Now().UTC())
	updated, err := s.repo.UpdateWorkspace(ctx, in)
	if err != nil {
		logger.Error("update workspace failed", "workspace_id", in.GetId(), "err", err)
		return nil, mapWorkspaceErr(err)
	}
	logger.Info("workspace updated", "workspace_id", updated.GetId(), "name", updated.GetName())
	return connect.NewResponse(&agentsv1.UpdateWorkspaceResponse{Workspace: updated}), nil
}

func (s *WorkspaceServiceServer) DeleteWorkspace(ctx context.Context, req *connect.Request[agentsv1.DeleteWorkspaceRequest]) (*connect.Response[agentsv1.DeleteWorkspaceResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace store not available"))
	}
	if req.Msg.GetId() == "" {
		return nil, connectx.RequiredArgument("id")
	}
	if err := requireWorkspaceRole(ctx, s.repo, req.Msg.GetId(), "owner"); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	if err := s.repo.DeleteWorkspace(ctx, req.Msg.GetId()); err != nil {
		logger.Error("delete workspace failed", "workspace_id", req.Msg.GetId(), "err", err)
		return nil, mapWorkspaceErr(err)
	}
	logger.Info("workspace deleted", "workspace_id", req.Msg.GetId())
	if s.erase != nil {
		// The workspace is gone, so a failure is not the caller's to repeat. On
		// PostgreSQL the janitor goes on where this ends.
		eraseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), eraseTimeout)
		defer cancel()
		if err := s.erase(eraseCtx, req.Msg.GetId()); err != nil {
			logger.Error("some data of a deleted workspace is left", "workspace_id", req.Msg.GetId(), "err", err)
		}
	}
	return connect.NewResponse(&agentsv1.DeleteWorkspaceResponse{}), nil
}

func (s *WorkspaceServiceServer) ListWorkspaceMembers(ctx context.Context, req *connect.Request[agentsv1.ListWorkspaceMembersRequest]) (*connect.Response[agentsv1.ListWorkspaceMembersResponse], error) {
	if s.repo == nil {
		return connect.NewResponse(&agentsv1.ListWorkspaceMembersResponse{}), nil
	}
	if req.Msg.GetWorkspaceId() == "" {
		return nil, connectx.RequiredArgument("workspace_id")
	}
	if err := s.requireMembership(ctx, req.Msg.GetWorkspaceId()); err != nil {
		return nil, err
	}
	members, err := s.repo.ListMembers(ctx, req.Msg.GetWorkspaceId())
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	if err := s.describeMembers(ctx, members); err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.ListWorkspaceMembersResponse{Members: members}), nil
}

// describeMembers fills in who the members are.
func (s *WorkspaceServiceServer) describeMembers(ctx context.Context, members []*agentsv1.WorkspaceMember) error {
	if s.users == nil {
		return nil
	}
	byID := make(map[string]*agentsv1.WorkspaceMember, len(members))
	for _, m := range members {
		byID[m.GetUserId()] = m
	}
	users, err := s.users.GetUsers(ctx, slices.Collect(maps.Keys(byID)))
	for _, u := range users {
		m := byID[u.GetId()]
		m.Username, m.DisplayName, m.AvatarUrl = u.GetUsername(), u.GetDisplayName(), u.GetAvatarUrl()
	}
	return err
}

func (s *WorkspaceServiceServer) AddWorkspaceMember(ctx context.Context, req *connect.Request[agentsv1.AddWorkspaceMemberRequest]) (*connect.Response[agentsv1.AddWorkspaceMemberResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace store not available"))
	}
	if req.Msg.GetWorkspaceId() == "" {
		return nil, connectx.RequiredArgument("workspace_id")
	}
	userID, username := req.Msg.GetUserId(), strings.TrimSpace(req.Msg.GetUsername())
	if (userID == "") == (username == "") {
		return nil, connectx.InvalidArgument("user_id", "or username is required, and not both")
	}
	if err := requireWorkspaceRole(ctx, s.repo, req.Msg.GetWorkspaceId(), "owner"); err != nil {
		return nil, err
	}
	if username != "" {
		if s.users == nil {
			return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("user store not available"))
		}
		user, _, err := s.users.FindUserByUsername(ctx, username)
		if errors.Is(err, auth.ErrUserNotFound) {
			return nil, connectx.NotFound(fmt.Sprintf("there is no user named %q", username))
		}
		if err != nil {
			return nil, connectx.InternalWith(err)
		}
		userID = user.GetId()
	}
	role := strings.TrimSpace(req.Msg.GetRole())
	if role == "" {
		role = "member"
	}
	m := &agentsv1.WorkspaceMember{
		WorkspaceId: req.Msg.GetWorkspaceId(),
		UserId:      userID,
		Role:        role,
		CreatedAt:   timestamppb.New(time.Now().UTC()),
	}
	logger := log.FromContext(ctx)
	created, err := s.repo.AddMember(ctx, m)
	if errors.Is(err, workspacerepo.ErrAlreadyExists) {
		return nil, connect.NewError(connect.CodeAlreadyExists, errors.New("this user is already a member of the workspace"))
	}
	if err != nil {
		logger.Error("add workspace member failed", "workspace_id", req.Msg.GetWorkspaceId(), "user_id", userID, "role", role, "err", err)
		return nil, mapWorkspaceErr(err)
	}
	logger.Info("workspace member added", "workspace_id", req.Msg.GetWorkspaceId(), "user_id", userID, "role", role)
	return connect.NewResponse(&agentsv1.AddWorkspaceMemberResponse{Member: created}), nil
}

func (s *WorkspaceServiceServer) UpdateWorkspaceMember(ctx context.Context, req *connect.Request[agentsv1.UpdateWorkspaceMemberRequest]) (*connect.Response[agentsv1.UpdateWorkspaceMemberResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace store not available"))
	}
	if req.Msg.GetWorkspaceId() == "" {
		return nil, connectx.RequiredArgument("workspace_id")
	}
	if req.Msg.GetUserId() == "" {
		return nil, connectx.RequiredArgument("user_id")
	}
	if err := requireWorkspaceRole(ctx, s.repo, req.Msg.GetWorkspaceId(), "owner"); err != nil {
		return nil, err
	}
	m := &agentsv1.WorkspaceMember{
		WorkspaceId: req.Msg.GetWorkspaceId(),
		UserId:      req.Msg.GetUserId(),
		Role:        req.Msg.GetRole(),
	}
	logger := log.FromContext(ctx)
	updated, err := s.repo.UpdateMember(ctx, m, !isCaller(ctx, m.GetUserId()))
	if err != nil {
		logger.Error("update workspace member failed", "workspace_id", req.Msg.GetWorkspaceId(), "user_id", req.Msg.GetUserId(), "role", req.Msg.GetRole(), "err", err)
		return nil, mapWorkspaceErr(err)
	}
	logger.Info("workspace member updated", "workspace_id", req.Msg.GetWorkspaceId(), "user_id", req.Msg.GetUserId(), "role", updated.GetRole())
	return connect.NewResponse(&agentsv1.UpdateWorkspaceMemberResponse{Member: updated}), nil
}

func (s *WorkspaceServiceServer) RemoveWorkspaceMember(ctx context.Context, req *connect.Request[agentsv1.RemoveWorkspaceMemberRequest]) (*connect.Response[agentsv1.RemoveWorkspaceMemberResponse], error) {
	if s.repo == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace store not available"))
	}
	if req.Msg.GetWorkspaceId() == "" {
		return nil, connectx.RequiredArgument("workspace_id")
	}
	if req.Msg.GetUserId() == "" {
		return nil, connectx.RequiredArgument("user_id")
	}
	if err := requireWorkspaceRole(ctx, s.repo, req.Msg.GetWorkspaceId(), "owner"); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	if err := s.repo.RemoveMember(ctx, req.Msg.GetWorkspaceId(), req.Msg.GetUserId(), !isCaller(ctx, req.Msg.GetUserId())); err != nil {
		logger.Error("remove workspace member failed", "workspace_id", req.Msg.GetWorkspaceId(), "user_id", req.Msg.GetUserId(), "err", err)
		return nil, mapWorkspaceErr(err)
	}
	logger.Info("workspace member removed", "workspace_id", req.Msg.GetWorkspaceId(), "user_id", req.Msg.GetUserId())
	return connect.NewResponse(&agentsv1.RemoveWorkspaceMemberResponse{}), nil
}

// isCaller reports whether the user sent the request. Creators who step down or leave
// by themselves do not make room for another workspace: each could go on using any
// number of them that way. Who wants to hand one over has the new owner do it.
func isCaller(ctx context.Context, userID string) bool {
	user, ok := auth.UserFromContext(ctx)
	return ok && user.GetId() == userID
}

// requireMembership returns nil if the caller is an admin or a member of the
// workspace; otherwise NotFound to avoid leaking the existence of workspaces.
func (s *WorkspaceServiceServer) requireMembership(ctx context.Context, workspaceID string) error {
	if auth.IsAdmin(ctx) {
		return nil
	}
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	member, err := s.repo.IsMember(ctx, workspaceID, user.GetId())
	if err != nil {
		return connectx.InternalWith(err)
	}
	if !member {
		return connectx.NotFound("workspace not found")
	}
	return nil
}

// requireWorkspaceRole returns nil if the caller is an admin or a member of the
// workspace with one of the given roles. Members lacking the required role
// receive PermissionDenied; non-members receive NotFound.
func requireWorkspaceRole(ctx context.Context, repo workspacerepo.Repository, workspaceID string, roles ...string) error {
	if auth.IsAdmin(ctx) {
		return nil
	}
	user, ok := auth.UserFromContext(ctx)
	if !ok {
		return connect.NewError(connect.CodeUnauthenticated, errors.New("authentication required"))
	}
	if repo == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("workspace repository not configured"))
	}
	member, err := repo.GetMember(ctx, workspaceID, user.GetId())
	if err != nil {
		if errors.Is(err, workspacerepo.ErrNotFound) {
			return connectx.NotFound("workspace not found")
		}
		return connectx.InternalWith(err)
	}
	if slices.Contains(roles, member.GetRole()) {
		return nil
	}
	return connect.NewError(connect.CodePermissionDenied, errors.New("insufficient workspace role"))
}

func mapWorkspaceErr(err error) *connect.Error {
	if err == nil {
		return nil
	}
	if exceeded := quotaExceeded(err); exceeded != nil {
		return exceeded
	}
	if errors.Is(err, workspacerepo.ErrNotFound) {
		return connectx.NotFound(err.Error())
	}
	if errors.Is(err, workspacerepo.ErrAlreadyExists) {
		return connect.NewError(connect.CodeAlreadyExists, errors.New(err.Error()))
	}
	return connectx.InternalWith(err)
}
