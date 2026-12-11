package application

import (
	"context"
	"fmt"
	"strings"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"

	internalagent "go.orx.me/apps/butter/internal/agent"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/proto"
)

// validateModelProviderBaseURL rejects ModelProvider base_url values that
// aren't absolute http(s) URLs. base_url is optional (OpenAI itself doesn't
// need one) so an empty value is allowed.
func validateModelProviderBaseURL(mp *agentsv1.ModelProvider) error {
	raw := strings.TrimSpace(mp.GetBaseUrl())
	if raw == "" {
		return nil
	}
	return validateHTTPURL("base_url", raw)
}

func validateModelProviderConfig(mp *agentsv1.ModelProvider) error {
	if mp == nil {
		return connectx.RequiredArgument("model_provider")
	}
	if err := internalagent.ValidateModelProviderAPI(mp); err != nil {
		return connect.NewError(connect.CodeInvalidArgument, err)
	}
	if err := validateModelProviderReservedModelNames(mp); err != nil {
		return err
	}
	return validateModelProviderBaseURL(mp)
}

type ModelProviderServiceServer struct {
	repo    configrepo.ModelProviderRepository
	runtime ConfigRuntime
	// telegramGuard blocks removing a model a Telegram Destination routes to.
	telegramGuard *TelegramReferenceGuard
	// modelGroupGuard blocks provider changes that would invalidate model groups.
	modelGroupGuard *ModelGroupReferenceGuard
}

// SetTelegramGuard wires the Telegram reference guard after bootstrap.
func (s *ModelProviderServiceServer) SetTelegramGuard(guard *TelegramReferenceGuard) {
	s.telegramGuard = guard
}

// SetModelGroupGuard wires the model group membership guard after bootstrap.
func (s *ModelProviderServiceServer) SetModelGroupGuard(guard *ModelGroupReferenceGuard) {
	s.modelGroupGuard = guard
}

func NewModelProviderServiceServer(repo configrepo.ModelProviderRepository) *ModelProviderServiceServer {
	return &ModelProviderServiceServer{repo: repo}
}

func (s *ModelProviderServiceServer) SetRuntime(runtime ConfigRuntime) {
	s.runtime = runtime
}

func (s *ModelProviderServiceServer) ListModelProviders(ctx context.Context, _ *connect.Request[agentsv1.ListModelProvidersRequest]) (*connect.Response[agentsv1.ListModelProvidersResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	providers, err := s.repo.ListModelProviders(ctx, wsID)
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&agentsv1.ListModelProvidersResponse{ModelProviders: providers}), nil
}

func (s *ModelProviderServiceServer) GetModelProvider(ctx context.Context, req *connect.Request[agentsv1.GetModelProviderRequest]) (*connect.Response[agentsv1.GetModelProviderResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	provider, err := s.repo.GetModelProvider(ctx, wsID, req.Msg.GetName())
	if err != nil {
		return nil, toConnectError(err)
	}
	return connect.NewResponse(&agentsv1.GetModelProviderResponse{ModelProvider: provider}), nil
}

func (s *ModelProviderServiceServer) CreateModelProvider(ctx context.Context, req *connect.Request[agentsv1.CreateModelProviderRequest]) (*connect.Response[agentsv1.CreateModelProviderResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if err := validateModelProviderConfig(req.Msg.GetModelProvider()); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	logger.Info("creating model provider", "workspace_id", wsID, "name", req.Msg.GetModelProvider().GetName())
	provider, err := mutateWithRuntime(
		func() (*agentsv1.ModelProvider, error) {
			return s.repo.CreateModelProvider(ctx, wsID, req.Msg.GetModelProvider())
		},
		func() error {
			return s.reloadRuntime(ctx)
		},
		func() error {
			if err := s.repo.DeleteModelProvider(ctx, wsID, req.Msg.GetModelProvider().GetName()); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("create model provider failed", "workspace_id", wsID, "name", req.Msg.GetModelProvider().GetName(), "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("model provider created", "workspace_id", wsID, "name", provider.GetName())
	return connect.NewResponse(&agentsv1.CreateModelProviderResponse{ModelProvider: provider}), nil
}

func (s *ModelProviderServiceServer) UpdateModelProvider(ctx context.Context, req *connect.Request[agentsv1.UpdateModelProviderRequest]) (*connect.Response[agentsv1.UpdateModelProviderResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	if err := validateModelProviderConfig(req.Msg.GetModelProvider()); err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	prev, err := s.repo.GetModelProvider(ctx, wsID, req.Msg.GetModelProvider().GetName())
	if err != nil {
		return nil, toConnectError(err)
	}
	// Dropping a model from a provider breaks a Destination that references
	// it just as surely as deleting the provider would (#264).
	if err := s.telegramGuard.CheckModelsRemovable(ctx, wsID,
		RemovedAliases(prev, req.Msg.GetModelProvider())); err != nil {
		return nil, err
	}
	if err := s.modelGroupGuard.CheckProviderUpdateRemovable(ctx, wsID, prev, req.Msg.GetModelProvider()); err != nil {
		return nil, err
	}
	logger.Info("updating model provider", "workspace_id", wsID, "name", req.Msg.GetModelProvider().GetName())

	provider, err := mutateWithRuntime(
		func() (*agentsv1.ModelProvider, error) {
			return s.repo.UpdateModelProvider(ctx, wsID, req.Msg.GetModelProvider())
		},
		func() error {
			return s.reloadRuntime(ctx)
		},
		func() error {
			if _, err := s.repo.UpdateModelProvider(ctx, wsID, proto.Clone(prev).(*agentsv1.ModelProvider)); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("update model provider failed", "workspace_id", wsID, "name", req.Msg.GetModelProvider().GetName(), "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("model provider updated", "workspace_id", wsID, "name", provider.GetName())
	return connect.NewResponse(&agentsv1.UpdateModelProviderResponse{ModelProvider: provider}), nil
}

func (s *ModelProviderServiceServer) DeleteModelProvider(ctx context.Context, req *connect.Request[agentsv1.DeleteModelProviderRequest]) (*connect.Response[agentsv1.DeleteModelProviderResponse], error) {
	wsID, err := requireWorkspace(ctx)
	if err != nil {
		return nil, err
	}
	logger := log.FromContext(ctx)
	prev, err := s.repo.GetModelProvider(ctx, wsID, req.Msg.GetName())
	if err != nil {
		return nil, toConnectError(err)
	}
	// Every alias this provider exposes disappears with it; a Destination
	// that references one would be left pointing at nothing (#264).
	if err := s.telegramGuard.CheckModelsRemovable(ctx, wsID, ModelAliasesOf(prev)); err != nil {
		return nil, err
	}
	if err := s.modelGroupGuard.CheckProviderDeletable(ctx, wsID, prev); err != nil {
		return nil, err
	}
	logger.Info("deleting model provider", "workspace_id", wsID, "name", req.Msg.GetName())

	err = deleteWithRuntime(
		func() error {
			return s.repo.DeleteModelProvider(ctx, wsID, req.Msg.GetName())
		},
		func() error {
			return s.reloadRuntime(ctx)
		},
		func() error {
			if _, err := s.repo.CreateModelProvider(ctx, wsID, proto.Clone(prev).(*agentsv1.ModelProvider)); err != nil {
				return err
			}
			return s.reloadRuntime(ctx)
		},
	)
	if err != nil {
		logger.Error("delete model provider failed", "workspace_id", wsID, "name", req.Msg.GetName(), "err", err)
		return nil, toConnectError(err)
	}
	logger.Info("model provider deleted", "workspace_id", wsID, "name", req.Msg.GetName())
	return connect.NewResponse(&agentsv1.DeleteModelProviderResponse{}), nil
}

func (s *ModelProviderServiceServer) reloadRuntime(ctx context.Context) error {
	if s.runtime == nil {
		return nil
	}
	if err := s.runtime.ReloadRunner(ctx); err != nil {
		return toConnectError(fmt.Errorf("reload model providers: %w", err))
	}
	return nil
}
