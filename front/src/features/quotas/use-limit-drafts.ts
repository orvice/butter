import { useState } from 'react'
import type { QuotaResource } from '@/gen/agents/v1/quota_pb'
import {
  draftOf,
  isChanged,
  limitOfDraft,
  type LimitDraft,
  type OwnLimit,
} from './limits'

/** Keeps what is edited until it is saved, and tells what differs. */
export function useLimitDrafts(
  current: Array<{ resource: QuotaResource; limit: OwnLimit }>
) {
  const [drafts, setDrafts] = useState<
    Partial<Record<QuotaResource, LimitDraft>>
  >({})
  return {
    draftFor: (resource: QuotaResource, limit: OwnLimit) =>
      drafts[resource] ?? draftOf(resource, limit),
    edit: (resource: QuotaResource, draft: LimitDraft) =>
      setDrafts({ ...drafts, [resource]: draft }),
    reset: () => setDrafts({}),
    changes: current.flatMap(({ resource, limit }) => {
      const draft = drafts[resource]
      return draft && isChanged(resource, limit, draft)
        ? [{ resource, from: limit, to: limitOfDraft(resource, draft) }]
        : []
    }),
  }
}
