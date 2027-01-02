import type { ReactNode } from 'react'
import { Link, type LinkProps } from '@tanstack/react-router'
import { cn } from '@/lib/utils'
import { Signal, type SignalState } from '@/components/chat/motion'

// Rows is a list on one surface. A Row says how something stands (its
// signal), what it is, and when or how much; what can be done with it comes
// last. Colour is only in the signal.
export function Rows({
  label,
  children,
  className,
}: {
  label?: string
  children: ReactNode
  className?: string
}) {
  return (
    <ul
      aria-label={label}
      className={cn(
        'divide-y divide-border overflow-hidden rounded-xl border bg-card',
        className
      )}
    >
      {children}
    </ul>
  )
}

export function Row({
  signal,
  title,
  detail,
  meta,
  actions,
  link,
}: {
  signal: SignalState
  title: ReactNode
  detail?: ReactNode
  meta?: ReactNode
  actions?: ReactNode
  // link is where the whole row leads. A row with actions has none.
  link?: LinkProps
}) {
  const content = (
    <>
      <Signal state={signal} />
      <div className='min-w-0 flex-1'>
        <p className='truncate text-sm font-medium max-sm:line-clamp-2 max-sm:whitespace-normal'>
          {title}
        </p>
        {detail && (
          <p className='truncate text-[0.8rem] text-muted-foreground'>
            {detail}
          </p>
        )}
      </div>
      {meta && (
        <span className='shrink-0 font-mono text-xs text-muted-foreground tabular-nums'>
          {meta}
        </span>
      )}
      {actions && (
        <div className='flex shrink-0 items-center gap-2 max-sm:basis-full max-sm:ps-6'>
          {actions}
        </div>
      )}
    </>
  )
  const layout = 'flex items-center gap-x-3.5 gap-y-2 px-4 py-3'
  return (
    <li>
      {link ? (
        <Link
          {...link}
          className={cn(
            layout,
            'transition-colors outline-none hover:bg-muted/50 focus-visible:bg-muted/50 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset'
          )}
        >
          {content}
        </Link>
      ) : (
        <div className={cn(layout, 'max-sm:flex-wrap')}>{content}</div>
      )}
    </li>
  )
}
