// Package workstation owns the shared projection, visibility and publication
// rules. Provider adapters have only read capabilities and never access storage.
package workstation

import (
	"context"
	"errors"
	"slices"
	"time"

	v1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var (
	ErrNotFound       = errors.New("work station resource not found")
	ErrConflict       = errors.New("configuration changed; reload and try again")
	ErrInvalid        = errors.New("invalid work station request")
	ErrUnsupported    = errors.New("provider profile is not supported")
	ErrPaused         = errors.New("connection is paused; an owner must test or replace its credential")
	ErrFenced         = errors.New("sync attempt lost its claim")
	ErrCleanupPending = errors.New("snapshot published; cleanup pending")
)

// Record is internal: neither it nor Credential can be serialized as an RPC.
// Config and all scope pointers share a document, so revocation and publication
// use the same CAS boundary. Item bodies are separate, immutable observations.
type Record struct {
	Source                SourceIdentity `json:"source"`
	WorkspaceID           string         `json:"workspace_id"`
	ID                    string         `json:"id"`
	Name                  string         `json:"name"`
	ExternalWorkspaceSlug string         `json:"external_workspace_slug"`
	WebBaseURL            string         `json:"web_base_url"`
	HostID                string         `json:"host_id"`
	PrincipalID           string         `json:"principal_id"`
	Revision              int64          `json:"revision"`
	Version               int64          `json:"version"`
	Epoch                 string         `json:"epoch"`
	Credential            Credential     `json:"-"`
	Paused                bool           `json:"paused"`
	RetryAfter            time.Time      `json:"retry_after"`
	ManualAfter           time.Time      `json:"manual_after"`
	Scopes                []Scope        `json:"scopes"`
}
type Credential struct {
	Ciphertext string `json:"-"`
	KeyID      string `json:"-"`
}
type Scope struct {
	Scanned         uint32       `json:"scanned_item_count"`
	SyncPhase       string       `json:"sync_phase"`
	CheckpointLag   bool         `json:"checkpoint_lag"`
	CheckpointError string       `json:"checkpoint_error"`
	ID              string       `json:"id"`
	Name            string       `json:"name"`
	Generation      string       `json:"generation"`
	Snapshot        string       `json:"snapshot"`
	Health          string       `json:"health"`
	Coverage        string       `json:"coverage"`
	Unresolved      uint32       `json:"unresolved"`
	LastSuccess     time.Time    `json:"last_success"`
	Due             time.Time    `json:"due"`
	Claim           string       `json:"claim"`
	LeaseUntil      time.Time    `json:"lease_until"`
	Hidden          bool         `json:"hidden"`
	Checkpoint      time.Time    `json:"checkpoint"`
	ScanStarted     time.Time    `json:"scan_started"`
	LastFull        time.Time    `json:"last_full"`
	ScannedItems    uint32       `json:"scanned_items"`
	Pending         *PendingScan `json:"pending,omitempty"`
}
type Fence struct {
	Token string
	Until time.Time
}

// Observation is source-qualified. Never copy body fields from a revoked source.
type Observation struct {
	WorkspaceID  string
	ConnectionID string
	ScopeID      string
	Snapshot     string
	Item         *v1.WorkStationItem
}
type Query struct {
	// Kind is a kind of item, KindChangeRequest, or empty for all of them.
	AllowedConnections                                         []string
	ID, Kind, ConnectionID, ScopeID, Status, Assignee, Keyword string
	Provider, ProjectID                                        string
	// SourceID restricts the connections to one source. The service resolves it
	// into AllowedConnections, which is all a repository looks at.
	SourceID string
	// Mine keeps the items assigned to one of these. Nil is no restriction, and
	// empty is nobody.
	Mine  []Person
	Sort  Sort
	Limit int
	// The item after which to go on, and its SortTime.
	AfterID   string
	AfterTime time.Time
	Now       time.Time
}

// KindChangeRequest is what GitHub calls a pull request and GitLab a merge
// request. Only queries have it: items keep the kind of their source.
const KindChangeRequest = "CHANGE_REQUEST"

// Kinds are the kinds of items the query asks for. Nil is all of them.
func (q Query) Kinds() []string {
	switch q.Kind {
	case "":
		return nil
	case KindChangeRequest:
		return []string{"PULL_REQUEST", "MERGE_REQUEST"}
	}
	return []string{q.Kind}
}

// validKind reports whether a caller may ask for a kind of item.
func validKind(kind string) bool {
	return slices.Contains([]string{"ISSUE", "PULL_REQUEST", "MERGE_REQUEST", KindChangeRequest}, kind)
}

// Sort is an order of items. Items of the same time are in the order of their
// IDs, in the same direction.
type Sort string

const (
	SortUpdatedDesc Sort = "UPDATED_DESC"
	SortUpdatedAsc  Sort = "UPDATED_ASC"
	SortCreatedDesc Sort = "CREATED_DESC"
	SortCreatedAsc  Sort = "CREATED_ASC"
)

func (s Sort) Valid() bool {
	return slices.Contains([]Sort{"", SortUpdatedDesc, SortUpdatedAsc, SortCreatedDesc, SortCreatedAsc}, s)
}
func (s Sort) Ascending() bool { return s == SortUpdatedAsc || s == SortCreatedAsc }
func (s Sort) ByCreated() bool { return s == SortCreatedDesc || s == SortCreatedAsc }

// SortTime is what the order compares first.
func (s Sort) SortTime(item *v1.WorkStationItem) time.Time {
	if s.ByCreated() {
		return CreatedAt(item)
	}
	return item.GetSourceUpdatedAt().AsTime()
}

// CreatedAt is when the item was created, or at least that it was there.
func CreatedAt(item *v1.WorkStationItem) time.Time {
	if item.GetSourceCreatedAt() == nil {
		return item.GetSourceUpdatedAt().AsTime()
	}
	return item.GetSourceCreatedAt().AsTime()
}

// Repository's CAS checks version and, for publication/error writes, the lease
// against database time at the write itself. Now supplies database time for
// scheduling; it cannot substitute for the CAS lease check.
type Repository interface {
	BudgetRepository
	HostRepository
	AccountRepository
	Facets(context.Context, string, Query, string, string, string, int) ([]*v1.WorkStationFilterOption, error)
	Now(context.Context) (time.Time, error)
	List(context.Context, string) ([]Record, error)
	Due(context.Context) ([]Record, error)
	Get(context.Context, string, string) (Record, error)
	Create(context.Context, Record) error
	CAS(context.Context, Record, *Record, *Fence) (bool, error)
	Stage(context.Context, []Observation) error
	Staged(context.Context, string, string, string, []string) ([]*v1.WorkStationItem, error)
	// PruneSnapshot removes one permanently superseded token, never "all except
	// current": another publisher may already be staging or publishing a successor.
	PruneSnapshot(context.Context, string, string, string, string) error
	Query(context.Context, string, Query) ([]*v1.WorkStationItem, error)
	// Count is how many items Query returns without Limit and AfterID.
	Count(context.Context, string, Query) (int, error)
	HostInUse(context.Context, string) (bool, error)
	// Collect drains expired orphan batches until empty or context cancellation.
	// References (including hidden/paused ones) and recent staging are retained.
	Collect(context.Context) error
}

type Identity struct {
	PrincipalID string
	Source      SourceIdentity
}
type Page struct {
	Scopes []Scope
	Next   string
}
type Scan struct {
	Mode       string
	Items      []*v1.WorkStationItem
	Coverage   string
	Unresolved uint32
}
type Provider interface {
	Probe(context.Context, string) (Identity, error)
	DiscoverScopes(context.Context, string, string) (Page, error)
	ResolveScope(context.Context, string, string) (Scope, error)
	Scan(context.Context, string, Scope, time.Time) (Scan, error)
}

// Failure categories contain no upstream body, URL, header or credential.
type Failure struct {
	Category   string
	RetryAfter time.Duration
}

func (f *Failure) Error() string { return f.Category }
func Classify(err error) *Failure {
	var f *Failure
	if errors.As(err, &f) {
		return f
	}
	if errors.Is(err, ErrUnsupported) {
		return &Failure{Category: "UNSUPPORTED"}
	}
	if errors.Is(err, ErrInvalid) {
		return &Failure{Category: "SCHEMA_ERROR"}
	}
	if errors.Is(err, ErrPaused) {
		return &Failure{Category: "CONFIG_ERROR"}
	}
	return &Failure{Category: "DEGRADED"}
}

// IncrementalProvider returns a fully reconciled candidate snapshot. Missing
// rows are never inferred deleted merely from a filtered incremental page.
type IncrementalProvider interface {
	ScanIncremental(context.Context, string, Scope, time.Time, []*v1.WorkStationItem) (Scan, error)
}

// PendingScan registers only completed immutable batches. A crashed/late
// attempt's unregistered batch never participates in publication.
type PendingScan struct {
	Complete   bool      `json:"complete"`
	Started    time.Time `json:"started"`
	Cursor     string    `json:"cursor"`
	Batches    []string  `json:"batches"`
	Count      uint32    `json:"count"`
	Unresolved uint32    `json:"unresolved"`
}
type ScanBatch struct {
	Items      []*v1.WorkStationItem
	Next       string
	Complete   bool
	Coverage   string
	Unresolved uint32
}
type BatchProvider interface {
	ScanBatch(context.Context, string, Scope, time.Time, string) (ScanBatch, error)
}
