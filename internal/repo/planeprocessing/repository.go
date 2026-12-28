package planeprocessing

import (
	"context"
	"errors"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"time"
)

type Claim struct {
	Owner     string
	Revision  int64
	Fence     uint64
	ExpiresAt time.Time
}

// RunKey names the claim on one Plane run.
func RunKey(workspaceID, appID, installationID, runID string) string {
	return workspaceID + ":" + appID + ":" + installationID + ":" + runID
}

// ClaimRepository leases Plane runs to the processes that execute them.
type ClaimRepository interface {
	// Claim leases a run to owner until expiry, given workspace, app,
	// installation and run. ErrClaimConflict means the lease of another claim
	// is live. The fence grows with every claim.
	Claim(ctx context.Context, workspaceID, appID, installationID, runID, owner string, expiry time.Time) (Claim, error)
	// Renew extends a live claim, by RunKey. ErrClaimExpired means it lapsed
	// or belongs to somebody else.
	Renew(ctx context.Context, key string, claim Claim, expiry time.Time) (Claim, error)
	// Complete gives a live claim up, under the same rule as Renew.
	Complete(ctx context.Context, key string, claim Claim) error
}

var ErrNotFound = errors.New("plane processing record not found")
var ErrDuplicate = errors.New("plane processing activity already recorded")

var ErrClaimConflict = errors.New("plane processing claim conflict")
var ErrClaimExpired = errors.New("plane processing claim expired")

type Filter struct {
	WorkspaceID, AppID string
	Status             agentsv1.PlaneProcessingStatus
	Limit              int
}
type Repository interface {
	EnsureIndexes(context.Context) error
	Create(context.Context, *agentsv1.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error)
	Get(context.Context, string, string) (*agentsv1.PlaneProcessingRecord, error)
	// List returns the matching records, most recently received first. Empty
	// fields of the filter match anything.
	List(context.Context, Filter) ([]*agentsv1.PlaneProcessingRecord, error)
	// Project creates the record of an activity, or merges the new state into
	// it as MergeProjection does.
	Project(context.Context, *agentsv1.PlaneProcessingRecord) error
	FindByEvent(context.Context, *agentsv1.PlaneProcessingRecord) (*agentsv1.PlaneProcessingRecord, error)
}

// RuntimeRepository is the full store used by the Plane worker: durable
// processing records plus the fenced execution claim.
type RuntimeRepository interface {
	Repository
	ClaimRepository
}
