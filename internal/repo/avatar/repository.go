// Package avatar stores the pictures of users and the icons of agents. They are
// public, and a client uploads one before it saves the user or the agent that shows
// it, which may not exist yet. So a picture cannot be refused for belonging to
// nothing. Instead only so many that nothing shows are kept.
package avatar

import (
	"context"
	"errors"
	"path"
	"strings"
)

// UnusedKept is how many pictures of an owner are kept that nothing shows, the new
// one included. They are for forms that are not saved yet.
const UnusedKept = 10

// ErrNoBucket is the error when there is no bucket for pictures.
var ErrNoBucket = errors.New("avatar: there is no bucket for static files")

// Owner is whose pictures are counted together: a workspace for the icons of its
// agents, or a user.
type Owner struct{ WorkspaceID, UserID string }

// Picture is an object to store. The last element of its key must be unique.
type Picture struct {
	Key, ContentType string
	Data             []byte
}

// Repository stores pictures and the record of them.
type Repository interface {
	// Store stores a picture. Of those the owner has already, it has the ones
	// deleted that Surplus names. inUse are the addresses that the user or the
	// agents of the workspace show.
	Store(ctx context.Context, owner Owner, picture Picture, inUse []string) error

	// DeleteWorkspace has the icons of a workspace deleted.
	DeleteWorkspace(ctx context.Context, workspaceID string) error
}

// Surplus returns which of an owner's pictures are not needed: those that none of the
// addresses in use leads to, except for the UnusedKept newest. keys are in order, the
// newest first. Every address leads to one picture at most, so there are never more
// than the addresses and UnusedKept together.
func Surplus(keys, inUse []string) []string {
	used := make(map[string]bool, len(inUse))
	for _, address := range inUse {
		address, _, _ = strings.Cut(address, "#")
		address, _, _ = strings.Cut(address, "?")
		used[path.Base(address)] = true
	}
	var surplus []string
	unused := 0
	for _, key := range keys {
		if used[path.Base(key)] {
			continue
		}
		if unused++; unused > UnusedKept {
			surplus = append(surplus, key)
		}
	}
	return surplus
}
