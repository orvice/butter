import {
  WorkStationAccountSchema,
  WorkStationConnectionSchema,
  WorkStationItemSchema,
  WorkStationScopeSchema,
  type WorkStationConnection,
} from '@/gen/agents/v1/workstation_pb'
import { create, type MessageInitShape } from '@bufbuild/protobuf'
import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError } from '@connectrpc/connect'
import { describe, expect, it } from 'vitest'
import {
  connectionState,
  countLabel,
  errorText,
  initials,
  inKind,
  isApprovedLink,
  isNumbered,
  itemStatus,
  kindWords,
  missingAccounts,
  personId,
  personName,
  problems,
  refreshSummary,
  scopeState,
  sourceName,
  statusOptions,
  syncSummary,
  timeAgo,
  type Kind,
} from './labels'

const now = new Date(2027, 0, 2, 12).getTime()
const ago = (minutes: number) =>
  timestampFromDate(new Date(now - minutes * 60_000))

type Init = Partial<Omit<WorkStationConnection, 'scopes' | `$${string}`>> & {
  scopes?: MessageInitShape<typeof WorkStationScopeSchema>[]
}
const connection = ({ scopes = [], ...init }: Init = {}) =>
  create(WorkStationConnectionSchema, {
    scopes: scopes.map((scope) => create(WorkStationScopeSchema, scope)),
    id: 'c1',
    name: 'Engineering',
    provider: 'github',
    credentialSet: true,
    ...init,
  })
const healthy = (name = 'org/repo') => ({
  id: name,
  name,
  initialized: true,
  health: 'HEALTHY',
  lastSuccessAt: ago(4),
})

describe('people', () => {
  it('drops the external ID', () => {
    expect(personName('583231:octocat')).toBe('octocat')
    expect(personName('a-b-c:Ana: on call')).toBe('Ana: on call')
    expect(personId('a-b-c:Ana: on call')).toBe('a-b-c')
    expect(personId('')).toBe('')
  })
  it('keeps what has no name', () => {
    expect(personName('octocat')).toBe('octocat')
    expect(personName('583231:')).toBe('583231:')
  })
  it('makes initials from one or two words', () => {
    expect(initials('Bob Chen')).toBe('BC')
    expect(initials('octo-cat')).toBe('OC')
    expect(initials('octocat')).toBe('OC')
    expect(initials('李雷')).toBe('李雷')
    expect(initials('')).toBe('?')
  })
})

describe('statuses', () => {
  it('offers open once for pull requests', () => {
    const labels = statusOptions('CHANGE_REQUEST').map((option) => option.label)
    expect(labels).toEqual(['Open', 'All', 'Merged', 'Closed', 'Other'])
  })
  it('names a status it does not know as its source does', () => {
    expect(itemStatus({ status: 'OTHER', rawState: 'Triage' })).toBe('Triage')
    expect(itemStatus({ status: 'IN_PROGRESS', rawState: 'Doing' })).toBe(
      'In progress'
    )
  })
})

describe('kindWords', () => {
  const change = (...providers: string[]) =>
    kindWords('CHANGE_REQUEST', providers)
  it('goes by the name the connected platforms have', () => {
    expect(change('github', 'linear').tab).toBe('Pull requests')
    expect(change('gitlab', 'linear').tab).toBe('Merge requests')
    expect(change('gitlab', 'github').tab).toBe('Pull & merge requests')
    expect(change().tab).toBe('Pull requests')
    expect(kindWords('ISSUE', ['github', 'gitlab']).tab).toBe('Issues')
  })
  it('counts in them', () => {
    expect(countLabel(kindWords('ISSUE', []), 1)).toBe('1 issue')
    expect(countLabel(change('github'), 0)).toBe('0 pull requests')
    expect(countLabel(change('gitlab'), 1)).toBe('1 merge request')
    expect(countLabel(change('github', 'gitlab'), 1204)).toBe('1,204 requests')
  })
})

describe('kinds', () => {
  it('has both kinds of change requests in one list', () => {
    const inList = (kind: Kind) =>
      ['ISSUE', 'PULL_REQUEST', 'MERGE_REQUEST'].filter((item) =>
        inKind(item, kind)
      )
    expect(inList('ISSUE')).toEqual(['ISSUE'])
    expect(inList('CHANGE_REQUEST')).toEqual(['PULL_REQUEST', 'MERGE_REQUEST'])
  })
  it('knows the numbers that need their repository', () => {
    expect(['#1', '!1', 'KON-1', 'OPS-7'].map(isNumbered)).toEqual([
      true,
      true,
      false,
      false,
    ])
  })
})

describe('accounts', () => {
  const account = (init: MessageInitShape<typeof WorkStationAccountSchema>) =>
    create(WorkStationAccountSchema, {
      sourceId: 's',
      provider: 'github',
      instanceUrl: 'https://api.github.com',
      connectionIds: ['c1'],
      ...init,
    })
  it('names the instance only where it could be another one', () => {
    const name = (provider: string, instanceUrl: string) =>
      sourceName(account({ provider, instanceUrl }))
    expect(name('github', 'https://api.github.com')).toBe('GitHub')
    expect(name('gitlab', 'https://gitlab.com/api/v4')).toBe('GitLab')
    expect(name('gitlab', 'https://git.example.com/api/v4')).toBe(
      'GitLab (git.example.com)'
    )
  })
  it('misses only accounts that could have something to show', () => {
    const missing = (
      init: MessageInitShape<typeof WorkStationAccountSchema>,
      filters: Partial<Parameters<typeof missingAccounts>[2]> = {},
      c: Init = {}
    ) =>
      missingAccounts(
        [account(init)],
        [connection({ scopes: [healthy()], ...c })],
        { kind: 'ISSUE', provider: '', connection: '', ...filters }
      ).length
    expect(missing({})).toBe(1)
    expect(missing({ externalId: '5' })).toBe(0)
    expect(missing({ provider: 'linear' }, { kind: 'CHANGE_REQUEST' })).toBe(0)
    expect(missing({}, { provider: 'linear' })).toBe(0)
    expect(missing({}, { connection: 'c2' })).toBe(0)
    expect(missing({}, { connection: 'c1' })).toBe(1)
    expect(missing({}, {}, { paused: true })).toBe(0)
  })
})

describe('timeAgo', () => {
  const at = (minutes: number) => timeAgo(new Date(now - minutes * 60_000), now)
  it('counts up to 30 days, then names the day', () => {
    expect(at(-5)).toBe('just now')
    expect(at(59)).toBe('59m ago')
    expect(at(60)).toBe('1h ago')
    expect(at(24 * 60)).toBe('1d ago')
    expect(at(29 * 24 * 60)).toBe('29d ago')
    expect(at(40 * 24 * 60)).toContain('2026')
  })
})

describe('sync state', () => {
  const state = (scope: object, init: Init = {}) => {
    const c = connection({ ...init, scopes: [{ ...healthy(), ...scope }] })
    return scopeState(c, c.scopes[0])
  }
  it('tells a first sync from a source it may not read', () => {
    expect(state({ initialized: false, health: 'QUEUED' }).tone).toBe('syncing')
    expect(state({ initialized: false, health: 'ACCESS_DENIED' }).tone).toBe(
      'blocked'
    )
    expect(
      state({ initialized: false, health: 'FEATURE_UNAVAILABLE' }).tone
    ).toBe('blocked')
    expect(state({ initialized: false, health: 'DEGRADED' })).toEqual({
      tone: 'delayed',
      label: 'First sync: last sync failed',
    })
  })
  it('reports errors and age of what is shown', () => {
    expect(state({}).label).toBe('Up to date')
    expect(state({ stale: true }).label).toBe('Out of date')
    expect(state({ health: 'RATE_LIMITED' }).tone).toBe('delayed')
    expect(state({ health: 'QUEUED' }).label).toBe('Up to date')
  })
  it('is paused without a key', () => {
    expect(state({}, { credentialSet: false }).tone).toBe('paused')
    expect(connectionState(connection({ credentialSet: false })).label).toBe(
      'No API key'
    )
  })
  it('counts trouble before the last sync', () => {
    const good = connection({ scopes: [healthy()] })
    expect(syncSummary([good], now)?.label).toBe('Synced 4m ago')
    const paused = connection({ paused: true, scopes: [healthy()] })
    expect(syncSummary([good, paused], now)?.label).toBe(
      '1 source needs attention'
    )
    expect(syncSummary([connection()], now)).toBeNull()
  })
  it('goes by the source that synced least recently', () => {
    const c = connection({
      scopes: [healthy('a'), { ...healthy('b'), lastSuccessAt: ago(9) }],
    })
    expect(syncSummary([c], now)?.label).toBe('Synced 9m ago')
  })
})

describe('problems', () => {
  it('says why a connection is paused', () => {
    const text = (init: Init) => problems([connection(init)])[0]?.text
    expect(
      text({ paused: true, scopes: [{ id: '1', health: 'AUTH_INVALID' }] })
    ).toBe(
      'Engineering is paused: its API key was rejected. Its items are hidden.'
    )
    expect(text({ paused: true, credentialSet: false })).toBe(
      'Engineering is paused: it has no API key.'
    )
  })
  it('names what it cannot read, and nothing that is only late', () => {
    const denied = { initialized: false, health: 'ACCESS_DENIED' }
    expect(
      problems([
        connection({
          scopes: [
            { id: '1', name: 'org/a', ...denied },
            { id: '2', name: 'org/b', ...denied },
            { ...healthy(), stale: true },
          ],
        }),
      ])[0].text
    ).toBe("Engineering can't read org/a and 1 more. Their items are hidden.")
    expect(
      problems([connection({ scopes: [{ ...healthy(), stale: true }] })])
    ).toEqual([])
  })
})

describe('refreshSummary', () => {
  it('says what happens to each connection', () => {
    expect(
      refreshSummary(
        [
          { name: 'GitHub', status: 'QUEUED' },
          { name: 'Linear', status: 'DEFERRED', nextAttemptAt: ago(-0.5) },
          { name: 'Plane', status: 'ALREADY_PENDING' },
        ],
        now
      )
    ).toEqual({
      started: true,
      text: 'Refreshing GitHub. Plane is already syncing. Linear synced recently. Try again in 30 seconds.',
    })
  })
  it('counts more than two', () => {
    const many = ['a', 'b', 'c'].map((name) => ({ name, status: 'QUEUED' }))
    expect(refreshSummary(many, now).text).toBe('Refreshing 3 connections.')
  })
})

describe('errorText', () => {
  it('explains a failed check without the code', () => {
    expect(
      errorText(
        new ConnectError(
          'Provider check failed: AUTH_INVALID',
          Code.FailedPrecondition
        )
      )
    ).toBe('The source rejected this API key.')
  })
  it('keeps other messages of the server', () => {
    expect(errorText(new ConnectError('no', Code.NotFound))).toBe('no')
    expect(errorText(new Error('secret detail'))).not.toContain('secret')
  })
})

describe('isApprovedLink', () => {
  const allowed = (url: string, webBaseUrl = 'https://git.example.com/root') =>
    isApprovedLink(
      create(WorkStationItemSchema, {
        provider: 'gitlab',
        url,
        sources: [{ connectionId: 'c1' }],
      }),
      [connection({ provider: 'gitlab', webBaseUrl })]
    )
  it('stays inside the approved address', () => {
    expect(allowed('https://git.example.com/root/a/-/issues/1')).toBe(true)
    expect(allowed('https://git.example.com/root-other/a')).toBe(false)
    expect(allowed('https://git.example.com.evil.test/root/a')).toBe(false)
    expect(allowed('https://user@git.example.com/root/a')).toBe(false)
    expect(allowed('http://git.example.com/root/a')).toBe(false)
    expect(allowed('javascript:alert(1)')).toBe(false)
    expect(allowed('https://git.example.com/root/a', '')).toBe(false)
  })
})
