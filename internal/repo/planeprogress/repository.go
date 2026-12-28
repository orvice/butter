// Package planeprogress stores how far each Plane run has come.
package planeprogress

import (
	"context"
	"errors"
	"time"

	"go.orx.me/apps/butter/internal/runtime/plane"
)

// ErrNoEvent reports progress emitted without the event it belongs to.
var ErrNoEvent = errors.New("plane progress has no event")

// Query selects a workspace's records. Empty fields other than WorkspaceID
// match anything, and a Limit of zero returns every match.
type Query struct {
	WorkspaceID, AppID, InstallationID, RunID, ActivityID string
	Limit                                                 int
}

type Record struct {
	Key, WorkspaceID, AppID, InstallationID, RunID, ActivityID, WorkflowID, DeliveryID, State, Error string
	Sequence                                                                                         int64
	UpdatedAt                                                                                        time.Time
}

// Repository keeps the latest progress of every key of a workspace. EmitProgress
// ignores an event whose sequence is not higher than the stored one.
type Repository interface {
	plane.ProgressSink
	EnsureIndexes(ctx context.Context) error
	// List returns the matching records, most recently updated first.
	List(ctx context.Context, q Query) ([]Record, error)
}
