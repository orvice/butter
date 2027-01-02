import { useRef, useState, type FormEvent } from 'react'
import {
  QuotaLimitSource,
  type QuotaLimit,
  type QuotaUsage,
  type WorkspaceUsage,
} from '@/gen/agents/v1/quota_pb'
import { Pencil } from 'lucide-react'
import { toast } from 'sonner'
import { useUpdateWorkspaceQuotaLimits, useWorkspaceUsages } from '@/api/quotas'
import {
  formatAmount,
  formatLimit,
  limitOf,
  QUOTA_RESOURCES,
} from '@/lib/quota'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { DataTable, type Column } from '@/components/data-table'
import { LoadError } from '@/components/load-error'
import { RequestError } from '@/components/request-error'
import { TokenPager } from '@/components/token-pager'
import { LimitField } from './limit-field'
import { lowered, type LoweredLimit, type OwnLimit } from './limits'
import { LowerDialog } from './lower-dialog'
import { UsageAmount, UsageWarning } from './usage-state'
import { useLimitDrafts } from './use-limit-drafts'

interface WorkspaceLimitsProps {
  /** The global limits. */
  limits: QuotaLimit[]
}

/** What each workspace uses, and the limits of its own. */
export function WorkspaceLimits({ limits }: WorkspaceLimitsProps) {
  // The tokens of the pages up to the one that is shown.
  const [tokens, setTokens] = useState([''])
  const { data, isPending, isFetching, error, refetch } = useWorkspaceUsages(
    tokens[tokens.length - 1]
  )

  const columns: Column<WorkspaceUsage>[] = [
    {
      header: 'Workspace',
      cell: (workspace) => (
        <div className='max-w-64 wrap-anywhere whitespace-normal'>
          <div className='font-medium'>{workspace.workspaceName}</div>
          <div className='text-xs text-muted-foreground'>
            {workspace.workspaceSlug}
          </div>
        </div>
      ),
    },
    // Every workspace has the same resources, in the same order.
    ...(data?.workspaces[0]?.usage ?? []).flatMap(
      ({ limit }, index): Column<WorkspaceUsage>[] => {
        const info = QUOTA_RESOURCES[limit!.resource]
        return info
          ? [
              {
                header: info.short,
                cell: (workspace) => (
                  <UsageCell usage={workspace.usage[index]} />
                ),
              },
            ]
          : []
      }
    ),
    {
      header: 'Limits',
      cell: (workspace) => (
        <EditLimitsDialog workspace={workspace} limits={limits} />
      ),
    },
  ]

  return (
    <section aria-labelledby='workspace-limits' aria-busy={isFetching}>
      <div className='mb-3'>
        <h2 id='workspace-limits' className='font-semibold'>
          Workspaces
        </h2>
        <p className='mt-0.5 text-sm text-muted-foreground'>
          What each workspace uses. One that needs more or less than the others
          can have limits of its own, which come before the global ones.
        </p>
      </div>
      {error && (
        <LoadError
          title='The workspaces could not be loaded'
          error={error}
          isRetrying={isFetching}
          onRetry={() => void refetch()}
        />
      )}
      {(data || !error) && (
        <DataTable
          columns={columns}
          data={data?.workspaces}
          isLoading={isPending}
          emptyMessage='No workspaces yet'
        />
      )}
      <TokenPager
        label='Pages of workspaces'
        tokens={tokens}
        nextToken={data?.nextPageToken}
        onChange={setTokens}
      />
    </section>
  )
}

const hasOwnLimit = (usage: QuotaUsage) =>
  usage.source === QuotaLimitSource.WORKSPACE

function UsageCell({ usage }: { usage: QuotaUsage }) {
  return (
    <div className='flex flex-wrap items-center gap-1.5 whitespace-normal lg:max-w-36'>
      <UsageAmount usage={usage} />
      <UsageWarning usage={usage} compact />
      {hasOwnLimit(usage) && <Badge variant='outline'>Own limit</Badge>}
    </div>
  )
}

interface EditLimitsDialogProps {
  workspace: WorkspaceUsage
  limits: QuotaLimit[]
}

function EditLimitsDialog({ workspace, limits }: EditLimitsDialogProps) {
  const [open, setOpen] = useState(false)
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button
          size='sm'
          variant='outline'
          aria-label={`Edit limits of ${workspace.workspaceName}`}
        >
          <Pencil /> Edit
        </Button>
      </DialogTrigger>
      <DialogContent
        className='max-h-[calc(100dvh-2rem)] overflow-y-auto sm:max-w-2xl'
        // A click beside the dialog must not lose the changes.
        onInteractOutside={(event) => event.preventDefault()}
      >
        <DialogHeader>
          <DialogTitle className='wrap-anywhere'>
            Limits of {workspace.workspaceName}
          </DialogTitle>
          <DialogDescription>
            They come before the global limits, for this workspace only.
          </DialogDescription>
        </DialogHeader>
        <WorkspaceLimitsForm
          workspace={workspace}
          limits={limits}
          onClose={() => setOpen(false)}
        />
      </DialogContent>
    </Dialog>
  )
}

interface WorkspaceLimitsFormProps extends EditLimitsDialogProps {
  onClose: () => void
}

function WorkspaceLimitsForm({
  workspace,
  limits,
  onClose,
}: WorkspaceLimitsFormProps) {
  const current = workspace.usage.map((usage) => ({
    usage,
    resource: usage.limit!.resource,
    limit: hasOwnLimit(usage) ? limitOf(usage.limit) : undefined,
    global: limitOf(
      limits.find(({ resource }) => resource === usage.limit!.resource)
    ),
  }))
  const { draftFor, edit, changes } = useLimitDrafts(current)
  const update = useUpdateWorkspaceQuotaLimits()
  const form = useRef<HTMLFormElement>(null)
  const [pending, setPending] = useState<LoweredLimit[]>()

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    update.reset()
    const effective = changes.map(({ resource, from, to }) => {
      const global = current.find((item) => item.resource === resource)!.global
      const orGlobal = (limit: OwnLimit) =>
        limit === undefined ? global : limit
      return { resource, from: orGlobal(from), to: orGlobal(to) }
    })
    const below = lowered(effective, [workspace])
    if (below.length > 0) setPending(below)
    else save()
  }

  const save = () =>
    update.mutate(
      {
        workspaceId: workspace.workspaceId,
        limits: changes.flatMap(({ resource, to }) =>
          to === undefined ? [] : [{ resource, limit: to }]
        ),
        followGlobal: changes.flatMap(({ resource, to }) =>
          to === undefined ? [resource] : []
        ),
      },
      {
        onSuccess: () => {
          toast.success('Limits saved')
          onClose()
        },
        onSettled: () => setPending(undefined),
      }
    )

  return (
    <form
      ref={form}
      tabIndex={-1}
      onSubmit={handleSubmit}
      className='min-w-0 space-y-5 outline-none'
    >
      <fieldset disabled={update.isPending} className='min-w-0 divide-y'>
        {current.map(({ resource, limit, global, usage }) => (
          <LimitField
            key={resource}
            resource={resource}
            draft={draftFor(resource, limit)}
            onChange={(draft) => edit(resource, draft)}
            hint={
              usage.usedUnknown
                ? 'What is in use is not available right now'
                : `${formatAmount(resource, Number(usage.used))} in use`
            }
            globalLabel={`Global limit (${formatLimit(resource, global)})`}
          />
        ))}
      </fieldset>
      {update.error && (
        <RequestError title='The limits were not saved' error={update.error} />
      )}
      <DialogFooter>
        <Button
          type='button'
          variant='outline'
          disabled={update.isPending}
          onClick={onClose}
        >
          Cancel
        </Button>
        <Button
          type='submit'
          disabled={update.isPending || changes.length === 0}
        >
          {update.isPending ? 'Saving…' : 'Save limits'}
        </Button>
      </DialogFooter>
      {pending && (
        <LowerDialog
          limits={pending}
          form={form}
          isSaving={update.isPending}
          onConfirm={save}
          onCancel={() => setPending(undefined)}
        />
      )}
    </form>
  )
}
