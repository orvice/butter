// Package workspace contains the workspace and workspace-membership
// repositories shared by the application and auth layers.
package workspace

import (
	"context"
	"errors"
	"time"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var (
	ErrNotFound      = errors.New("workspace not found")
	ErrAlreadyExists = errors.New("workspace already exists")
)

// DeletedCountsFor is how long a deleted workspace still counts for its creator.
// Otherwise the limit could be passed by creating and deleting one after another,
// faster than their data is erased.
const DeletedCountsFor = 24 * time.Hour

// Repository persists workspaces and workspace memberships.
type Repository interface {
	// ListWorkspaces returns every workspace, ordered by slug.
	ListWorkspaces(ctx context.Context) ([]*agentsv1.Workspace, error)
	GetWorkspace(ctx context.Context, id string) (*agentsv1.Workspace, error)
	GetWorkspaceBySlug(ctx context.Context, slug string) (*agentsv1.Workspace, error)
	// CreateWorkspace creates a workspace that counts for no user.
	CreateWorkspace(ctx context.Context, ws *agentsv1.Workspace) (*agentsv1.Workspace, error)
	// CreateWorkspaceFor creates a workspace with its first owner, all or nothing,
	// and counts it for this user. Unless unlimited is set, it returns a
	// *quota.ExceededError if the user has as many as allowed.
	CreateWorkspaceFor(ctx context.Context, ws *agentsv1.Workspace, ownerID string, unlimited bool) (*agentsv1.Workspace, error)
	// CountCreated returns how many workspaces count for the user: those the user
	// created, except for those that somebody else took over, and those of them that
	// were deleted within DeletedCountsFor.
	CountCreated(ctx context.Context, userID string) (int64, error)
	// UpdateWorkspace replaces everything but the creation time.
	UpdateWorkspace(ctx context.Context, ws *agentsv1.Workspace) (*agentsv1.Workspace, error)
	// DeleteWorkspace also removes the workspace's memberships. Its data has to
	// be erased from the stores that hold it.
	DeleteWorkspace(ctx context.Context, id string) error
	CountWorkspaces(ctx context.Context) (int64, error)

	ListMembers(ctx context.Context, workspaceID string) ([]*agentsv1.WorkspaceMember, error)
	ListMembershipsForUser(ctx context.Context, userID string) ([]*agentsv1.WorkspaceMember, error)
	IsMember(ctx context.Context, workspaceID, userID string) (bool, error)
	GetMember(ctx context.Context, workspaceID, userID string) (*agentsv1.WorkspaceMember, error)
	// AddMember returns ErrNotFound when the workspace does not exist.
	AddMember(ctx context.Context, member *agentsv1.WorkspaceMember) (*agentsv1.WorkspaceMember, error)
	// UpdateMember changes the role. With takeover, and a role other than owner, the
	// workspace does not count any more for this user if they created it.
	UpdateMember(ctx context.Context, member *agentsv1.WorkspaceMember, takeover bool) (*agentsv1.WorkspaceMember, error)
	// RemoveMember removes the user, with takeover as in UpdateMember.
	RemoveMember(ctx context.Context, workspaceID, userID string, takeover bool) error
}
