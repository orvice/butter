import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { QuotaResource, type QuotaUsage } from '@/gen/agents/v1/quota_pb'
import { useWorkspaceUsage } from '@/api/quotas'
import { QUOTA_RESOURCES } from '@/lib/quota'
import { useAuth } from '@/hooks/use-auth'
import { useWorkspace } from '@/hooks/use-workspace'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { LoadError } from '@/components/load-error'
import { SkillDetails, StorageDetails } from './usage-details'
import { UsageAmount, UsageMeter, UsageWarning } from './usage-state'

/** What the workspace uses of its limits. Every member may see it. */
export function UsagePage() {
  const { isAdmin } = useAuth()
  const { selectedWorkspaceId } = useWorkspace()
  const {
    data: usage,
    error,
    isPending,
    isFetching,
    refetch,
  } = useWorkspaceUsage(selectedWorkspaceId)

  return (
    <Page>
      <PageHeader
        title='Usage'
        subtitle='What this workspace uses, and its limits. Once a limit is reached nothing new is accepted, and everything that is there stays.'
        actions={
          isAdmin && (
            <Button asChild variant='outline' size='sm'>
              <Link to='/admin/quotas'>Change limits</Link>
            </Button>
          )
        }
      />
      <PageScroll className='max-w-3xl'>
        {error && (
          <LoadError
            title='The usage could not be loaded'
            error={error}
            isRetrying={isFetching}
            onRetry={() => void refetch()}
          />
        )}
        {isPending && (
          <div role='status' className='space-y-3'>
            <span className='sr-only'>Loading the usage…</span>
            {Array.from({ length: 6 }, (_, i) => (
              <Skeleton key={i} className='h-20' />
            ))}
          </div>
        )}
        {usage && (
          <ul className='divide-y rounded-md border bg-card'>
            {usage.map((item) => (
              <UsageItem
                key={item.limit?.resource}
                usage={item}
                details={DETAILS[item.limit!.resource]}
              />
            ))}
          </ul>
        )}
      </PageScroll>
    </Page>
  )
}

const DETAILS: Partial<Record<QuotaResource, ReactNode>> = {
  [QuotaResource.SKILLS]: <SkillDetails />,
  [QuotaResource.STORAGE_BYTES]: <StorageDetails />,
}

interface UsageItemProps {
  usage: QuotaUsage
  details?: ReactNode
}

function UsageItem({ usage, details }: UsageItemProps) {
  const info = QUOTA_RESOURCES[usage.limit!.resource]
  if (!info) return null // of a newer server
  return (
    <li className='space-y-2.5 p-4'>
      <div className='flex items-start justify-between gap-3 text-sm'>
        <div className='flex flex-wrap items-center gap-x-3 gap-y-1'>
          <h2 className='font-medium'>{info.label}</h2>
          <UsageWarning usage={usage} />
        </div>
        <p className='text-end'>
          <UsageAmount usage={usage} />
        </p>
      </div>
      <UsageMeter usage={usage} />
      <p className='text-xs leading-5 text-muted-foreground'>
        {info.description}
      </p>
      {details}
    </li>
  )
}
