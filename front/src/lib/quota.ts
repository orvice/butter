import {
  QuotaExceededSchema,
  QuotaResource,
  type QuotaExceeded,
  type QuotaLimit,
  type QuotaUsage,
} from '@/gen/agents/v1/quota_pb'
import { ConnectError } from '@connectrpc/connect'
import { formatSize } from './format-size'

/** How many there may be at most, or null where there is no limit. */
export type Limit = number | null

interface ResourceInfo {
  label: string
  /** The label where there is little room. */
  short: string
  description: string
  /** The value that the administration page suggests. */
  recommended: number
  /** The title of a refusal. */
  full: string
  /** What a refusal says about "50 of 50", and about what it needed. */
  refusal: (share: string, requested: string) => string
}

/** What can be limited. A newer server can have more. */
export const QUOTA_RESOURCES: Partial<Record<QuotaResource, ResourceInfo>> = {
  [QuotaResource.WORKSPACES_PER_USER]: {
    label: 'Workspaces per user',
    short: 'Workspaces',
    description:
      'Those a user created. A deleted one counts for 24 hours more. Global administrators are not limited.',
    recommended: 3,
    full: 'Workspace limit reached',
    refusal: (share) =>
      `You have created ${share} workspaces. A deleted one counts for 24 hours more.`,
  },
  [QuotaResource.AGENTS]: {
    label: 'Agents',
    short: 'Agents',
    description: 'Deleted agents do not count.',
    recommended: 50,
    full: 'Agent limit reached',
    refusal: (share) =>
      `This workspace has ${share} agents. Delete one to make room.`,
  },
  [QuotaResource.AUTOMATIONS]: {
    label: 'Automations',
    short: 'Automations',
    description: 'Disabled ones count as well.',
    recommended: 20,
    full: 'Automation limit reached',
    refusal: (share) =>
      `This workspace has ${share} automations. Delete one to make room.`,
  },
  [QuotaResource.SKILLS]: {
    label: 'Skills',
    short: 'Skills',
    description: 'Instructions and files that agents load when they need them.',
    recommended: 50,
    full: 'Skill limit reached',
    refusal: (share) =>
      `This workspace has ${share} Skills. Delete one to make room.`,
  },
  [QuotaResource.CONCURRENT_RUNS]: {
    label: 'Runs at the same time',
    short: 'Runs now',
    description: 'Agent runs that are going on, wherever they were started.',
    recommended: 5,
    full: 'Too many runs at the same time',
    refusal: (share) =>
      `${share} runs are going on in this workspace. Try again when one has ended.`,
  },
  [QuotaResource.RUNS_PER_DAY]: {
    label: 'Runs in 24 hours',
    short: 'Runs in 24 h',
    description:
      'Every message to an agent starts a run, and so does every agent step of an automation.',
    recommended: 500,
    full: 'Run limit reached',
    refusal: (share) =>
      `${share} runs started in this workspace within 24 hours. Try again later.`,
  },
  [QuotaResource.STORAGE_BYTES]: {
    label: 'Storage',
    short: 'Storage',
    description:
      'Agent files with their older versions, the files of Skills, and larger images in sessions.',
    recommended: 1024 ** 3,
    full: 'Not enough storage',
    refusal: (share, requested) =>
      `This workspace stores ${share}, and this needs ${requested} more. Delete something to make room.`,
  },
}

/** Writes an amount of a resource: a size for storage, else a number. */
export function formatAmount(resource: QuotaResource, amount: number): string {
  return resource === QuotaResource.STORAGE_BYTES
    ? formatSize(amount)
    : amount.toLocaleString('en')
}

export function formatLimit(resource: QuotaResource, limit: Limit): string {
  return limit === null ? 'Unlimited' : formatAmount(resource, limit)
}

export function limitOf(limit: QuotaLimit | undefined): Limit {
  return limit?.limit.case === 'max' ? Number(limit.limit.value) : null
}

/** From this share of a limit on, its usage is close to it. */
const CLOSE = 0.8

export type UsageState = 'ok' | 'close' | 'reached' | 'unknown'

export function usageState(usage: QuotaUsage): UsageState {
  const limit = limitOf(usage.limit)
  const used = Number(usage.used)
  if (usage.usedUnknown) return 'unknown'
  if (limit === null) return 'ok'
  if (used >= limit) return 'reached'
  return used >= limit * CLOSE ? 'close' : 'ok'
}

/**
 * The detail of a request that a limit refused. Other refusals have the same
 * code, such as that of a ButterBox that is full, so the code says nothing.
 */
export function quotaExceeded(err: unknown): QuotaExceeded | undefined {
  return err instanceof ConnectError
    ? err.findDetails(QuotaExceededSchema)[0]
    : undefined
}

/** Says which resource is full, what its limit is, and what helps. */
export function describeExceeded(exceeded: QuotaExceeded): {
  title: string
  text: string
} {
  const amount = (n: bigint) => formatAmount(exceeded.resource, Number(n))
  const share = `${amount(exceeded.used)} of ${amount(exceeded.max)}`
  const info = QUOTA_RESOURCES[exceeded.resource]
  if (!info) return { title: 'Limit reached', text: `${share} are in use.` }
  return {
    title: info.full,
    text: info.refusal(share, amount(exceeded.requested)),
  }
}
