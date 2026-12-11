package application

import (
	"context"
	"fmt"
	"strings"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"

	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/proto"
)

const modelGroupMaxFirstOutputTimeout = uint32(3600)

type ModelGroupServiceServer struct {
	groups         configrepo.ModelGroupRepository
	providers      configrepo.ModelProviderRepository
	runtime        ConfigRuntime
	referenceGuard *ModelGroupReferenceGuard
}

func NewModelGroupServiceServer(groups configrepo.ModelGroupRepository, providers configrepo.ModelProviderRepository) *ModelGroupServiceServer {
	return &ModelGroupServiceServer{groups: groups, providers: providers}
}

func (s *ModelGroupServiceServer) SetRuntime(runtime ConfigRuntime) {
	s.runtime = runtime
}

// SetReferenceGuard wires the model group reference guard after bootstrap.
func (s *ModelGroupServiceServer) SetReferenceGuard(guard *ModelGroupReferenceGuard) {
	s.referenceGuard = guard
}

func (s *ModelGroupServiceServer) ListModelGroups(ctx context.Context, _ *connect.Request[agentsv1.ListModelGroupsRequest]) (*connect.Response[agentsv1.ListModelGroupsResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	groups, err := s.groups.ListModelGroups(ctx, wsID)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&agentsv1.ListModelGroupsResponse{ModelGroups: groups}), nil
}

func (s *ModelGroupServiceServer) GetModelGroup(ctx context.Context, req *connect.Request[agentsv1.GetModelGroupRequest]) (*connect.Response[agentsv1.GetModelGroupResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	group, err := s.groups.GetModelGroup(ctx, wsID, req.Msg.GetGroupId())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&agentsv1.GetModelGroupResponse{ModelGroup: group}), nil
}

func (s *ModelGroupServiceServer) CreateModelGroup(ctx context.Context, req *connect.Request[agentsv1.CreateModelGroupRequest]) (*connect.Response[agentsv1.CreateModelGroupResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	in := proto.Clone(req.Msg.GetModelGroup()).(*agentsv1.ModelGroup)
	in.GroupId = ""
	if err := s.validateModelGroupWrite(ctx, wsID, in, ""); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	logger.Info("creating model group", "workspace_id", wsID, "name", in.GetName())

	var createdGroupID string
	group, err := mutateWithRuntime(
		func() (*agentsv1.ModelGroup, error) {
			created, err := s.groups.CreateModelGroup(ctx, wsID, in)
			if err == nil {
				createdGroupID = created.GetGroupId()
			}
			return created, err
		},
		func() error { return s.reloadRuntime(ctx) },
		func() error {
			if createdGroupID != "" {
				if err := s.groups.DeleteModelGroup(ctx, wsID, createdGroupID); err != nil {
					return err
				}
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("create model group failed", "workspace_id", wsID, "name", in.GetName(), "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("model group created", "workspace_id", wsID, "group_id", group.GetGroupId(), "name", group.GetName())
	return connect.NewResponse(&agentsv1.CreateModelGroupResponse{ModelGroup: group}), nil
}

func (s *ModelGroupServiceServer) UpdateModelGroup(ctx context.Context, req *connect.Request[agentsv1.UpdateModelGroupRequest]) (*connect.Response[agentsv1.UpdateModelGroupResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	in := req.Msg.GetModelGroup()
	if strings.TrimSpace(in.GetGroupId()) == "" {
		return nil, connectx.RequiredArgument("model_group.group_id")
	}
	prev, err := s.groups.GetModelGroup(ctx, wsID, in.GetGroupId())
	if err != nil {
		return nil, toConnectError(err)
	}
	if err := s.validateModelGroupWrite(ctx, wsID, in, in.GetGroupId()); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	logger.Info("updating model group", "workspace_id", wsID, "group_id", in.GetGroupId())

	group, err := mutateWithRuntime(
		func() (*agentsv1.ModelGroup, error) {
			return s.groups.UpdateModelGroup(ctx, wsID, in)
		},
		func() error { return s.reloadRuntime(ctx) },
		func() error {
			if _, err := s.groups.UpdateModelGroup(ctx, wsID, proto.Clone(prev).(*agentsv1.ModelGroup)); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("update model group failed", "workspace_id", wsID, "group_id", in.GetGroupId(), "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("model group updated", "workspace_id", wsID, "group_id", group.GetGroupId())
	return connect.NewResponse(&agentsv1.UpdateModelGroupResponse{ModelGroup: group}), nil
}

func (s *ModelGroupServiceServer) DeleteModelGroup(ctx context.Context, req *connect.Request[agentsv1.DeleteModelGroupRequest]) (*connect.Response[agentsv1.DeleteModelGroupResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	prev, err := s.groups.GetModelGroup(ctx, wsID, req.Msg.GetGroupId())
	if err != nil {
		return nil, toConnectError(err)
	}
	if err := s.referenceGuard.CheckGroupDeletable(ctx, wsID, req.Msg.GetGroupId()); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	logger.Info("deleting model group", "workspace_id", wsID, "group_id", req.Msg.GetGroupId())

	err = deleteWithRuntime(
		func() error {
			return s.groups.DeleteModelGroup(ctx, wsID, req.Msg.GetGroupId())
		},
		func() error { return s.reloadRuntime(ctx) },
		func() error {
			if _, err := s.groups.CreateModelGroup(ctx, wsID, proto.Clone(prev).(*agentsv1.ModelGroup)); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("delete model group failed", "workspace_id", wsID, "group_id", req.Msg.GetGroupId(), "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("model group deleted", "workspace_id", wsID, "group_id", req.Msg.GetGroupId())
	return connect.NewResponse(&agentsv1.DeleteModelGroupResponse{}), nil
}

func (s *ModelGroupServiceServer) reloadRuntime(ctx context.Context) error {
	if s.runtime == nil {
		return nil
	}
	if err := s.runtime.ReloadRunner(ctx); err != nil {
		return toConnectError(fmt.Errorf("reload model groups: %w", err))
	}
	return nil
}

func (s *ModelGroupServiceServer) validateModelGroupWrite(ctx context.Context, workspaceID string, group *agentsv1.ModelGroup, updateGroupID string) error {
	if group == nil {
		return connectx.RequiredArgument("model_group")
	}
	name := strings.TrimSpace(group.GetName())
	if name == "" {
		return connectx.RequiredArgument("model_group.name")
	}
	if group.GetFirstOutputTimeoutSeconds() > modelGroupMaxFirstOutputTimeout {
		return connectx.InvalidArgument("model_group.first_output_timeout_seconds",
			fmt.Sprintf("must be at most %d", modelGroupMaxFirstOutputTimeout))
	}
	if len(group.GetMembers()) == 0 {
		return connectx.InvalidArgument("model_group.members", "must not be empty")
	}

	existing, err := s.groups.ListModelGroups(ctx, workspaceID)
	if err != nil {
		return toConnectError(err)
	}
	nameKey := strings.ToLower(name)
	for _, g := range existing {
		if updateGroupID != "" && g.GetGroupId() == updateGroupID {
			continue
		}
		if strings.ToLower(strings.TrimSpace(g.GetName())) == nameKey {
			return connectx.InvalidArgument("model_group.name", "already used in this workspace")
		}
	}

	seen := make(map[string]int)
	for i, member := range group.GetMembers() {
		field := fmt.Sprintf("model_group.members[%d]", i)
		if member == nil {
			return connectx.RequiredArgument(field)
		}
		providerName := strings.TrimSpace(member.GetProvider())
		modelName := strings.TrimSpace(member.GetModel())
		if providerName == "" {
			return connectx.RequiredArgument(field + ".provider")
		}
		if modelName == "" {
			return connectx.RequiredArgument(field + ".model")
		}
		key := providerName + "\x00" + modelName
		if prev, dup := seen[key]; dup {
			return connectx.InvalidArgument(field, fmt.Sprintf("duplicates member %d", prev))
		}
		seen[key] = i

		provider, err := s.providers.GetModelProvider(ctx, workspaceID, providerName)
		if err != nil {
			if connect.CodeOf(toConnectError(err)) == connect.CodeNotFound {
				return connectx.InvalidArgument(field+".provider", "unknown provider in this workspace")
			}
			return toConnectError(err)
		}
		if !providerHasModelName(provider, modelName) {
			return connectx.InvalidArgument(field+".model", "unknown model on provider")
		}
	}
	return nil
}

func providerHasModelName(provider *agentsv1.ModelProvider, modelName string) bool {
	for _, m := range provider.GetModels() {
		if m.GetName() == modelName {
			return true
		}
	}
	return false
}
