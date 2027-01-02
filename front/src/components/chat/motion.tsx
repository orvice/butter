import { useState } from 'react'
import { cn } from '@/lib/utils'
import styles from './motion.module.css'

// MorphText shows text and, when it changes, turns the old text into the new
// one in place. Only the current text is ever in the document.
export function MorphText({
  text,
  className,
}: {
  text: string
  className?: string
}) {
  const [shown, setShown] = useState<{ text: string; previous?: string }>({
    text,
  })
  if (shown.text !== text) setShown({ text, previous: shown.text })
  return (
    <span
      // A new element restarts the animation.
      key={shown.text}
      data-previous={shown.previous}
      className={cn(styles.morph, className)}
    >
      <span>{shown.text}</span>
    </span>
  )
}

export type SignalState =
  'idle' | 'running' | 'waiting' | 'failed' | 'done' | 'off'

// Signal is the mark for what an agent does: nothing, working, or waiting for
// an answer, and for how a run ended. In a list, where the accent asks for a
// person, nothing to say is off. It is decoration; the text next to it says
// the same.
export function Signal({
  state,
  className,
}: {
  state: SignalState
  className?: string
}) {
  return (
    <span
      aria-hidden
      data-state={state}
      className={cn(styles.signal, 'text-muted-foreground/60', className)}
    >
      <span />
      <span />
      <span />
    </span>
  )
}
