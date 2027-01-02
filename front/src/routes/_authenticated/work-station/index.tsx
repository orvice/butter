import { createFileRoute } from '@tanstack/react-router'
import { WorkStationPage } from '@/features/work-station'
import {
  KINDS,
  SORTS,
  statusOptions,
  type Kind,
} from '@/features/work-station/labels'

/** Defaults stay out of the URL. */
export type WorkStationSearch = {
  kind?: Exclude<Kind, 'ISSUE'>
  status?: string
  provider?: string
  connection?: string
  scope?: string
  project?: string
  assignee?: string
  /** Only what is assigned to whoever opens the link. */
  mine?: true
  q?: string
  sort?: string
  /** The open item. */
  item?: string
}

function text(value: unknown) {
  // The router reads a parameter of digits in a hand-written link as a number.
  if (typeof value === 'number') return String(value)
  return typeof value === 'string' && value ? value.slice(0, 256) : undefined
}

export const Route = createFileRoute('/_authenticated/work-station/')({
  validateSearch: (search: Record<string, unknown>): WorkStationSearch => {
    // Pull and merge requests had a tab each. A link to one of them shows what
    // it did: those of one platform.
    const old =
      search.kind === 'PULL_REQUEST'
        ? 'github'
        : search.kind === 'MERGE_REQUEST'
          ? 'gitlab'
          : undefined
    const kind = old
      ? 'CHANGE_REQUEST'
      : (KINDS.find((known) => known === search.kind) ?? 'ISSUE')
    const status = statusOptions(kind).find(
      (option) => option.value !== 'open' && option.value === search.status
    )
    return {
      kind: kind === 'ISSUE' ? undefined : kind,
      status: status?.value,
      provider:
        text(search.provider) ??
        (search.connection || search.scope ? undefined : old),
      connection: text(search.connection),
      scope: text(search.scope),
      project: text(search.project),
      assignee: text(search.assignee),
      mine: search.mine === true ? true : undefined,
      q: text(search.q),
      sort: SORTS.slice(1).find((sort) => sort.value === search.sort)?.value,
      item: text(search.item),
    }
  },
  component: WorkStationPage,
})
