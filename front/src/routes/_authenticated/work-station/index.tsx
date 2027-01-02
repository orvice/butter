import { createFileRoute } from '@tanstack/react-router'
import { WorkStationPage } from '@/features/work-station'
import { KINDS, statusOptions, type Kind } from '@/features/work-station/labels'

/** Defaults stay out of the URL. */
export type WorkStationSearch = {
  kind?: Exclude<Kind, 'ISSUE'>
  status?: string
  provider?: string
  connection?: string
  scope?: string
  project?: string
  assignee?: string
  q?: string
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
    const kind = KINDS.find((known) => known === search.kind) ?? 'ISSUE'
    const status = statusOptions(kind).find(
      (option) => option.value !== 'open' && option.value === search.status
    )
    return {
      kind: kind === 'ISSUE' ? undefined : kind,
      status: status?.value,
      provider: text(search.provider),
      connection: text(search.connection),
      scope: text(search.scope),
      project: text(search.project),
      assignee: text(search.assignee),
      q: text(search.q),
      item: text(search.item),
    }
  },
  component: WorkStationPage,
})
