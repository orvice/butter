import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import type {
  WorkStationConnection,
  WorkStationItem,
} from '@/gen/agents/v1/workstation_pb'
import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError } from '@connectrpc/connect'
import { ExternalLink, MessageSquare } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { HtmlContent, MarkdownContent } from '@/components/markdown-content'
import {
  errorText,
  isApprovedLink,
  itemStatus,
  personName,
  providerName,
} from './labels'
import { Ago, ItemStatusBadge, ProviderIcon } from './parts'
import { POLL_INTERVAL, UNCACHED, type Station } from './use-station'

export function ItemSheet({
  station: { client, prefix },
  id,
  preview,
  connections,
  now,
  onClose,
  onClosed,
}: {
  station: Station
  /** The open item. Nothing is open without it. */
  id?: string
  /** What the list knows of it, for a title while the item loads. */
  preview?: WorkStationItem
  connections: WorkStationConnection[]
  now: number
  onClose: () => void
  onClosed: () => void
}) {
  const detail = useQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'detail', id],
    queryFn: ({ signal }) => client.getItem({ id: id ?? '' }, { signal }),
    enabled: !!id,
    refetchInterval: POLL_INTERVAL,
    retry: false,
  })
  // A failed read may mean that the source was taken back, so nothing read
  // before shows after it.
  const item = detail.error ? undefined : detail.data?.item
  const known = detail.error ? undefined : (item ?? preview)
  const gone =
    detail.error instanceof ConnectError && detail.error.code === Code.NotFound
  return (
    <Sheet open={!!id} onOpenChange={(open) => !open && onClose()}>
      <SheetContent
        className='w-full gap-0 overflow-y-auto sm:max-w-xl'
        onCloseAutoFocus={(event) => {
          event.preventDefault()
          onClosed()
        }}
      >
        <SheetHeader className='gap-2 border-b pe-12'>
          <SheetDescription className='flex min-w-0 items-center gap-2'>
            {known ? (
              <>
                <ProviderIcon provider={known.provider} />
                <span className='truncate'>
                  {known.scopeName} {known.identifier}
                </span>
              </>
            ) : (
              'Work item'
            )}
          </SheetDescription>
          <SheetTitle className='text-lg leading-snug break-words'>
            {known?.title ??
              (detail.error
                ? gone
                  ? 'Item unavailable'
                  : 'Unable to load this item'
                : 'Loading item…')}
          </SheetTitle>
          {item && (
            <div className='mt-1 flex flex-wrap gap-2'>
              <Button variant='outline' size='sm' asChild>
                <Link to='/chat' search={{ work_item: item.id }}>
                  <MessageSquare aria-hidden />
                  Ask an agent
                </Link>
              </Button>
              {isApprovedLink(item, connections) && (
                <Button variant='outline' size='sm' asChild>
                  <a href={item.url} target='_blank' rel='noopener noreferrer'>
                    Open on {providerName(item.provider)}
                    <ExternalLink aria-hidden />
                  </a>
                </Button>
              )}
            </div>
          )}
        </SheetHeader>
        <div className='p-4'>
          {detail.error ? (
            <div role='alert' className='space-y-3 text-sm'>
              <p>
                {gone
                  ? 'It is no longer shared with this workspace, or it ended more than 90 days ago.'
                  : errorText(detail.error)}
              </p>
              {!gone && (
                <Button
                  variant='outline'
                  size='sm'
                  onClick={() => void detail.refetch()}
                >
                  Try again
                </Button>
              )}
            </div>
          ) : item ? (
            <ItemDetail item={item} connections={connections} now={now} />
          ) : (
            <div className='space-y-3'>
              <Skeleton className='h-5 w-1/2' />
              <Skeleton className='h-5 w-2/3' />
              <Skeleton className='h-32 w-full' />
            </div>
          )}
        </div>
      </SheetContent>
    </Sheet>
  )
}

function ItemDetail({
  item,
  connections,
  now,
}: {
  item: WorkStationItem
  connections: WorkStationConnection[]
  now: number
}) {
  const sources = new Set(
    item.sources.map(
      ({ connectionId }) =>
        connections.find((c) => c.id === connectionId)?.name ?? connectionId
    )
  )
  const asNamed = itemStatus(item).toLowerCase() === item.rawState.toLowerCase()
  return (
    <div className='space-y-6'>
      <dl className='grid grid-cols-[auto_minmax(0,1fr)] gap-x-6 gap-y-2.5 text-sm'>
        <Field name='Status'>
          <span className='flex flex-wrap items-center gap-2'>
            <ItemStatusBadge item={item} />
            {item.draft && <Badge variant='outline'>Draft</Badge>}
            {item.rawState && !asNamed && (
              <span className='text-muted-foreground'>
                “{item.rawState}” on {providerName(item.provider)}
              </span>
            )}
          </span>
        </Field>
        <Field name='Assignees'>
          {item.assignees.map(personName).join(', ') || 'Unassigned'}
        </Field>
        {item.projectName && item.projectName !== item.scopeName && (
          <Field name='Project'>{item.projectName}</Field>
        )}
        <Field name='Labels'>
          {item.labels.length ? (
            <span className='flex flex-wrap gap-1'>
              {item.labels.map((label) => (
                <Badge key={label} variant='outline' className='font-normal'>
                  {label}
                </Badge>
              ))}
            </span>
          ) : (
            'None'
          )}
        </Field>
        <When name='Created' at={item.sourceCreatedAt} now={now} />
        <When name='Updated' at={item.sourceUpdatedAt} now={now} />
        <When name='Ended' at={item.endedAt} now={now} />
        <Field name='Shared through'>{[...sources].join(', ')}</Field>
      </dl>
      <section aria-label='Description' className='border-t pt-4'>
        {!item.descriptionAvailable ? (
          <p className='text-sm text-muted-foreground'>
            The source didn't provide a description.
          </p>
        ) : item.description.trim() ? (
          // Plane sends HTML, and the others send Markdown.
          item.provider === 'plane' ? (
            <HtmlContent content={item.description} className='break-words' />
          ) : (
            <MarkdownContent
              untrusted
              content={item.description}
              className='break-words'
            />
          )
        ) : (
          <p className='text-sm text-muted-foreground'>No description.</p>
        )}
      </section>
    </div>
  )
}

function Field({ name, children }: { name: string; children: ReactNode }) {
  return (
    <>
      <dt className='text-muted-foreground'>{name}</dt>
      <dd className='min-w-0 break-words'>{children}</dd>
    </>
  )
}

function When({
  name,
  at,
  now,
}: {
  name: string
  at?: Timestamp
  now: number
}) {
  if (!at) return null
  return (
    <Field name={name}>
      {timestampDate(at).toLocaleString()}{' '}
      <span className='text-muted-foreground'>
        (<Ago at={at} now={now} />)
      </span>
    </Field>
  )
}
