import type { ComponentProps, ReactNode } from 'react'
import { Search } from 'lucide-react'
import { cn } from '@/lib/utils'

// What stands above a list: a field that narrows it by words, and a choice of
// one of a few states.

export function ListTools({ children }: { children: ReactNode }) {
  return (
    <div className='mb-4 flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center sm:justify-between'>
      {children}
    </div>
  )
}

export function SearchField({
  value,
  onValueChange,
  className,
  ...props
}: Omit<ComponentProps<'input'>, 'value' | 'onChange' | 'type'> & {
  value: string
  onValueChange: (value: string) => void
}) {
  return (
    <div className={cn('relative w-full sm:max-w-xs', className)}>
      <Search className='pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground' />
      <input
        {...props}
        aria-label={props['aria-label'] ?? props.placeholder}
        value={value}
        onChange={(e) => onValueChange(e.target.value)}
        className='h-9 w-full rounded-lg border bg-card ps-9 pe-3 text-sm outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-2 focus-visible:ring-ring/25'
      />
    </div>
  )
}

export interface SegmentOption<T extends string> {
  value: T
  label: string
  icon?: ReactNode
  count?: number
}

export function Segmented<T extends string>({
  label,
  options,
  value,
  onValueChange,
  className,
}: {
  label: string
  options: readonly SegmentOption<T>[]
  value: T
  onValueChange: (value: T) => void
  className?: string
}) {
  return (
    <div
      role='group'
      aria-label={label}
      className={cn(
        'no-scrollbar flex max-w-full items-center gap-0.5 self-start overflow-x-auto rounded-lg border bg-card p-0.5',
        className
      )}
    >
      {options.map((option) => (
        <button
          key={option.value}
          type='button'
          aria-pressed={option.value === value}
          onClick={() => onValueChange(option.value)}
          className={cn(
            'inline-flex h-7.5 shrink-0 items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-colors outline-none focus-visible:ring-2 focus-visible:ring-ring [&_svg]:size-3.5',
            option.value === value
              ? 'bg-secondary text-secondary-foreground'
              : 'text-muted-foreground hover:text-foreground'
          )}
        >
          {option.icon}
          {option.label}
          {option.count !== undefined && (
            <span className='font-normal tabular-nums opacity-60'>
              {option.count}
            </span>
          )}
        </button>
      ))}
    </div>
  )
}
