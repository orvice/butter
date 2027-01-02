import { Link } from '@tanstack/react-router'
import { Code, ConnectError } from '@connectrpc/connect'
import { X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { WorkItemText } from '@/components/chat/work-item-block'
import { errorText } from './labels'
import { ProviderIcon } from './parts'
import type { WorkItem } from './use-work-item'

/** The work item a new chat is about, with exactly what the agent will get. */
export function AboutWorkItem({
  workItem: { item, message, error, retry },
  onRemove,
}: {
  workItem: WorkItem
  onRemove: () => void
}) {
  const gone = error instanceof ConnectError && error.code === Code.NotFound
  return (
    <section
      aria-label='Work item'
      className='rounded-lg border border-border/70 bg-card text-sm'
    >
      <div className='flex items-center gap-2 py-1.5 ps-3 pe-1.5'>
        {item ? (
          <>
            <ProviderIcon provider={item.provider} />
            <Link
              to='/work-station'
              search={{ item: item.id }}
              className='min-w-0 flex-1 truncate underline-offset-4 hover:underline'
            >
              <span className='text-muted-foreground'>
                {item.scopeName} {item.identifier}
              </span>{' '}
              {item.title}
            </Link>
          </>
        ) : error ? (
          <p role='alert' className='min-w-0 flex-1'>
            {gone
              ? 'This work item is no longer available. Remove it to go on without it.'
              : `Unable to load the work item. ${errorText(error)}`}
          </p>
        ) : (
          <Skeleton className='h-5 flex-1' />
        )}
        {!!error && !gone && (
          <Button variant='outline' size='sm' onClick={retry}>
            Try again
          </Button>
        )}
        <Button
          variant='ghost'
          size='icon'
          className='size-8'
          aria-label='Remove the work item'
          onClick={onRemove}
        >
          <X aria-hidden />
        </Button>
      </div>
      {message && (
        <details className='border-t border-border/70'>
          <summary className='cursor-pointer px-3 py-1.5 text-xs text-muted-foreground'>
            Sent with your message
          </summary>
          <WorkItemText text={message} />
        </details>
      )}
    </section>
  )
}
