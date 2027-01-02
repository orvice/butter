import { useRef, useState, type FormEvent } from 'react'
import {
  QuotaLimitSource,
  QuotaResource,
  type QuotaLimit,
  type WorkspaceUsage,
} from '@/gen/agents/v1/quota_pb'
import { toast } from 'sonner'
import { useFindWorkspacesOver, useUpdateQuotaLimits } from '@/api/quotas'
import { formatAmount, limitOf, QUOTA_RESOURCES } from '@/lib/quota'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { RequestError } from '@/components/request-error'
import { LimitField } from './limit-field'
import { isLower, lowered, type LimitChange, type LoweredLimit } from './limits'
import { LowerDialog } from './lower-dialog'
import { useLimitDrafts } from './use-limit-drafts'

/** Edits the limits that hold where a workspace has none of its own. */
export function GlobalLimits({ limits }: { limits: QuotaLimit[] }) {
  const current = limits.map((limit) => ({
    resource: limit.resource,
    limit: limitOf(limit),
  }))
  const { draftFor, edit, reset, changes } = useLimitDrafts(current)
  const findOver = useFindWorkspacesOver()
  const update = useUpdateQuotaLimits()
  const form = useRef<HTMLFormElement>(null)
  // What waits for a confirmation, as it lowers limits below what is in use.
  const [pending, setPending] = useState<{
    changes: LimitChange[]
    lowered: LoweredLimit[]
  }>()

  const isBusy = findOver.isPending || update.isPending
  const hasChanges = changes.length > 0

  const save = (next: LimitChange[]) =>
    update.mutate(toLimits(next), {
      onSuccess: () => {
        toast.success('Limits saved')
        reset()
      },
      onSettled: () => setPending(undefined),
    })

  function confirmOrSave(next: LimitChange[], over: WorkspaceUsage[]) {
    const below = lowered(next, over.map(withoutOwnLimits))
    if (below.length > 0) setPending({ changes: next, lowered: below })
    else save(next)
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    findOver.reset()
    update.reset()
    const next = changes.map(({ resource, from, to }) => ({
      resource,
      from: from ?? null,
      to: to ?? null,
    }))
    const toCheck = next.filter(
      (change) =>
        isLower(change) && change.resource !== QuotaResource.WORKSPACES_PER_USER
    )
    if (toCheck.length === 0) {
      confirmOrSave(next, [])
      return
    }
    findOver.mutate(toLimits(toCheck), {
      onSuccess: (over) => confirmOrSave(next, over),
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className='text-base'>Global limits</CardTitle>
        <CardDescription>
          They hold for every workspace that has no limit of its own, from the
          next request on. A limit refuses what is new and deletes nothing.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          ref={form}
          tabIndex={-1}
          onSubmit={handleSubmit}
          aria-label='Global limits'
          className='outline-none'
        >
          <fieldset disabled={isBusy} className='min-w-0 divide-y'>
            {current.map(({ resource, limit }) => (
              <LimitField
                key={resource}
                resource={resource}
                draft={draftFor(resource, limit)}
                onChange={(draft) => edit(resource, draft)}
                hint={`Recommended: ${formatAmount(resource, QUOTA_RESOURCES[resource]?.recommended ?? 0)}`}
              />
            ))}
          </fieldset>
          <div className='mt-5 space-y-4'>
            {findOver.error && (
              <RequestError
                title='Nothing was saved: it is not known who uses more than these limits allow'
                error={findOver.error}
              />
            )}
            {update.error && (
              <RequestError
                title='The limits were not saved'
                error={update.error}
              />
            )}
            <div className='flex justify-end gap-2'>
              {hasChanges && (
                <Button
                  type='button'
                  variant='outline'
                  disabled={isBusy}
                  onClick={reset}
                >
                  Discard changes
                </Button>
              )}
              <Button type='submit' disabled={isBusy || !hasChanges}>
                {findOver.isPending
                  ? 'Checking…'
                  : update.isPending
                    ? 'Saving…'
                    : 'Save limits'}
              </Button>
            </div>
          </div>
        </form>
      </CardContent>
      {pending && (
        <LowerDialog
          limits={pending.lowered}
          form={form}
          isSaving={update.isPending}
          onConfirm={() => save(pending.changes)}
          onCancel={() => setPending(undefined)}
        />
      )}
    </Card>
  )
}

const toLimits = (changes: LimitChange[]) =>
  changes.map(({ resource, to }) => ({ resource, limit: to }))

/** A global limit does not touch what a workspace has its own limit for. */
const withoutOwnLimits = (workspace: WorkspaceUsage): WorkspaceUsage => ({
  ...workspace,
  usage: workspace.usage.filter(
    ({ source }) => source !== QuotaLimitSource.WORKSPACE
  ),
})
