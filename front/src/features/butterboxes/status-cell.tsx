import { useButterBoxStatus } from '@/api/butterboxes'
import { StatusBadge, StatusPending } from '@/components/butter/primitives'

/**
 * Reachability badge for one ButterBox. Unreachable is data, not an
 * exception: the probe error rides along as a native tooltip.
 */
export function BoxStatusBadge({ id }: { id: string }) {
  const { data, isLoading } = useButterBoxStatus(id)
  if (isLoading || !data) return <StatusPending />
  return data.reachable ? (
    <StatusBadge status='success' label='Reachable' />
  ) : (
    <StatusBadge
      status='failed'
      label='Unreachable'
      title={data.error || undefined}
    />
  )
}

/** Active pi session count; a dash while the box is unreachable. */
export function BoxSessionsInline({ id }: { id: string }) {
  const { data } = useButterBoxStatus(id)
  if (!data?.reachable)
    return <span className='text-sm text-muted-foreground'>-</span>
  return <span className='text-sm'>{data.activeSessions}</span>
}

/** One-line status summary for the edit page, error text inline. */
export function BoxStatusLine({ id }: { id: string }) {
  const { data, isLoading } = useButterBoxStatus(id)
  if (isLoading || !data)
    return <p className='text-sm text-muted-foreground'>Checking status…</p>
  if (data.reachable) {
    return (
      <p className='text-sm text-muted-foreground'>
        Reachable · {data.activeSessions} active session
        {data.activeSessions === 1 ? '' : 's'}
      </p>
    )
  }
  return (
    <p className='text-sm text-destructive'>
      Unreachable{data.error ? `: ${data.error}` : ''}
    </p>
  )
}
