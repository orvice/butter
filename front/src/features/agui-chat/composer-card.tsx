import { useState, type ReactNode } from 'react'
import { Signal, type SignalState } from '@/components/chat/motion'
import { DialActionSlot } from './dial-slot'

// The composer is one card in an open thread and in the new-chat draft: the
// message on top, and a line under it that says on the left what the message
// goes to and on the right what Enter does.

// COMPOSER_CARD is the card's look. The element also needs data-composer,
// which a dial finds the message by.
export const COMPOSER_CARD =
  'chat-composer group/composer relative rounded-2xl border border-border/70 bg-card shadow-sm transition-[border-color,box-shadow] duration-200 focus-within:border-foreground/25 focus-within:shadow-md'

export const COMPOSER_INPUT =
  'block max-h-48 min-h-11 w-full resize-none scrollbar-thin bg-transparent px-4 pt-3 pb-1 text-[0.9rem] leading-6 outline-none placeholder:text-muted-foreground/75 disabled:cursor-not-allowed'

// ComposerFooter is that line. children stand next to the signal; action is
// the button at its end, whose place an open dial's Use button takes.
export function ComposerFooter({
  signal,
  children,
  tools,
  action,
}: {
  signal: SignalState
  children: ReactNode
  tools: ReactNode
  action: ReactNode
}) {
  const [slot, setSlot] = useState<HTMLElement | null>(null)
  return (
    <DialActionSlot value={slot}>
      <div className='flex items-center gap-1 py-2 ps-4 pe-2'>
        <Signal state={signal} className='me-0.5' />
        {children}
        <div className='ms-auto flex shrink-0 items-center gap-1'>
          {tools}
          <div ref={setSlot} className='contents' />
          <div className='contents group-has-data-[dial=open]/composer:hidden'>
            {action}
          </div>
        </div>
      </div>
    </DialActionSlot>
  )
}
