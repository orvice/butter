import { Link } from '@tanstack/react-router'
import type { WorkStationItem } from '@/gen/agents/v1/workstation_pb'
import type { WorkStationSearch } from '@/routes/_authenticated/work-station'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Skeleton } from '@/components/ui/skeleton'
import { Ago, Assignees, ItemStatusBadge, ProviderIcon } from './parts'

const FRAME = 'divide-y overflow-hidden rounded-[0.6rem] bg-card shadow-card'

// Three lines in narrow content, one line with columns in wide content: the
// sidebar counts, so this goes by the container. The DOM order is the reading
// order of both.
const ROW = cn(
  'grid items-center gap-x-3 gap-y-1 px-4 py-3 text-sm',
  "grid-cols-[auto_minmax(0,1fr)_auto] [grid-template-areas:'icon_id_time''title_title_title''meta_meta_meta']",
  "@4xl/content:grid-cols-[auto_11rem_minmax(0,1fr)_7rem_9rem_4.5rem] @4xl/content:py-2.5 @4xl/content:[grid-template-areas:'icon_id_title_status_who_time']"
)

export function ItemList({
  items,
  search,
  now,
  busy,
  byCreated,
  onOpen,
}: {
  items: WorkStationItem[]
  search: WorkStationSearch
  now: number
  /** The items are still the ones of the last filters. */
  busy: boolean
  /** The list is in this order, so the rows show this time. */
  byCreated: boolean
  onOpen: (row: HTMLElement) => void
}) {
  return (
    <ul
      aria-label='Work items'
      aria-busy={busy}
      className={cn(FRAME, 'transition-opacity', busy && 'opacity-60')}
    >
      {items.map((item) => (
        <li key={item.id}>
          <Link
            to='/work-station'
            search={{ ...search, item: item.id }}
            resetScroll={false}
            onClick={(event) => {
              // A modified click opens the item somewhere else.
              if (event.metaKey || event.ctrlKey || event.shiftKey) return
              onOpen(event.currentTarget)
            }}
            className={cn(
              ROW,
              'outline-offset-[-2px] hover:bg-muted/50 focus-visible:outline-2 focus-visible:outline-ring'
            )}
          >
            <span className='inline-flex [grid-area:icon]'>
              <ProviderIcon provider={item.provider} />
            </span>
            <span
              className='flex min-w-0 text-muted-foreground [grid-area:id]'
              title={`${item.scopeName} ${item.identifier}`}
            >
              {/* The number names an item only together with its repository. */}
              {item.identifier.startsWith('#') && (
                <span className='me-1 truncate'>{item.scopeName}</span>
              )}
              <span className='shrink-0 tabular-nums'>{item.identifier}</span>
            </span>
            <span className='flex min-w-0 items-center gap-2 [grid-area:title]'>
              <span
                className='line-clamp-2 min-w-0 font-medium break-words @4xl/content:line-clamp-1 @4xl/content:break-all'
                title={item.title}
              >
                {item.title}
              </span>
              {item.draft && <Badge variant='outline'>Draft</Badge>}
              <Labels labels={item.labels} />
            </span>
            <span className='flex min-w-0 items-center gap-2 [grid-area:meta] @4xl/content:contents'>
              <span className='inline-flex min-w-0 @4xl/content:[grid-area:status]'>
                <ItemStatusBadge item={item} />
              </span>
              <span className='inline-flex min-w-0 @4xl/content:[grid-area:who]'>
                <Assignees people={item.assignees} />
              </span>
            </span>
            <span className='text-end whitespace-nowrap text-muted-foreground [grid-area:time]'>
              {byCreated ? (
                <Ago at={item.sourceCreatedAt} now={now} what='Created' />
              ) : (
                <Ago at={item.sourceUpdatedAt} now={now} what='Updated' />
              )}
            </span>
          </Link>
        </li>
      ))}
    </ul>
  )
}

function Labels({ labels }: { labels: string[] }) {
  if (!labels.length) return null
  return (
    <span
      className='hidden shrink-0 items-center gap-1 @5xl/content:inline-flex'
      title={labels.join(', ')}
    >
      {labels.slice(0, 2).map((label) => (
        <Badge
          key={label}
          variant='outline'
          className='max-w-28 font-normal text-muted-foreground'
        >
          <span className='truncate'>{label}</span>
        </Badge>
      ))}
      {labels.length > 2 && (
        <span className='text-xs text-muted-foreground'>
          +{labels.length - 2}
        </span>
      )}
    </span>
  )
}

export function ItemListSkeleton() {
  return (
    <div role='status' className={FRAME}>
      <span className='sr-only'>Loading work items…</span>
      {Array.from({ length: 8 }, (_, row) => (
        <div key={row} className='px-4 py-3'>
          <Skeleton className='h-5 w-full' />
        </div>
      ))}
    </div>
  )
}
