import { useMemo, useSyncExternalStore } from 'react'
import type { AutomationRun } from '@/gen/agents/v1/automation_pb'
import type {
  ComponentHealthStatus,
  Invocation,
  MCPOAuthConnectionState,
} from '@/types/api'
import { useAgentInvocations } from '@/api/agents'
import { useAutomationRuns, useAutomations } from '@/api/automations'
import { useOverview } from '@/api/dashboard'
import { useMCPServerOAuthStatuses, useMCPServers } from '@/api/mcp-servers'
import { useWorkspace } from '@/context/workspace-provider'
import { useAuth } from '@/hooks/use-auth'
import { failedAgents, failedAutomations, waitingRuns } from './runs'

// NeedsYouItem is something that stays as it is until a person acts.
export type NeedsYouItem =
  | { kind: 'waiting'; id: string; run: AutomationRun }
  | { kind: 'automation-failed'; id: string; run: AutomationRun }
  | { kind: 'agent-failed'; id: string; run: Invocation }
  | { kind: 'sign-in'; id: string; server: string }
  | { kind: 'system'; id: string; part: string; down: boolean; detail?: string }

const RUNS_READ = 100
const POLL_MS = 30_000
// The sidebar asks on every page, and a failure shows where the data would be.
const QUIET = { quiet: true }

const SIGN_IN_AGAIN: ReadonlySet<MCPOAuthConnectionState | undefined> = new Set(
  ['MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED']
)

/** The workspace's latest agent runs, as far as the user may see them. */
export function useLatestRuns() {
  const { selectedWorkspaceId } = useWorkspace()
  return useAgentInvocations(
    { page_size: RUNS_READ },
    { enabled: !!selectedWorkspaceId, refetchInterval: POLL_MS, meta: QUIET }
  )
}

/** How the deployment does. Only global admins may ask. */
export function useSystemHealth() {
  const { isAdmin } = useAuth()
  return useOverview('production', { enabled: isAdmin, meta: QUIET })
}

// The time, which moves on every half minute and not with every render.
const TICK_MS = 30_000
const tick = () => Math.floor(Date.now() / TICK_MS) * TICK_MS
export function useNow(): number {
  return useSyncExternalStore((changed) => {
    const timer = setInterval(changed, TICK_MS)
    return () => clearInterval(timer)
  }, tick)
}

/**
 * What needs the user in this workspace, the most pressing first. Questions
 * that agents ask in Chat are not among them: no list of those exists.
 */
export function useNeedsYou() {
  const { selectedWorkspaceId } = useWorkspace()
  const on = { enabled: !!selectedWorkspaceId, meta: QUIET }
  const agentRuns = useLatestRuns()
  const automationRuns = useAutomationRuns(undefined, RUNS_READ, {
    ...on,
    refetchInterval: POLL_MS,
  })
  const automations = useAutomations(on)
  const servers = useMCPServers(on)
  const overview = useSystemHealth()
  const now = useNow()

  const oauthServers = useMemo(
    () =>
      (servers.data?.mcp_servers ?? []).filter(
        (s) => s.id && s.auth?.type === 'MCP_SERVER_AUTH_TYPE_OAUTH2'
      ),
    [servers.data]
  )
  const connections = useMCPServerOAuthStatuses(
    oauthServers.map((s) => s.id ?? ''),
    QUIET
  )

  const items = useMemo((): NeedsYouItem[] => {
    const health = overview.data?.health
    const parts: Array<[string, ComponentHealthStatus?, string?]> = [
      ['Database', health?.mongodb?.status, health?.mongodb?.detail],
      ['Cache', health?.redis?.status, health?.redis?.detail],
      ['Runner', health?.runner?.status, health?.runner?.detail],
    ]
    const runs = automationRuns.data ?? []
    return [
      ...parts
        .filter(([, s]) => s === 'STATUS_DOWN' || s === 'STATUS_DEGRADED')
        .map(([part, status, detail]) => ({
          kind: 'system' as const,
          id: `system-${part}`,
          part,
          down: status === 'STATUS_DOWN',
          detail,
        })),
      ...waitingRuns(runs).map((run) => ({
        kind: 'waiting' as const,
        id: run.id,
        run,
      })),
      ...failedAutomations(runs, automations.data ?? []).map((run) => ({
        kind: 'automation-failed' as const,
        id: run.id,
        run,
      })),
      ...failedAgents(agentRuns.data?.invocations ?? [], now).map((run) => ({
        kind: 'agent-failed' as const,
        id: run.id,
        run,
      })),
      ...oauthServers
        .filter((s) => SIGN_IN_AGAIN.has(connections.get(s.id ?? '')))
        .map((s) => ({
          kind: 'sign-in' as const,
          id: `sign-in-${s.id}`,
          server: s.name,
        })),
    ]
  }, [
    overview.data,
    automationRuns.data,
    automations.data,
    agentRuns.data,
    oauthServers,
    connections,
    now,
  ])

  const sources = [
    { name: 'agent runs', query: agentRuns },
    { name: 'automation runs', query: automationRuns },
    { name: 'automations', query: automations },
  ]
  const failed = sources.filter((s) => s.query.isError)
  return {
    items,
    isLoading: sources.some((s) => s.query.isLoading),
    // What could not be read, so that "nothing" is not said too soon.
    unread: failed.map((s) => s.name),
    retry: () => failed.forEach((s) => void s.query.refetch()),
  }
}
