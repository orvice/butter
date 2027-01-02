package app

import (
	"context"
	"errors"
	"fmt"

	"go.orx.me/apps/butter/internal/workspace"
)

// eraseWorkspace deletes all data of a workspace that was deleted, and what it
// keeps in S3 along with it. It can be repeated, and goes on after an error so
// that one store that is out of reach does not keep the rest.
func (st *storage) eraseWorkspace(ctx context.Context, id string) error {
	var errs []error
	failed := func(what string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
		}
	}
	// First the rows, among them everything that acts on its own.
	if st.eraseRows != nil {
		failed("rows", st.eraseRows(ctx, id))
	}
	sessions, err := st.sessions.ListByWorkspace(ctx, id, "", "")
	failed("list sessions", err)
	for _, s := range sessions {
		failed("session", st.sessions.DeleteConversation(workspace.WithID(ctx, id), s.AppName(), s.ID()))
	}
	skills, err := st.skillRepo.List(ctx, id)
	failed("list skills", err)
	for _, s := range skills {
		failed("skill", st.skillRepo.Delete(ctx, id, s.GetName()))
	}
	spaces, err := st.fileRepo.ListSpaces(ctx, id)
	failed("list file spaces", err)
	for _, s := range spaces {
		failed("file space", st.fileRepo.DeleteSpace(ctx, id, s.GetId()))
	}
	failed("avatars", st.avatarRepo.DeleteWorkspace(ctx, id))
	return errors.Join(errs...)
}

// eraseWorkspace erases a deleted workspace, has this process forget its agents
// and gives back its access to Linear. Nothing can reach the agents that other
// Pods still hold: the ways in are gone, and so are the sessions of the turns
// that run.
func (h *Handlers) eraseWorkspace(ctx context.Context, id string, erase func(context.Context, string) error) error {
	revoke := func(context.Context) {}
	if h.linearAppSvcServer != nil {
		revoke = h.linearAppSvcServer.RevokerFor(ctx, id)
	}
	err := erase(ctx, id)
	if h.configRuntime != nil {
		err = errors.Join(err, h.configRuntime.ReloadRunner(ctx))
	}
	revoke(ctx)
	return err
}
