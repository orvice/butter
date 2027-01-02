import type { ReactNode } from 'react'
import type { WorkStationItem } from '@/gen/agents/v1/workstation_pb'
import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt'
import { GitMerge, Plane, SquareKanban } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { OAuthProviderIcon } from '@/components/oauth-provider-icon'
import {
  initials,
  itemStatus,
  personName,
  providerName,
  timeAgo,
  type Tone,
} from './labels'

export function ProviderIcon({
  provider,
  className,
}: {
  provider: string
  className?: string
}) {
  const size = cn('size-4 shrink-0 text-muted-foreground', className)
  return (
    <span className='inline-flex' title={providerName(provider)}>
      {provider === 'github' ? (
        <OAuthProviderIcon provider='github' className={size} />
      ) : provider === 'linear' ? (
        <SquareKanban aria-hidden className={size} />
      ) : provider === 'plane' ? (
        <Plane aria-hidden className={size} />
      ) : (
        <GitMerge aria-hidden className={size} />
      )}
      <span className='sr-only'>{providerName(provider)}</span>
    </span>
  )
}

const STATUS_CLASSES: Record<string, string> = {
  IN_PROGRESS: 'bg-running-muted text-running-foreground',
  OPEN: 'bg-running-muted text-running-foreground',
  DONE: 'bg-success-muted text-success-foreground',
  MERGED: 'bg-success-muted text-success-foreground',
}

export function ItemStatusBadge({
  item,
}: {
  item: Pick<WorkStationItem, 'status' | 'rawState'>
}) {
  return (
    <Badge
      variant='secondary'
      className={cn('max-w-full shrink', STATUS_CLASSES[item.status])}
    >
      <span className='truncate'>{itemStatus(item)}</span>
    </Badge>
  )
}

const TONE_CLASSES: Record<Tone, string> = {
  ok: 'bg-success',
  syncing: 'bg-running',
  delayed: 'bg-warning',
  blocked: 'bg-danger',
  paused: 'bg-danger',
}

/** Always next to the words for it: the color alone says nothing. */
export function ToneDot({ tone }: { tone: Tone }) {
  return (
    <span
      aria-hidden
      className={cn('size-2 shrink-0 rounded-full', TONE_CLASSES[tone])}
    />
  )
}

export function Assignees({ people }: { people: string[] }) {
  if (!people.length)
    return <span className='text-muted-foreground'>Unassigned</span>
  const names = people.map(personName)
  return (
    <span
      className='inline-flex min-w-0 items-center gap-1.5'
      title={names.join(', ')}
    >
      <span
        aria-hidden
        className='flex size-5 shrink-0 items-center justify-center rounded-full bg-muted text-[0.625rem] font-medium'
      >
        {initials(names[0])}
      </span>
      <span className='truncate'>{names[0]}</span>
      {names.length > 1 && (
        <span className='shrink-0 text-muted-foreground'>
          +{names.length - 1}
        </span>
      )}
    </span>
  )
}

export function Ago({
  at,
  now,
  what = '',
}: {
  at?: Timestamp
  now: number
  /** What happened then, for the tooltip. */
  what?: string
}) {
  if (!at) return null
  const date = timestampDate(at)
  return (
    <time
      dateTime={date.toISOString()}
      title={`${what} ${date.toLocaleString()}`.trim()}
    >
      {timeAgo(date, now)}
    </time>
  )
}

/** What a list says instead of options, or below them. */
export function Note({ children }: { children: ReactNode }) {
  return (
    <p role='status' className='px-3 py-4 text-sm text-muted-foreground'>
      {children}
    </p>
  )
}
