package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	internalagent "go.orx.me/apps/butter/internal/agent"
	"go.orx.me/apps/butter/internal/modelgroup"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// ValidateWorkspaceGroupModelRef rejects a group: ref that does not resolve in the workspace.
// Non-group refs are ignored (callers keep existing single-model semantics).
func ValidateWorkspaceGroupModelRef(ctx context.Context, workspaceID, ref, field string, groups configrepo.ModelGroupRepository) error {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	if _, isGroup := modelgroup.ParseRef(ref); !isGroup {
		return nil
	}
	if groups == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("model group repository not configured"))
	}
	listed, err := groups.ListModelGroups(ctx, workspaceID)
	if err != nil {
		return connectx.InternalWith(err)
	}
	protoGroups := make([]agentsv1.ModelGroup, 0, len(listed))
	for _, g := range listed {
		if g != nil {
			protoGroups = append(protoGroups, *g)
		}
	}
	if !internalagent.GroupRefValid(workspaceID, ref, protoGroups) {
		return connectx.InvalidArgument(field, fmt.Sprintf("references unknown model group %q in this workspace", ref))
	}
	return nil
}

// WorkspaceModelRefAllowed reports whether ref is a configured alias/name or a workspace group ref.
func WorkspaceModelRefAllowed(ctx context.Context, modelRepo configrepo.ModelProviderRepository, groupRepo configrepo.ModelGroupRepository, workspaceID, ref string) (bool, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false, nil
	}
	if groupID, isGroup := modelgroup.ParseRef(ref); isGroup {
		if groupRepo == nil {
			return false, connect.NewError(connect.CodeFailedPrecondition, errors.New("model group repository not configured"))
		}
		listed, err := groupRepo.ListModelGroups(ctx, workspaceID)
		if err != nil {
			return false, connectx.InternalWith(err)
		}
		for _, g := range listed {
			if g != nil && g.GetGroupId() == groupID {
				return true, nil
			}
		}
		return false, nil
	}
	aliases, err := workspaceModelAliases(ctx, modelRepo, workspaceID)
	if err != nil {
		return false, err
	}
	_, ok := aliases[ref]
	return ok, nil
}