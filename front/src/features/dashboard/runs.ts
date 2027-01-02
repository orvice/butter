import {
  AutomationRunStatus,
  type Automation,
  type AutomationRun,
} from '@/gen/agents/v1/automation_pb'
import type { Invocation } from '@/types/api'
import { AGUI_APP_NAME } from '@/features/agui-chat/threads'

// What Home reads out of the workspace's latest runs.

// An agent an automation runs has its session under this ADK app.
const AUTOMATION_APP_PREFIX = 'automation:'

const DAY_MS = 24 * 60 * 60 * 1000
const HOUR_MS = 60 * 60 * 1000

const startedAt = (run: Invocation) => Date.parse(run.started_at ?? '') || 0

export const isGoingOn = (run: Invocation) =>
  run.status === 'INVOCATION_STATUS_RUNNING' ||
  run.status === 'INVOCATION_STATUS_QUEUED'

export const agentNameOf = (run: Invocation) =>
  run.agent_display_name || run.agent_name || 'Agent'

/** The automation that started the run, if one did. */
export function automationOf(run: Invocation): string | null {
  return run.app_name?.startsWith(AUTOMATION_APP_PREFIX)
    ? run.app_name.slice(AUTOMATION_APP_PREFIX.length)
    : null
}

/** The user's own thread in Chat that the run belongs to, if it is one. */
export function threadOf(run: Invocation, userId: string): string | null {
  const prefix = `${AGUI_APP_NAME}-`
  return run.app_name === AGUI_APP_NAME &&
    run.user_id === userId &&
    run.session_id?.startsWith(prefix)
    ? run.session_id.slice(prefix.length)
    : null
}

/**
 * The last run of each agent that failed in the last day. A later run that
 * went well, or goes on, settles a failure; a stopped one says nothing. What
 * an automation runs is left out: the automation reports that itself.
 */
export function failedAgents(
  runs: readonly Invocation[],
  now: number
): Invocation[] {
  const latest = new Map<string, Invocation>()
  for (const run of runs) {
    if (automationOf(run) || run.status === 'INVOCATION_STATUS_CANCELLED') {
      continue
    }
    const agent = run.agent_id || run.agent_name
    const known = latest.get(agent)
    if (!known || startedAt(run) > startedAt(known)) latest.set(agent, run)
  }
  return [...latest.values()].filter(
    (run) =>
      run.status === 'INVOCATION_STATUS_FAILED' && now - startedAt(run) < DAY_MS
  )
}

const runSeconds = (run: AutomationRun) => Number(run.startedAt?.seconds ?? 0)

/** The automation runs that wait for an answer. */
export function waitingRuns(runs: readonly AutomationRun[]): AutomationRun[] {
  return runs.filter((r) => r.status === AutomationRunStatus.WAITING_INPUT)
}

/**
 * The last run of each automation if it failed. A skipped or cancelled run
 * says nothing. Automations that are off or gone need nobody.
 */
export function failedAutomations(
  runs: readonly AutomationRun[],
  automations: readonly Automation[]
): AutomationRun[] {
  const enabled = new Set(
    automations.filter((a) => a.enabled).map((a) => a.name)
  )
  const latest = new Map<string, AutomationRun>()
  for (const run of runs) {
    if (
      !enabled.has(run.automationName) ||
      run.status === AutomationRunStatus.SKIPPED ||
      run.status === AutomationRunStatus.CANCELLED
    ) {
      continue
    }
    const known = latest.get(run.automationName)
    if (!known || runSeconds(run) > runSeconds(known)) {
      latest.set(run.automationName, run)
    }
  }
  return [...latest.values()].filter(
    (r) => r.status === AutomationRunStatus.FAILED
  )
}

export interface Hour {
  start: number
  runs: number
  failed: number
}

/**
 * The runs of each of the last 24 hours, the current one last. When there are
 * more runs than were read (complete is false), the hours before the oldest
 * whole one are left out instead of shown too low.
 */
export function runsByHour(
  runs: readonly Invocation[],
  complete: boolean,
  now: number
): Hour[] {
  const current = new Date(now).setMinutes(0, 0, 0)
  let first = current - 23 * HOUR_MS
  if (!complete && runs.length > 0) {
    const oldest = Math.min(...runs.map(startedAt))
    const whole = new Date(oldest).setMinutes(0, 0, 0) + HOUR_MS
    first = Math.min(Math.max(first, whole), current)
  }
  const count = Math.round((current - first) / HOUR_MS) + 1
  const hours = Array.from({ length: count }, (_, i) => ({
    start: first + i * HOUR_MS,
    runs: 0,
    failed: 0,
  }))
  for (const run of runs) {
    const hour = hours[Math.floor((startedAt(run) - first) / HOUR_MS)]
    if (!hour) continue
    hour.runs += 1
    if (run.status === 'INVOCATION_STATUS_FAILED') hour.failed += 1
  }
  return hours
}

/** How long ago time was, in a few characters. */
export function ago(time: number, now: number): string {
  const minutes = Math.floor(Math.max(0, now - time) / 60_000)
  if (minutes < 1) return 'now'
  if (minutes < 60) return `${minutes}m`
  const hours = Math.floor(minutes / 60)
  return hours < 24 ? `${hours}h` : `${Math.floor(hours / 24)}d`
}
