import type { ComponentProps } from 'react'
import { cn } from '@/lib/utils'

// ComposerAction is the one button at the end of the composer: Send, Stop,
// or a dial's Use. primary is the action Enter takes.
export function ComposerAction({
  primary = false,
  className,
  ...props
}: ComponentProps<'button'> & { primary?: boolean }) {
  return (
    <button
      type='button'
      className={cn(
        'inline-flex h-8 min-w-8 shrink-0 touch-manipulation items-center justify-center gap-1.5 rounded-lg px-2.5 text-[0.8rem] font-medium transition-[color,background-color,opacity,scale] duration-200 ease-out outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-card active:scale-[0.96] motion-reduce:active:scale-100 pointer-coarse:h-10 pointer-coarse:min-w-10',
        primary
          ? 'bg-primary text-primary-foreground hover:bg-primary/90 disabled:bg-transparent disabled:text-muted-foreground/60'
          : 'bg-muted text-foreground hover:bg-muted/70 disabled:opacity-50',
        className
      )}
      {...props}
    />
  )
}
