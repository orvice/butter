import type { QuotaUsage } from '@/gen/agents/v1/quota_pb'
import { CircleAlert, TriangleAlert } from 'lucide-react'
import {
  formatAmount,
  limitOf,
  QUOTA_RESOURCES,
  usageState,
  type UsageState,
} from '@/lib/quota'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'

/** What is in use, next to its limit. */
export function UsageAmount({ usage }: { usage: QuotaUsage }) {
  const resource = usage.limit!.resource
  const limit = limitOf(usage.limit)
  if (usage.usedUnknown) {
    return (
      <span className='text-muted-foreground'>
        Not available right now
        {limit !== null && ` (at most ${formatAmount(resource, limit)})`}
      </span>
    )
  }
  const used = formatAmount(resource, Number(usage.used))
  return (
    <span className='whitespace-nowrap tabular-nums'>
      {used}
      {limit === null ? (
        <span className='text-muted-foreground'> · Unlimited</span>
      ) : (
        ` of ${formatAmount(resource, limit)}`
      )}
    </span>
  )
}

const WARNINGS = {
  close: {
    label: 'Close to the limit',
    icon: TriangleAlert,
    className: 'bg-warning-muted text-warning-foreground',
  },
  reached: {
    label: 'Limit reached',
    icon: CircleAlert,
    className: 'bg-danger-muted text-danger-foreground',
  },
}

interface UsageWarningProps {
  usage: QuotaUsage
  /** Shows only an icon, for a table. */
  compact?: boolean
}

/** Warns of a limit that is close or reached. */
export function UsageWarning({ usage, compact }: UsageWarningProps) {
  const state = usageState(usage)
  if (state !== 'close' && state !== 'reached') return null
  const { label, icon: Icon, className } = WARNINGS[state]
  return (
    <Badge
      className={cn(className, compact && 'px-1')}
      title={compact ? label : undefined}
    >
      <Icon aria-hidden />
      <span className={cn(compact && 'sr-only')}>{label}</span>
    </Badge>
  )
}

const FILL: Record<UsageState, string> = {
  ok: 'bg-primary',
  close: 'bg-warning',
  reached: 'bg-danger',
  unknown: '',
}

/** A bar of how much of the limit is in use. Without a limit there is none. */
export function UsageMeter({ usage }: { usage: QuotaUsage }) {
  const resource = usage.limit!.resource
  const limit = limitOf(usage.limit)
  if (limit === null || usage.usedUnknown) return null
  const used = Number(usage.used)
  const percent = used >= limit ? 100 : (used / limit) * 100
  return (
    <div
      role='meter'
      aria-label={QUOTA_RESOURCES[resource]?.label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(percent)}
      aria-valuetext={`${formatAmount(resource, used)} of ${formatAmount(resource, limit)}`}
      className='h-2 overflow-hidden rounded-full bg-muted'
    >
      <div
        className={cn('h-full rounded-full', FILL[usageState(usage)])}
        style={{ width: `${percent}%` }}
      />
    </div>
  )
}
