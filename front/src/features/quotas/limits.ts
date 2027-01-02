import { QuotaResource, type WorkspaceUsage } from '@/gen/agents/v1/quota_pb'
import { QUOTA_RESOURCES, type Limit } from '@/lib/quota'

/** The limit a workspace has of its own, or undefined if it follows the global one. */
export type OwnLimit = Limit | undefined

export const SIZE_UNITS = { MiB: 1024 ** 2, GiB: 1024 ** 3 }
export type SizeUnit = keyof typeof SIZE_UNITS

/** A limit as the page edits it. */
export interface LimitDraft {
  choice: 'global' | 'unlimited' | 'max'
  /** The number, which is kept while another choice hides it. */
  amount: string
  /** The unit of the number, for storage. */
  unit: SizeUnit
}

/** What the field for an amount accepts. */
export const COUNT_PATTERN = '\\d{1,15}'
export const SIZE_PATTERN = '\\d{1,9}([.,]\\d+)?'

const round = (n: number) => Math.round(n * 1000) / 1000

/** The draft to begin with. Where there is no number yet, it suggests one. */
export function draftOf(resource: QuotaResource, limit: OwnLimit): LimitDraft {
  const choice =
    limit === undefined ? 'global' : limit === null ? 'unlimited' : 'max'
  const max = limit ?? QUOTA_RESOURCES[resource]?.recommended ?? 0
  if (resource !== QuotaResource.STORAGE_BYTES) {
    return { choice, amount: String(max), unit: 'GiB' }
  }
  const gib = max / SIZE_UNITS.GiB
  return round(gib) === gib
    ? { choice, amount: String(gib), unit: 'GiB' }
    : { choice, amount: String(round(max / SIZE_UNITS.MiB)), unit: 'MiB' }
}

/** The limit a draft stands for. Its amount has to match the pattern. */
export function limitOfDraft(
  resource: QuotaResource,
  { choice, amount, unit }: LimitDraft
): OwnLimit {
  if (choice === 'global') return undefined
  if (choice === 'unlimited') return null
  return resource === QuotaResource.STORAGE_BYTES
    ? Math.round(Number(amount.replace(',', '.')) * SIZE_UNITS[unit])
    : Number(amount)
}

export function isChanged(
  resource: QuotaResource,
  before: OwnLimit,
  draft: LimitDraft | undefined
): boolean {
  if (!draft) return false
  // A size can be rounded in its draft, which is not a change.
  const shown = limitOfDraft(resource, draftOf(resource, before))
  const limit = limitOfDraft(resource, draft)
  return limit !== before && limit !== shown
}

/** A change of the limit that holds, be it global or of a workspace. */
export interface LimitChange {
  resource: QuotaResource
  from: Limit
  to: Limit
}

export const isLower = ({ from, to }: LimitChange) =>
  to !== null && (from === null || to < from)

/** A limit that is lowered, with the workspaces that use more than it allows. */
export interface LoweredLimit {
  resource: QuotaResource
  from: Limit
  to: Limit
  over: Array<{ id: string; name: string; slug: string; used: number }>
}

/**
 * Which changes lower a limit below what is in use. That of workspaces per user
 * is always among them, as the server does not tell who uses how many.
 */
export function lowered(
  changes: LimitChange[],
  workspaces: WorkspaceUsage[]
): LoweredLimit[] {
  return changes.filter(isLower).flatMap(({ resource, from, to }) => {
    const over = workspaces.flatMap((workspace) => {
      const usage = workspace.usage.find((u) => u.limit?.resource === resource)
      const used = Number(usage?.used ?? 0)
      return to !== null && used > to
        ? [
            {
              id: workspace.workspaceId,
              name: workspace.workspaceName,
              slug: workspace.workspaceSlug,
              used,
            },
          ]
        : []
    })
    return over.length > 0 || resource === QuotaResource.WORKSPACES_PER_USER
      ? [{ resource, from, to, over }]
      : []
  })
}
