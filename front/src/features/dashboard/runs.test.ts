import {
  AutomationRunSchema,
  AutomationRunStatus,
  AutomationSchema,
} from '@/gen/agents/v1/automation_pb'
import type { Invocation, InvocationStatus } from '@/types/api'
import { create } from '@bufbuild/protobuf'
import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import { describe, expect, it } from 'vitest'
import {
  ago,
  automationOf,
  failedAgents,
  failedAutomations,
  isGoingOn,
  runsByHour,
  threadOf,
  waitingRuns,
} from './runs'

const NOW = new Date(2027, 0, 3, 14, 20).getTime()
const MINUTE = 60_000

let ids = 0
const run = (
  agent: string,
  status: string,
  minutesAgo: number,
  rest: Partial<Invocation> = {}
): Invocation => ({
  id: `inv-${++ids}`,
  agent_name: agent,
  agent_id: agent,
  status: `INVOCATION_STATUS_${status}` as InvocationStatus,
  started_at: new Date(NOW - minutesAgo * MINUTE).toISOString(),
  ...rest,
})

describe('what goes on', () => {
  it('is what runs or is queued, not what was stopped', () => {
    expect(isGoingOn(run('a', 'RUNNING', 1))).toBe(true)
    expect(isGoingOn(run('a', 'QUEUED', 1))).toBe(true)
    expect(isGoingOn(run('a', 'CANCELLED', 1))).toBe(false)
  })
})

describe('failedAgents', () => {
  const failed = (runs: Invocation[]) =>
    failedAgents(runs, NOW).map((r) => r.agent_name)

  it('names an agent once, by its last run', () => {
    const last = run('a', 'FAILED', 5)
    expect(failedAgents([run('a', 'FAILED', 9), last], NOW)).toEqual([last])
  })

  it('is settled by a later run that went well or goes on', () => {
    expect(failed([run('a', 'SUCCEEDED', 1), run('a', 'FAILED', 5)])).toEqual(
      []
    )
    expect(failed([run('a', 'FAILED', 5), run('a', 'RUNNING', 1)])).toEqual([])
    expect(failed([run('a', 'SUCCEEDED', 9), run('a', 'FAILED', 5)])).toEqual([
      'a',
    ])
  })

  it('is not settled by a stopped run', () => {
    expect(failed([run('a', 'CANCELLED', 1), run('a', 'FAILED', 5)])).toEqual([
      'a',
    ])
  })

  it('leaves out old failures and what an automation ran', () => {
    expect(
      failed([
        run('a', 'FAILED', 25 * 60),
        run('b', 'FAILED', 5, { app_name: 'automation:nightly' }),
      ])
    ).toEqual([])
  })
})

describe('automation runs', () => {
  const automation = (name: string, enabled = true) =>
    create(AutomationSchema, { name, enabled })
  const runOf = (
    automationName: string,
    status: AutomationRunStatus,
    minutesAgo: number
  ) =>
    create(AutomationRunSchema, {
      id: `${automationName}-${minutesAgo}`,
      automationName,
      status,
      startedAt: timestampFromMs(NOW - minutesAgo * MINUTE),
    })
  const { FAILED, RUNNING, SKIPPED, SUCCEEDED, WAITING_INPUT } =
    AutomationRunStatus

  it('fail until the next run, unless that was skipped', () => {
    const ids = (runs: ReturnType<typeof runOf>[]) =>
      failedAutomations(runs, [automation('a')]).map((r) => r.id)
    expect(ids([runOf('a', FAILED, 5), runOf('a', FAILED, 9)])).toEqual(['a-5'])
    expect(ids([runOf('a', SKIPPED, 1), runOf('a', FAILED, 5)])).toEqual([
      'a-5',
    ])
    expect(ids([runOf('a', RUNNING, 1), runOf('a', FAILED, 5)])).toEqual([])
    expect(ids([runOf('a', SUCCEEDED, 1), runOf('a', FAILED, 5)])).toEqual([])
  })

  it('of an automation that is off or gone need nobody', () => {
    expect(
      failedAutomations(
        [runOf('off', FAILED, 5), runOf('gone', FAILED, 5)],
        [automation('off', false)]
      )
    ).toEqual([])
  })

  it('that wait are all listed', () => {
    const waiting = runOf('a', WAITING_INPUT, 9)
    expect(waitingRuns([runOf('a', SUCCEEDED, 1), waiting])).toEqual([waiting])
  })
})

describe('runsByHour', () => {
  it('counts 24 hours, the current one last', () => {
    const hours = runsByHour(
      [
        run('a', 'SUCCEEDED', 1),
        run('a', 'FAILED', 19),
        run('a', 'FAILED', 21),
        run('a', 'SUCCEEDED', 60 * 23 + 21),
      ],
      true,
      NOW
    )
    expect(hours).toHaveLength(24)
    expect(hours[23]).toMatchObject({ runs: 2, failed: 1 })
    expect(hours[22]).toMatchObject({ runs: 1, failed: 1 })
    expect(hours.reduce((n, h) => n + h.runs, 0)).toBe(3)
  })

  it('shows only whole hours when there are more runs than were read', () => {
    const some = [run('a', 'SUCCEEDED', 1), run('a', 'SUCCEEDED', 150)]
    // The oldest started at 11:50, so 12:00 is the first whole hour.
    expect(runsByHour(some, false, NOW)).toHaveLength(3)
    expect(runsByHour([run('a', 'RUNNING', 3)], false, NOW)).toHaveLength(1)
  })
})

it('a run leads to its automation or to the user’s own thread', () => {
  const chat = { app_name: 'agui', user_id: 'me', session_id: 'agui-t1' }
  expect(threadOf(run('a', 'RUNNING', 1, chat), 'me')).toBe('t1')
  expect(threadOf(run('a', 'RUNNING', 1, chat), 'you')).toBeNull()
  expect(
    automationOf(run('a', 'RUNNING', 1, { app_name: 'automation:nightly' }))
  ).toBe('nightly')
  expect(automationOf(run('a', 'RUNNING', 1, chat))).toBeNull()
})

it('ago is short', () => {
  expect(
    [0, 5, 90, 3000].map((minutes) => ago(NOW - minutes * MINUTE, NOW))
  ).toEqual(['now', '5m', '1h', '2d'])
})
