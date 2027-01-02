import type {
  WorkStationAccount,
  WorkStationConnection,
  WorkStationItem,
  WorkStationScope,
} from '@/gen/agents/v1/workstation_pb'
import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError } from '@connectrpc/connect'

// What the Work Station pages say about the server's codes. Everything here is
// pure, so that the wording and the rules behind it can be tested.

/** What a list can show. Items have the kind of their source, see inKind. */
export const KINDS = ['ISSUE', 'CHANGE_REQUEST'] as const
export type Kind = (typeof KINDS)[number]

/** The most scopes one connection can share (Service.Select). */
export const MAX_SCOPES = 100

const PROVIDERS: Record<string, string> = {
  github: 'GitHub',
  gitlab: 'GitLab',
  linear: 'Linear',
  plane: 'Plane',
}

export function providerName(provider: string) {
  return PROVIDERS[provider] ?? provider
}

/** A change request is a pull request at GitHub and a merge request at GitLab. */
export function providesKind(provider: string, kind: Kind) {
  return kind === 'ISSUE' || provider === 'github' || provider === 'gitlab'
}

/** Whether an item of this kind belongs to a list of that kind. */
export function inKind(itemKind: string, kind: Kind) {
  return (itemKind === 'ISSUE') === (kind === 'ISSUE')
}

const ITEM_KINDS: Record<string, string> = {
  ISSUE: 'issue',
  PULL_REQUEST: 'pull request',
  MERGE_REQUEST: 'merge request',
}

/** What one item is called where it comes from. */
export function itemKind(kind: string) {
  return ITEM_KINDS[kind] ?? 'item'
}

/** Whether an identifier names an item only together with its repository. */
export function isNumbered(identifier: string) {
  return /^[#!]/.test(identifier)
}

export type Words = {
  tab: string
  /** The same where there is little room. */
  short: string
  /** "the … could not be loaded" */
  all: string
  /** "no … match" */
  any: string
  one: string
  many: string
}

const same = (tab: string, one: string): Words => ({
  tab,
  short: tab,
  all: `${one}s`,
  any: `${one}s`,
  one,
  many: `${one}s`,
})

/**
 * What a list is called: change requests go by the name that the providers of
 * this workspace have for them, and by both names only where there are both.
 */
export function kindWords(kind: Kind, providers: string[]): Words {
  if (kind === 'ISSUE') return same('Issues', 'issue')
  const gitlab = providers.includes('gitlab')
  if (!gitlab) return same('Pull requests', 'pull request')
  if (!providers.includes('github'))
    return same('Merge requests', 'merge request')
  return {
    tab: 'Pull & merge requests',
    short: 'PRs & MRs',
    all: 'pull and merge requests',
    any: 'pull or merge requests',
    one: 'request',
    many: 'requests',
  }
}

/** "1 issue", "1,204 pull requests". */
export function countLabel({ one, many }: Words, count: number) {
  return `${count.toLocaleString()} ${count === 1 ? one : many}`
}

/** The orders of ListItems. The first is the default. */
export const SORTS = [
  { value: 'UPDATED_DESC', label: 'Recently updated' },
  { value: 'UPDATED_ASC', label: 'Least recently updated' },
  { value: 'CREATED_DESC', label: 'Newest' },
  { value: 'CREATED_ASC', label: 'Oldest' },
]

/** What the provider calls the thing that a connection shares. */
export function scopeNoun(provider: string, count: number) {
  if (provider === 'github') return count === 1 ? 'repository' : 'repositories'
  const noun = provider === 'linear' ? 'team' : 'project'
  return count === 1 ? noun : `${noun}s`
}

export function plural(count: number, noun: string) {
  return `${count} ${noun}${count === 1 ? '' : 's'}`
}

const STATUSES: Record<string, string> = {
  NOT_STARTED: 'Not started',
  IN_PROGRESS: 'In progress',
  DONE: 'Done',
  CANCELED: 'Canceled',
  OPEN: 'Open',
  MERGED: 'Merged',
  CLOSED: 'Closed',
  OTHER: 'Other',
}

export function statusLabel(status: string) {
  return STATUSES[status] ?? status
}

/** A status Butter has no name for shows as its source calls it. */
export function itemStatus(item: Pick<WorkStationItem, 'status' | 'rawState'>) {
  return item.status === 'OTHER' && item.rawState
    ? item.rawState
    : statusLabel(item.status)
}

// "open" is every item that has not ended. For pull and merge requests that is
// what OPEN means too, so the filter offers it once.
export function statusOptions(kind: Kind) {
  const values =
    kind === 'ISSUE'
      ? ['NOT_STARTED', 'IN_PROGRESS', 'DONE', 'CANCELED', 'OTHER']
      : ['MERGED', 'CLOSED', 'OTHER']
  return [
    { value: 'open', label: 'Open' },
    { value: 'all', label: 'All', hint: 'Ended items stay for 90 days' },
    ...values.map((value) => ({ value, label: statusLabel(value) })),
  ]
}

/** The name in the server's "external ID:name". The ID keeps two people apart. */
export function personName(person: string) {
  const colon = person.indexOf(':')
  return (colon < 0 ? '' : person.slice(colon + 1)) || person
}

/** The ID in the same. It is what an account goes by. */
export function personId(person: string) {
  return person.split(':', 1)[0]
}

export function initials(name: string) {
  const words = name.split(/[\s._-]+/).filter(Boolean)
  const letters =
    words.length > 1
      ? [...words[0]][0] + [...words[1]][0]
      : [...(words[0] ?? '?')].slice(0, 2).join('')
  return letters.toUpperCase()
}

export function timeAgo(date: Date, now: number) {
  const minutes = Math.floor((now - date.getTime()) / 60_000)
  if (minutes < 1) return 'just now'
  if (minutes < 60) return `${minutes}m ago`
  if (minutes < 24 * 60) return `${Math.floor(minutes / 60)}h ago`
  if (minutes < 30 * 24 * 60) return `${Math.floor(minutes / 60 / 24)}d ago`
  return date.toLocaleDateString(undefined, {
    month: 'short',
    day: 'numeric',
    year:
      date.getFullYear() === new Date(now).getFullYear()
        ? undefined
        : 'numeric',
  })
}

// --- Sync state

/** "blocked" and "paused" hide the items, "delayed" shows older ones. */
export type Tone = 'ok' | 'syncing' | 'delayed' | 'blocked' | 'paused'
export type SyncState = { tone: Tone; label: string }

const SCAN_ERRORS: Record<string, string> = {
  RATE_LIMITED: 'Rate limited',
  DEGRADED: 'Last sync failed',
  SCHEMA_ERROR: 'Unexpected response',
  UNSUPPORTED: 'Not supported',
}

export function isPaused(connection: WorkStationConnection) {
  return connection.paused || !connection.credentialSet
}

export function scopeState(
  connection: WorkStationConnection,
  scope: WorkStationScope
): SyncState {
  if (isPaused(connection)) return { tone: 'paused', label: 'Paused' }
  const error = SCAN_ERRORS[scope.health]
  if (!scope.initialized) {
    if (scope.health === 'ACCESS_DENIED')
      return { tone: 'blocked', label: 'No access' }
    if (scope.health === 'FEATURE_UNAVAILABLE')
      return {
        tone: 'blocked',
        label:
          connection.provider === 'gitlab'
            ? 'Issues or merge requests are turned off'
            : 'Issues are turned off',
      }
    return error
      ? { tone: 'delayed', label: `First sync: ${lowerFirst(error)}` }
      : { tone: 'syncing', label: 'First sync' }
  }
  if (error) return { tone: 'delayed', label: error }
  if (scope.stale) return { tone: 'delayed', label: 'Out of date' }
  if (scope.health === 'RUNNING' || scope.health === 'LAGGING')
    return { tone: 'syncing', label: 'Syncing' }
  return { tone: 'ok', label: 'Up to date' }
}

function lowerFirst(text: string) {
  return text.charAt(0).toLowerCase() + text.slice(1)
}

/** Why a connection does not sync at all, or "" when it does. */
function pauseReason(connection: WorkStationConnection) {
  if (!connection.credentialSet) return 'it has no API key'
  const health = connection.scopes.map((scope) => scope.health)
  if (health.includes('AUTH_INVALID')) return 'its API key was rejected'
  if (health.includes('UNSUPPORTED')) return 'its host is no longer approved'
  return 'its API key or host needs attention'
}

export type Problem = { connectionId: string; text: string }

/** What keeps shared items off the list. Delays are not in here. */
export function problems(connections: WorkStationConnection[]): Problem[] {
  return connections.flatMap((connection) => {
    const connectionId = connection.id
    if (isPaused(connection))
      return [
        {
          connectionId,
          text: `${connection.name} is paused: ${pauseReason(connection)}.${
            connection.scopes.length ? ' Its items are hidden.' : ''
          }`,
        },
      ]
    const blocked = connection.scopes.filter(
      (scope) => scopeState(connection, scope).tone === 'blocked'
    )
    if (!blocked.length) return []
    const more = blocked.length - 1
    return [
      {
        connectionId,
        text: `${connection.name} can't read ${blocked[0].name}${
          more ? ` and ${more} more` : ''
        }. ${blocked.length === 1 ? 'Its' : 'Their'} items are hidden.`,
      },
    ]
  })
}

export function connectionState(connection: WorkStationConnection): SyncState {
  if (!connection.credentialSet) return { tone: 'paused', label: 'No API key' }
  if (connection.paused) return { tone: 'paused', label: 'Paused' }
  const states = connection.scopes.map((scope) => scopeState(connection, scope))
  if (!states.length) return { tone: 'delayed', label: 'Nothing shared yet' }
  const attention = states.filter(
    ({ tone }) => tone === 'blocked' || tone === 'delayed'
  )
  if (attention.length)
    return {
      tone: attention.some(({ tone }) => tone === 'blocked')
        ? 'blocked'
        : 'delayed',
      label:
        states.length === 1
          ? attention[0].label
          : `${attention.length} of ${states.length} need attention`,
    }
  return states.find(({ tone }) => tone === 'syncing') ?? states[0]
}

/** One line for all connections. Any trouble counts before the last sync. */
export function syncSummary(
  connections: WorkStationConnection[],
  now: number
): SyncState | null {
  const shared = connections.filter((connection) => connection.scopes.length)
  if (!shared.length) return null
  const states = shared.flatMap((connection) =>
    connection.scopes.map((scope) => scopeState(connection, scope))
  )
  const attention = states.filter(
    ({ tone }) => tone !== 'ok' && tone !== 'syncing'
  )
  if (attention.length)
    return {
      tone: attention.some(({ tone }) => tone !== 'delayed')
        ? 'blocked'
        : 'delayed',
      label: `${plural(attention.length, 'source')} ${
        attention.length === 1 ? 'needs' : 'need'
      } attention`,
    }
  const scopes = shared.flatMap((connection) => connection.scopes)
  if (scopes.some((scope) => !scope.initialized))
    return { tone: 'syncing', label: 'First sync running' }
  // The oldest of the last syncs: everything on the list is at least that new.
  const oldest = lastSynced(scopes)
  return {
    tone: states.some(({ tone }) => tone === 'syncing') ? 'syncing' : 'ok',
    label: oldest ? `Synced ${timeAgo(oldest, now)}` : 'Synced',
  }
}

/** When the least recently synced of the scopes last succeeded. */
export function lastSynced(scopes: WorkStationScope[]): Date | null {
  const times = scopes.flatMap((scope) =>
    scope.lastSuccessAt ? [timestampDate(scope.lastSuccessAt).getTime()] : []
  )
  return times.length ? new Date(Math.min(...times)) : null
}

// --- Accounts

const PUBLIC_INSTANCES = [
  'https://api.github.com',
  'https://gitlab.com/api/v4',
  'https://api.linear.app/graphql',
  'https://api.plane.so',
]

/** "GitHub", or "GitLab (git.example.com)" where it could be another one. */
export function sourceName(
  account: Pick<WorkStationAccount, 'provider' | 'instanceUrl'>
) {
  const name = providerName(account.provider)
  return PUBLIC_INSTANCES.includes(account.instanceUrl) ||
    !URL.canParse(account.instanceUrl)
    ? name
    : `${name} (${new URL(account.instanceUrl).host})`
}

/**
 * The accounts that "assigned to me" leaves out under these filters, because
 * the user has not said who they are there.
 */
export function missingAccounts(
  accounts: WorkStationAccount[],
  connections: WorkStationConnection[],
  filters: { kind: Kind; provider: string; connection: string }
) {
  return accounts.filter(
    (account) =>
      !account.externalId &&
      providesKind(account.provider, filters.kind) &&
      (!filters.provider || account.provider === filters.provider) &&
      (!filters.connection ||
        account.connectionIds.includes(filters.connection)) &&
      connections.some(
        (c) => account.connectionIds.includes(c.id) && !isPaused(c)
      )
  )
}

// --- Refresh

export type RefreshResult = {
  name: string
  status: string
  nextAttemptAt?: Timestamp
}

/** What came of a requested refresh, in one sentence for each outcome. */
export function refreshSummary(results: RefreshResult[], now: number) {
  const names = (...statuses: string[]) =>
    results.filter((result) => statuses.includes(result.status))
  const list = (some: RefreshResult[]) =>
    some.length > 2
      ? plural(some.length, 'connection')
      : some.map((result) => result.name).join(' and ')
  const sentences: string[] = []
  const queued = names('QUEUED')
  if (queued.length) sentences.push(`Refreshing ${list(queued)}.`)
  const running = names('RUNNING', 'ALREADY_PENDING')
  if (running.length)
    sentences.push(
      `${list(running)} ${running.length === 1 ? 'is' : 'are'} already syncing.`
    )
  const deferred = names('DEFERRED')
  if (deferred.length) {
    const next = Math.max(
      ...deferred.map((result) =>
        result.nextAttemptAt ? timestampDate(result.nextAttemptAt).getTime() : 0
      )
    )
    const wait = Math.ceil((next - now) / 1000)
    sentences.push(
      `${list(deferred)} synced recently. Try again ${
        wait > 90
          ? `in ${Math.ceil(wait / 60)} minutes`
          : wait > 0
            ? `in ${plural(wait, 'second')}`
            : 'shortly'
      }.`
    )
  }
  const idle = names('PAUSED', 'NO_SCOPES')
  if (idle.length)
    sentences.push(
      `${list(idle)} ${idle.length === 1 ? 'has' : 'have'} nothing to sync.`
    )
  return { started: queued.length > 0, text: sentences.join(' ') }
}

// --- Errors

const CHECK_FAILURES: Record<string, string> = {
  AUTH_INVALID: 'The source rejected this API key.',
  ACCESS_DENIED: "This API key can't read what was asked for.",
  FEATURE_UNAVAILABLE: 'The source has this feature turned off.',
  RATE_LIMITED:
    'The source is limiting requests. Wait a few minutes, then try again.',
  DEGRADED: "The source didn't answer as expected. Try again.",
  SCHEMA_ERROR: "The source sent a response Butter doesn't understand.",
  UNSUPPORTED: "This source or its version isn't supported.",
  CONFIG_ERROR: "This connection's API key or host needs attention.",
}

export function errorText(error: unknown) {
  if (!(error instanceof ConnectError))
    return 'Something went wrong. Try again.'
  if (error.code === Code.Aborted)
    return 'Someone else changed this connection. Check it, then try again.'
  const category = /^Provider check failed: ([A-Z_]+)$/.exec(error.rawMessage)
  return (
    (category && CHECK_FAILURES[category[1]]) ||
    error.rawMessage ||
    'Something went wrong. Try again.'
  )
}

// --- Source links

/**
 * Whether the item's link leads to where one of its connections is approved
 * for. The server builds the link, and this does not rely on that.
 */
export function isApprovedLink(
  item: WorkStationItem,
  connections: WorkStationConnection[]
) {
  if (item.url.includes('\\')) return false
  return connections
    .filter(
      (connection) =>
        connection.provider === item.provider &&
        item.sources.some((source) => source.connectionId === connection.id)
    )
    .map(
      (connection) =>
        connection.webBaseUrl ||
        (connection.provider === 'github' ? 'https://github.com' : '')
    )
    .some((root) => {
      if (!URL.canParse(root) || !URL.canParse(item.url)) return false
      const link = new URL(item.url)
      const approved = new URL(root)
      const path = approved.pathname.replace(/\/+$/, '')
      return (
        link.protocol === 'https:' &&
        !link.username &&
        !link.password &&
        link.origin === approved.origin &&
        (link.pathname === path || link.pathname.startsWith(`${path}/`))
      )
    })
}
