import { useQuery } from "@tanstack/react-query";
import { WORKSPACE_KEY } from "@/lib/constants";
import {
  type ComponentHealth_Status,
  DashboardService,
  GetActivityMetricsRequest_Range,
  GetAutomationRunTimeseriesRequest_Range,
  type ActivityEvent as PbActivityEvent,
  type ComponentHealth as PbComponentHealth,
  type AutomationRunBucket as PbAutomationRunBucket,
  type DaemonHandshake as PbDaemonHandshake,
  type GetOverviewResponse as PbGetOverviewResponse,
  type HealthSummary as PbHealthSummary,
  type OverviewCounts as PbOverviewCounts,
} from "@/gen/agents/v1/dashboard_pb";
import type {
  ActivityEvent,
  ComponentHealth,
  ComponentHealthStatus,
  AutomationRunBucket,
  DashboardRange,
  DaemonHandshake,
  GetOverviewResponse,
  HealthSummary,
  OverviewCounts,
} from "@/types/api";
import { bigintToNumber, tsToISO } from "./_proto-bridge";
import { makeClient } from "./transport";

const client = makeClient(DashboardService);

const HEALTH_STATUS_NAMES: ComponentHealthStatus[] = [
  "STATUS_UNSPECIFIED",
  "STATUS_HEALTHY",
  "STATUS_DEGRADED",
  "STATUS_DOWN",
];

const RANGE_NAMES: DashboardRange[] = [
  "RANGE_UNSPECIFIED",
  "RANGE_1D",
  "RANGE_7D",
  "RANGE_30D",
];

function healthStatusFromProto(s: ComponentHealth_Status): ComponentHealthStatus {
  return HEALTH_STATUS_NAMES[s] ?? "STATUS_UNSPECIFIED";
}

function rangeToProto(r: DashboardRange): GetAutomationRunTimeseriesRequest_Range {
  const idx = RANGE_NAMES.indexOf(r);
  return idx < 0
    ? GetAutomationRunTimeseriesRequest_Range.RANGE_UNSPECIFIED
    : (idx as GetAutomationRunTimeseriesRequest_Range);
}

function countsFromProto(c: PbOverviewCounts | undefined): OverviewCounts | undefined {
  if (!c) return undefined;
  return {
    active_agents: c.activeAgents,
    mcp_servers: c.mcpServers,
    connected_daemons: c.connectedDaemons,
    remote_agents: c.remoteAgents,
    channels: c.channels,
    automations: c.automations,
    active_sessions: c.activeSessions,
  };
}

function componentHealthFromProto(h: PbComponentHealth | undefined): ComponentHealth | undefined {
  if (!h) return undefined;
  return {
    status: healthStatusFromProto(h.status),
    detail: h.detail,
    checked_at: tsToISO(h.checkedAt),
    latency_ms: bigintToNumber(h.latencyMs),
  };
}

function healthFromProto(h: PbHealthSummary | undefined): HealthSummary | undefined {
  if (!h) return undefined;
  return {
    mongodb: componentHealthFromProto(h.mongodb),
    redis: componentHealthFromProto(h.redis),
    runner: componentHealthFromProto(h.runner),
  };
}

function handshakeFromProto(d: PbDaemonHandshake | undefined): DaemonHandshake | undefined {
  if (!d) return undefined;
  return {
    daemon_runtime_id: d.daemonRuntimeId,
    name: d.name,
    acp_runtimes: d.acpRuntimes,
    connected_at: tsToISO(d.connectedAt),
    os: d.os,
  };
}

function overviewFromProto(r: PbGetOverviewResponse): GetOverviewResponse {
  return {
    counts: countsFromProto(r.counts),
    health: healthFromProto(r.health),
    latest_daemon_handshake: handshakeFromProto(r.latestDaemonHandshake),
  };
}

function activityFromProto(e: PbActivityEvent): ActivityEvent {
  return {
    id: e.id,
    kind: e.kind,
    actor: e.actor,
    message: e.message,
    timestamp: tsToISO(e.timestamp),
  };
}

function bucketFromProto(b: PbAutomationRunBucket): AutomationRunBucket {
  return {
    start: tsToISO(b.start),
    success: b.success,
    error: b.error,
  };
}

async function getOverview(environment?: string): Promise<GetOverviewResponse> {
  const res = await client.getOverview({ environment: environment ?? "" });
  return overviewFromProto(res);
}

async function getActivityFeed(
  limit = 20,
  pageToken?: string,
): Promise<{ events?: ActivityEvent[]; next_page_token?: string }> {
  const res = await client.getActivityFeed({ limit, pageToken: pageToken ?? "" });
  return {
    events: res.events.map(activityFromProto),
    next_page_token: res.nextPageToken,
  };
}

async function getAutomationRunTimeseries(
  range: DashboardRange,
  automationName?: string,
): Promise<{ buckets?: AutomationRunBucket[] }> {
  const res = await client.getAutomationRunTimeseries({
    range: rangeToProto(range),
    automationName: automationName ?? "",
  });
  return { buckets: res.buckets.map(bucketFromProto) };
}

export function useOverview(environment?: string) {
  const workspaceId = localStorage.getItem(WORKSPACE_KEY);
  return useQuery({
    queryKey: ["dashboard", "overview", workspaceId, environment ?? ""],
    queryFn: () => getOverview(environment),
    enabled: !!workspaceId,
    refetchInterval: 30_000,
  });
}

export function useActivityFeed(limit = 20) {
  return useQuery({
    queryKey: ["dashboard", "activity", limit],
    queryFn: () => getActivityFeed(limit),
    refetchInterval: 30_000,
  });
}

export function useAutomationRunTimeseries(range: DashboardRange = "RANGE_1D", automationName?: string) {
  return useQuery({
    queryKey: ["dashboard", "automation-run-timeseries", range, automationName],
    queryFn: () => getAutomationRunTimeseries(range, automationName),
    refetchInterval: 60_000,
  });
}

export type ActivityMetrics = {
  agent_runs: number;
  agent_runs_failed: number;
  automation_runs: number;
  automation_runs_failed: number;
  window_start?: string;
  window_end?: string;
};

function activityRangeToProto(r: DashboardRange): GetActivityMetricsRequest_Range {
  switch (r) {
    case "RANGE_1D":
      return GetActivityMetricsRequest_Range.RANGE_1D;
    case "RANGE_30D":
      return GetActivityMetricsRequest_Range.RANGE_30D;
    default:
      return GetActivityMetricsRequest_Range.RANGE_7D;
  }
}

async function getActivityMetrics(range: DashboardRange): Promise<ActivityMetrics> {
  const res = await client.getActivityMetrics({ range: activityRangeToProto(range) });
  return {
    agent_runs: res.agentRuns,
    agent_runs_failed: res.agentRunsFailed,
    automation_runs: res.automationRuns,
    automation_runs_failed: res.automationRunsFailed,
    window_start: tsToISO(res.windowStart),
    window_end: tsToISO(res.windowEnd),
  };
}

export function useActivityMetrics(range: DashboardRange = "RANGE_7D") {
  const workspaceId = localStorage.getItem(WORKSPACE_KEY);
  return useQuery({
    queryKey: ["dashboard", "activity-metrics", workspaceId, range],
    queryFn: () => getActivityMetrics(range),
    enabled: !!workspaceId,
    refetchInterval: 60_000,
  });
}
