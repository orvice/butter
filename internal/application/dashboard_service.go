package application

import (
	"context"
	"errors"
	"time"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"
	"github.com/redis/go-redis/v9"

	"go.orx.me/apps/butter/internal/repo/auth"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	"go.orx.me/apps/butter/internal/repo/invocation"
	"go.orx.me/apps/butter/internal/runtime/automation"
	"go.orx.me/apps/butter/internal/runtime/daemon"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// DashboardServiceServer aggregates read-only metrics for the dashboard
// Overview screen.
type DashboardServiceServer struct {
	store             DashboardConfigStore
	automationRepo    automation.DefinitionRepo
	daemonReg         *daemon.Registry
	storageProbe      StorageProbe
	rdb               *redis.Client
	runnerReady       func() bool
	invRepo           invocation.Repository
	automationRunRepo automation.RunRepo
	sessionCount      func(ctx context.Context) (int64, error)
}

// DashboardConfigStore is the union of config repository interfaces required
// for dashboard counts. The dashboard tallies entities across every workspace.
type DashboardConfigStore interface {
	configrepo.AgentRepository
	configrepo.MCPServerRepository
	configrepo.RemoteAgentRepository
	configrepo.ChannelRepository
	ListAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.Agent, error)
	ListMCPServersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.MCPServer, error)
	ListRemoteAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.RemoteAgent, error)
	ListChannelsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.AgentChannel, error)
}

func NewDashboardServiceServer(store DashboardConfigStore, daemonReg *daemon.Registry) *DashboardServiceServer {
	return &DashboardServiceServer{
		store:     store,
		daemonReg: daemonReg,
	}
}

// StorageProbe checks the database behind the storage backend.
type StorageProbe interface {
	// Name is the database's name, shown when it is healthy.
	Name() string
	Ping(ctx context.Context) error
}

// SetStorageProbe wires the database liveness probe. Without one, as on the
// memory backend, the database's status is unspecified.
func (s *DashboardServiceServer) SetStorageProbe(probe StorageProbe) { s.storageProbe = probe }

// SetRedis wires the Redis client used for liveness probes.
func (s *DashboardServiceServer) SetRedis(rdb *redis.Client) { s.rdb = rdb }

// SetRunnerReady wires a callback returning whether the runner service has
// finished bootstrap. The callback may be nil before wiring.
func (s *DashboardServiceServer) SetRunnerReady(ready func() bool) { s.runnerReady = ready }

// SetAutomationRepo wires the automation definition repository for the
// automations count.
func (s *DashboardServiceServer) SetAutomationRepo(repo automation.DefinitionRepo) {
	s.automationRepo = repo
}

// SetSessionCounter wires a callable that returns the total number of ADK
// sessions for the overview counts.
func (s *DashboardServiceServer) SetSessionCounter(fn func(ctx context.Context) (int64, error)) {
	s.sessionCount = fn
}

// SetInvocationRepo wires the invocation repository used by GetActivityFeed.
func (s *DashboardServiceServer) SetInvocationRepo(repo invocation.Repository) { s.invRepo = repo }

// SetAutomationRunRepo wires the automation run repository used for the
// run timeseries and activity metrics.
func (s *DashboardServiceServer) SetAutomationRunRepo(repo automation.RunRepo) {
	s.automationRunRepo = repo
}

func (s *DashboardServiceServer) GetAutomationRunTimeseries(ctx context.Context, req *connect.Request[agentsv1.GetAutomationRunTimeseriesRequest]) (*connect.Response[agentsv1.GetAutomationRunTimeseriesResponse], error) {
	if err := requireDashboardAccess(ctx); err != nil {
		return nil, err
	}
	if s.automationRunRepo == nil {
		return connect.NewResponse(&agentsv1.GetAutomationRunTimeseriesResponse{}), nil
	}

	end := time.Now().UTC()
	var bucketSize time.Duration
	var span time.Duration
	switch req.Msg.GetRange() {
	case agentsv1.GetAutomationRunTimeseriesRequest_RANGE_7D:
		span = 7 * 24 * time.Hour
		bucketSize = 24 * time.Hour
	case agentsv1.GetAutomationRunTimeseriesRequest_RANGE_30D:
		span = 30 * 24 * time.Hour
		bucketSize = 24 * time.Hour
	default: // RANGE_1D and unspecified
		span = 24 * time.Hour
		bucketSize = time.Hour
	}
	start := end.Add(-span).Truncate(bucketSize)
	end = end.Truncate(bucketSize).Add(bucketSize)

	runs, err := s.automationRunRepo.ListByTimeRange(ctx, "", req.Msg.GetAutomationName(), start, end)
	if err != nil {
		log.FromContext(ctx).Error("dashboard automation timeseries failed", "automation", req.Msg.GetAutomationName(), "err", err)
		return nil, connectx.InternalWith(err)
	}

	bucketCount := int(end.Sub(start) / bucketSize)
	buckets := make([]*agentsv1.AutomationRunBucket, bucketCount)
	for i := 0; i < bucketCount; i++ {
		buckets[i] = &agentsv1.AutomationRunBucket{
			Start: timestamppb.New(start.Add(time.Duration(i) * bucketSize)),
		}
	}

	for _, run := range runs {
		t := run.GetStartedAt().AsTime()
		idx := int(t.Sub(start) / bucketSize)
		if idx < 0 || idx >= bucketCount {
			continue
		}
		switch run.GetStatus() {
		case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED:
			buckets[idx].Error++
		case agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_SKIPPED:
			// A skip is not an outcome of the automation itself.
		default:
			buckets[idx].Success++
		}
	}

	return connect.NewResponse(&agentsv1.GetAutomationRunTimeseriesResponse{Buckets: buckets}), nil
}

func (s *DashboardServiceServer) GetActivityMetrics(ctx context.Context, req *connect.Request[agentsv1.GetActivityMetricsRequest]) (*connect.Response[agentsv1.GetActivityMetricsResponse], error) {
	if err := requireDashboardAccess(ctx); err != nil {
		return nil, err
	}

	end := time.Now().UTC()
	var span time.Duration
	switch req.Msg.GetRange() {
	case agentsv1.GetActivityMetricsRequest_RANGE_1D:
		span = 24 * time.Hour
	case agentsv1.GetActivityMetricsRequest_RANGE_30D:
		span = 30 * 24 * time.Hour
	default: // RANGE_7D and unspecified
		span = 7 * 24 * time.Hour
	}
	start := end.Add(-span)

	resp := &agentsv1.GetActivityMetricsResponse{
		WindowStart: timestamppb.New(start),
		WindowEnd:   timestamppb.New(end),
	}

	if s.invRepo != nil {
		total, failed, err := s.invRepo.CountByTimeRange(ctx, start, end)
		if err != nil {
			log.FromContext(ctx).Error("dashboard activity metrics: invocation count failed", "err", err)
			return nil, connectx.InternalWith(err)
		}
		resp.AgentRuns = int32(total)
		resp.AgentRunsFailed = int32(failed)
	}

	if s.automationRunRepo != nil {
		runs, err := s.automationRunRepo.ListByTimeRange(ctx, "", "", start, end)
		if err != nil {
			log.FromContext(ctx).Error("dashboard activity metrics: automation run list failed", "err", err)
			return nil, connectx.InternalWith(err)
		}
		var failed int32
		for _, r := range runs {
			if r.GetStatus() == agentsv1.AutomationRunStatus_AUTOMATION_RUN_STATUS_FAILED {
				failed++
			}
		}
		resp.AutomationRuns = int32(len(runs))
		resp.AutomationRunsFailed = failed
	}

	return connect.NewResponse(resp), nil
}

func (s *DashboardServiceServer) GetActivityFeed(ctx context.Context, req *connect.Request[agentsv1.GetActivityFeedRequest]) (*connect.Response[agentsv1.GetActivityFeedResponse], error) {
	if err := requireDashboardAccess(ctx); err != nil {
		return nil, err
	}
	if s.invRepo == nil {
		return connect.NewResponse(&agentsv1.GetActivityFeedResponse{}), nil
	}
	limit := req.Msg.GetLimit()
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	invs, next, err := s.invRepo.ListRecent(ctx, limit, req.Msg.GetPageToken())
	if err != nil {
		log.FromContext(ctx).Error("dashboard activity feed failed", "limit", limit, "err", err)
		return nil, connectx.InternalWith(err)
	}
	events := make([]*agentsv1.ActivityEvent, 0, len(invs))
	for _, inv := range invs {
		events = append(events, invocationToActivity(inv))
	}
	return connect.NewResponse(&agentsv1.GetActivityFeedResponse{Events: events, NextPageToken: next}), nil
}

func invocationToActivity(inv *agentsv1.Invocation) *agentsv1.ActivityEvent {
	ts := inv.GetFinishedAt()
	if ts == nil {
		ts = inv.GetStartedAt()
	}
	kind := "invocation"
	msg := inv.GetInput()
	switch inv.GetStatus() {
	case agentsv1.InvocationStatus_INVOCATION_STATUS_SUCCEEDED:
		kind = "execution_completed"
	case agentsv1.InvocationStatus_INVOCATION_STATUS_FAILED:
		kind = "error"
		if inv.GetError() != "" {
			msg = inv.GetError()
		}
	case agentsv1.InvocationStatus_INVOCATION_STATUS_CANCELLED:
		kind = "execution_cancelled"
	}
	return &agentsv1.ActivityEvent{
		Id:        inv.GetId(),
		Kind:      kind,
		Actor:     inv.GetAgentName(),
		Message:   msg,
		Timestamp: ts,
	}
}

func (s *DashboardServiceServer) GetOverview(ctx context.Context, _ *connect.Request[agentsv1.GetOverviewRequest]) (*connect.Response[agentsv1.GetOverviewResponse], error) {
	if err := requireDashboardAccess(ctx); err != nil {
		return nil, err
	}
	counts, err := s.counts(ctx)
	if err != nil {
		return nil, toConnectError(err)
	}
	health := s.health(ctx)
	latest := s.latestHandshake()
	return connect.NewResponse(&agentsv1.GetOverviewResponse{
		Counts:                counts,
		Health:                health,
		LatestDaemonHandshake: latest,
	}), nil
}

func (s *DashboardServiceServer) counts(ctx context.Context) (*agentsv1.OverviewCounts, error) {
	agents, err := s.store.ListAgentsAcrossWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	mcp, err := s.store.ListMCPServersAcrossWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	remote, err := s.store.ListRemoteAgentsAcrossWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	channels, err := s.store.ListChannelsAcrossWorkspaces(ctx)
	if err != nil {
		return nil, err
	}

	out := &agentsv1.OverviewCounts{
		ActiveAgents: int32(len(agents)),
		McpServers:   int32(len(mcp)),
		RemoteAgents: int32(len(remote)),
		Channels:     int32(len(channels)),
	}
	if s.daemonReg != nil {
		out.ConnectedDaemons = int32(len(s.daemonReg.ListConnected("")))
	}
	if s.automationRepo != nil {
		automations, err := s.automationRepo.ListAll(ctx)
		if err == nil {
			out.Automations = int32(len(automations))
		}
	}
	if s.sessionCount != nil {
		if n, err := s.sessionCount(ctx); err == nil {
			out.ActiveSessions = int32(n)
		}
	}
	return out, nil
}

func (s *DashboardServiceServer) health(ctx context.Context) *agentsv1.HealthSummary {
	return &agentsv1.HealthSummary{
		Mongodb: s.checkStorage(ctx),
		Redis:   s.checkRedis(ctx),
		Runner:  s.checkRunner(),
	}
}

func (s *DashboardServiceServer) checkStorage(ctx context.Context) *agentsv1.ComponentHealth {
	if s.storageProbe == nil {
		return &agentsv1.ComponentHealth{
			Status: agentsv1.ComponentHealth_STATUS_UNSPECIFIED,
			Detail: "the storage backend has no database",
		}
	}
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	start := time.Now()
	err := s.storageProbe.Ping(pingCtx)
	latency := time.Since(start).Milliseconds()
	now := timestamppb.New(time.Now().UTC())
	if err != nil {
		log.FromContext(ctx).Warn("storage health probe failed", "latency_ms", latency, "err", err)
		return &agentsv1.ComponentHealth{
			Status:    agentsv1.ComponentHealth_STATUS_DOWN,
			Detail:    err.Error(),
			CheckedAt: now,
			LatencyMs: latency,
		}
	}
	return &agentsv1.ComponentHealth{
		Status:    agentsv1.ComponentHealth_STATUS_HEALTHY,
		Detail:    s.storageProbe.Name(),
		CheckedAt: now,
		LatencyMs: latency,
	}
}

func (s *DashboardServiceServer) checkRedis(ctx context.Context) *agentsv1.ComponentHealth {
	if s.rdb == nil {
		return &agentsv1.ComponentHealth{
			Status: agentsv1.ComponentHealth_STATUS_UNSPECIFIED,
			Detail: "redis client not wired",
		}
	}
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	start := time.Now()
	_, err := s.rdb.Ping(pingCtx).Result()
	latency := time.Since(start).Milliseconds()
	now := timestamppb.New(time.Now().UTC())
	if err != nil {
		log.FromContext(ctx).Warn("redis health probe failed", "latency_ms", latency, "err", err)
		return &agentsv1.ComponentHealth{
			Status:    agentsv1.ComponentHealth_STATUS_DEGRADED,
			Detail:    err.Error(),
			CheckedAt: now,
			LatencyMs: latency,
		}
	}
	return &agentsv1.ComponentHealth{
		Status:    agentsv1.ComponentHealth_STATUS_HEALTHY,
		CheckedAt: now,
		LatencyMs: latency,
	}
}

func (s *DashboardServiceServer) checkRunner() *agentsv1.ComponentHealth {
	now := timestamppb.New(time.Now().UTC())
	if s.runnerReady == nil {
		return &agentsv1.ComponentHealth{
			Status:    agentsv1.ComponentHealth_STATUS_UNSPECIFIED,
			Detail:    "runner readiness probe not wired",
			CheckedAt: now,
		}
	}
	if !s.runnerReady() {
		return &agentsv1.ComponentHealth{
			Status:    agentsv1.ComponentHealth_STATUS_DOWN,
			Detail:    "runner service not initialized",
			CheckedAt: now,
		}
	}
	return &agentsv1.ComponentHealth{Status: agentsv1.ComponentHealth_STATUS_HEALTHY, CheckedAt: now}
}

func (s *DashboardServiceServer) latestHandshake() *agentsv1.DaemonHandshake {
	if s.daemonReg == nil {
		return nil
	}
	conns := s.daemonReg.ListConnections("")
	if len(conns) == 0 {
		return nil
	}
	latest := conns[0]
	for _, c := range conns[1:] {
		if c.ConnectedAt.After(latest.ConnectedAt) {
			latest = c
		}
	}
	return &agentsv1.DaemonHandshake{
		DaemonRuntimeId: latest.Info.GetDaemonRuntimeId(),
		Name:            latest.Info.GetName(),
		AcpRuntimes:     latest.Info.GetAcpRuntimes(),
		ConnectedAt:     timestamppb.New(latest.ConnectedAt),
		Os:              latest.Info.GetOs(),
	}
}

// requireDashboardAccess rejects callers that aren't admin-equivalent. The
// dashboard aggregates data across every workspace (counts, activity feed,
// automation timeseries) and must not be exposed to ordinary tenant members.
func requireDashboardAccess(ctx context.Context) error {
	if auth.IsAdmin(ctx) {
		return nil
	}
	return connect.NewError(connect.CodePermissionDenied, errors.New("dashboard access requires admin role"))
}
