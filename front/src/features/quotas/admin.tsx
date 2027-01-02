import { Navigate } from '@tanstack/react-router'
import { useQuotaLimits } from '@/api/quotas'
import { useAuth } from '@/hooks/use-auth'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { LoadError } from '@/components/load-error'
import { GlobalLimits } from './global-limits'
import { WorkspaceLimits } from './workspace-limits'

/** Where global admins set how much of the platform each workspace may take. */
export function AdminQuotasPage() {
  const { isAdmin, isLoading } = useAuth()

  if (!isLoading && !isAdmin) return <Navigate to='/403' />

  return (
    <Page>
      <PageHeader
        title='Quotas'
        subtitle='How much of the platform a user and a workspace may take. Nothing is limited until you set it here.'
      />
      <PageScroll className='space-y-8'>{isAdmin && <Limits />}</PageScroll>
    </Page>
  )
}

function Limits() {
  const { data: limits, error, isFetching, refetch } = useQuotaLimits()
  if (limits) {
    return (
      <>
        <div className='max-w-3xl'>
          <GlobalLimits limits={limits} />
        </div>
        <WorkspaceLimits limits={limits} />
      </>
    )
  }
  return error ? (
    <LoadError
      title='The limits could not be loaded'
      error={error}
      isRetrying={isFetching}
      onRetry={() => void refetch()}
    />
  ) : (
    <Skeleton className='h-96 max-w-3xl' />
  )
}
