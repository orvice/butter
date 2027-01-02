import {
  useContext,
  useEffect,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type FocusEvent,
  type KeyboardEvent,
  type PointerEvent,
  type ReactNode,
} from 'react'
import { ChevronDown, CornerDownLeft } from 'lucide-react'
import { createPortal } from 'react-dom'
import { cn } from '@/lib/utils'
import { MorphText } from '@/components/chat/motion'
import { ComposerAction } from './composer-action'
import { matchingOptions, stepOption, type DialOption } from './dial-options'
import styles from './dial-picker.module.css'
import { DialActionSlot } from './dial-slot'

// A dial picks one of many without covering the page with a menu: what
// stands above the composer goes out of focus, and the options pass under a
// needle there, as on a tuner. It is turned by swiping or dragging the tape,
// by the arrow keys, or by typing, which keeps the options that match.
// Nothing is picked until Enter, the Use button, which takes Send's place, or
// a click on an option.

// The width of an option on the tape, as --cell in the styles.
const CELL = 128

const finePointer = () => window.matchMedia('(pointer: fine)').matches
const stillness = () =>
  window.matchMedia('(prefers-reduced-motion: reduce)').matches

export function DialPicker({
  label,
  listLabel,
  noun,
  options,
  value,
  onPick,
  placeholder,
  triggerIcon,
  triggerRole,
  triggerTestId,
  disabled = false,
}: {
  // label names the trigger, and listLabel the options.
  label: string
  listLabel: string
  // noun is what the options are, for "No agents match".
  noun: string
  options: readonly DialOption[]
  value: string | null
  onPick: (value: string) => void
  // placeholder is what the trigger says when nothing is picked.
  placeholder: string
  triggerIcon?: ReactNode
  triggerRole?: 'combobox'
  triggerTestId?: string
  disabled?: boolean
}) {
  const [wanted, setOpen] = useState(false)
  const open = wanted && !disabled
  // The stage stays until its closing animation ended.
  const [staged, setStaged] = useState(false)
  if (open && !staged) setStaged(true)
  const [active, setActive] = useState<string | null>(value)
  const [query, setQuery] = useState('')
  const triggerRef = useRef<HTMLButtonElement>(null)
  const stageRef = useRef<HTMLDivElement>(null)
  const useButtonRef = useRef<HTMLButtonElement>(null)
  const actionSlot = useContext(DialActionSlot)
  const listId = useId()

  const matches = useMemo(
    () => matchingOptions(options, query),
    [options, query]
  )
  const current = matches.find((o) => o.value === active) ?? matches[0]
  const picked = options.find((o) => o.value === value)
  const shown = (open && current) || picked

  // Focus that leaves the dial closes it, and so does a press elsewhere:
  // on a touch screen that moves no focus. Another window taking the focus
  // does not.
  const holds = (target: EventTarget | null) =>
    target instanceof Node &&
    [stageRef, triggerRef, useButtonRef].some((r) =>
      r.current?.contains(target)
    )
  const handleBlur = (e: FocusEvent) => {
    if (document.activeElement === e.target || holds(e.relatedTarget)) return
    setOpen(false)
  }
  useEffect(() => {
    if (!open) return
    const closeElsewhere = (e: globalThis.PointerEvent) => {
      if (!holds(e.target)) setOpen(false)
    }
    document.addEventListener('pointerdown', closeElsewhere)
    return () => document.removeEventListener('pointerdown', closeElsewhere)
  }, [open])

  const show = () => {
    setActive(value)
    setQuery('')
    setOpen(true)
  }

  const pick = (option: DialOption | undefined) => {
    if (!option || option.disabled) return
    setActive(option.value)
    setOpen(false)
    onPick(option.value)
    // The next thing is to write. On a touch screen that would bring up the
    // keyboard, so there it waits for a tap.
    const message = triggerRef.current
      ?.closest('[data-composer]')
      ?.querySelector('textarea')
    if (message && !message.disabled && finePointer()) message.focus()
    else triggerRef.current?.focus({ preventScroll: true })
  }

  const handleKeyDown = (e: KeyboardEvent) => {
    // Enter and the arrows belong to an input method while it composes.
    if (e.nativeEvent.isComposing || e.keyCode === 229) return
    switch (e.key) {
      case 'Enter':
        pick(current)
        break
      case 'Escape':
        setOpen(false)
        triggerRef.current?.focus({ preventScroll: true })
        break
      case 'ArrowRight':
      case 'ArrowDown':
      case 'ArrowLeft':
      case 'ArrowUp':
      case 'Home':
      case 'End': {
        const next = stepOption(matches, current, e.key)
        if (next) setActive(next.value)
        break
      }
      default:
        return
    }
    e.preventDefault()
    e.stopPropagation()
  }

  return (
    <>
      <button
        ref={triggerRef}
        type='button'
        role={triggerRole}
        disabled={disabled}
        aria-label={triggerRole ? label : undefined}
        aria-haspopup='listbox'
        aria-expanded={open}
        aria-controls={open ? listId : undefined}
        data-testid={triggerTestId}
        // Keeps the focus in the dial, which a click here closes.
        onPointerDown={(e) => open && e.preventDefault()}
        onMouseDown={(e) => open && e.preventDefault()}
        onClick={() => (open ? setOpen(false) : show())}
        onKeyDown={(e) => {
          if (open || (e.key !== 'ArrowDown' && e.key !== 'ArrowUp')) return
          e.preventDefault()
          show()
        }}
        className={cn(
          'inline-flex h-8 min-w-0 touch-manipulation items-center gap-1.5 rounded-lg px-2 text-[0.8rem] font-medium transition-colors outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-60',
          !shown && 'text-muted-foreground'
        )}
      >
        {triggerIcon}
        <MorphText text={shown?.label ?? placeholder} className='min-w-0' />
        <ChevronDown
          aria-hidden
          className={cn(
            'size-3 shrink-0 text-muted-foreground transition-transform duration-200',
            open && 'rotate-180'
          )}
        />
      </button>

      {staged && (
        <div
          ref={stageRef}
          inert={!open}
          data-dial={open ? 'open' : 'closing'}
          className={styles.stage}
          onKeyDown={handleKeyDown}
          onBlur={handleBlur}
          onAnimationEnd={(e) => {
            if (!open && e.target === e.currentTarget) setStaged(false)
          }}
        >
          <div aria-hidden className={styles.glow} />
          <Headline
            listId={listId}
            listLabel={listLabel}
            options={matches}
            current={current}
            query={query}
            onQuery={setQuery}
          />
          <p className='mx-auto mt-1 h-5 max-w-md truncate px-4 text-center text-xs text-muted-foreground'>
            {current ? current.detail : `No ${noun} match “${query}”.`}
          </p>
          <Tape
            id={listId}
            label={listLabel}
            options={matches}
            current={current}
            onTurn={setActive}
            onPick={pick}
          />
        </div>
      )}

      {open &&
        actionSlot &&
        createPortal(
          <ComposerAction
            ref={useButtonRef}
            disabled={!current || current.disabled}
            onPointerDown={(e) => e.preventDefault()}
            onMouseDown={(e) => e.preventDefault()}
            onBlur={handleBlur}
            onClick={() => pick(current)}
            primary
          >
            Use
            <CornerDownLeft className='size-3.5' />
          </ComposerAction>,
          actionSlot
        )}
    </>
  )
}

// Headline is the option under the needle in large type. Typing takes its
// place with what was typed.
function Headline({
  listId,
  listLabel,
  options,
  current,
  query,
  onQuery,
}: {
  listId: string
  listLabel: string
  options: readonly DialOption[]
  current: DialOption | undefined
  query: string
  onQuery: (query: string) => void
}) {
  const inputRef = useRef<HTMLInputElement>(null)
  // On a touch screen the keyboard would take the room the dial needs, so
  // typing waits for a tap on the headline.
  useEffect(() => {
    const target = finePointer()
      ? inputRef.current
      : document.getElementById(listId)
    target?.focus({ preventScroll: true })
  }, [listId])
  return (
    <div className='relative h-9 text-center text-2xl leading-9 font-semibold tracking-tight'>
      {!query && (
        <div aria-hidden className='px-4'>
          <MorphText text={current?.label ?? ''} />
        </div>
      )}
      <input
        ref={inputRef}
        role='combobox'
        aria-label={`Search ${listLabel.toLowerCase()}`}
        aria-expanded
        aria-controls={listId}
        aria-autocomplete='list'
        aria-activedescendant={
          current && optionId(listId, options.indexOf(current))
        }
        autoComplete='off'
        spellCheck={false}
        value={query}
        onChange={(e) => onQuery(e.target.value)}
        className={cn(
          'absolute inset-0 w-full bg-transparent px-4 text-center outline-none',
          !query && 'caret-transparent'
        )}
      />
    </div>
  )
}

const optionId = (listId: string, index: number) => `${listId}-${index}`

// Tape is the options side by side, the current one under the needle. It is
// a scroller that snaps to them, so a swipe has the feel of any other. Turned
// by the person, it reports the option under the needle; when the current
// option changes otherwise, it moves there.
function Tape({
  id,
  label,
  options,
  current,
  onTurn,
  onPick,
}: {
  id: string
  label: string
  options: readonly DialOption[]
  current: DialOption | undefined
  onTurn: (value: string) => void
  onPick: (option: DialOption) => void
}) {
  const ref = useRef<HTMLDivElement>(null)
  // Where the tape is on its way to by itself. The options it passes on the
  // way are not turned to.
  const heading = useRef<number | null>(null)
  const moved = useRef(false)
  const drag = useRef<{ x: number; left: number; moved: boolean } | null>(null)

  const moveTo = (index: number, behavior: ScrollBehavior) => {
    const tape = ref.current
    if (!tape) return
    const left = index * CELL
    heading.current = Math.abs(tape.scrollLeft - left) < 1 ? null : left
    tape.scrollTo({ left, behavior: stillness() ? 'instant' : behavior })
  }

  const index = current ? options.indexOf(current) : -1
  useLayoutEffect(() => {
    const tape = ref.current
    if (!tape || index < 0) return
    // The person turned it here; it comes to rest by itself.
    if (
      moved.current &&
      heading.current === null &&
      Math.round(tape.scrollLeft / CELL) === index
    ) {
      return
    }
    moveTo(index, moved.current ? 'smooth' : 'instant')
    moved.current = true
  }, [index, options])

  const takeOver = () => {
    heading.current = null
  }

  const handleScroll = () => {
    const tape = ref.current
    if (!tape) return
    if (heading.current !== null) {
      if (Math.abs(tape.scrollLeft - heading.current) < 2) takeOver()
      return
    }
    const at = Math.round(tape.scrollLeft / CELL)
    const option = options[Math.min(Math.max(at, 0), options.length - 1)]
    if (option && option !== current) onTurn(option.value)
  }

  // A touch swipes the tape natively; a mouse drags it.
  const handlePointerDown = (e: PointerEvent<HTMLDivElement>) => {
    takeOver()
    if (e.pointerType !== 'mouse' || e.button !== 0) return
    drag.current = {
      x: e.clientX,
      left: e.currentTarget.scrollLeft,
      moved: false,
    }
  }
  const handlePointerMove = (e: PointerEvent<HTMLDivElement>) => {
    const from = drag.current
    if (!from) return
    const tape = e.currentTarget
    if (!from.moved) {
      if (Math.abs(e.clientX - from.x) < 4) return
      from.moved = true
      // The click that ends the drag then goes to the tape, not an option.
      tape.setPointerCapture(e.pointerId)
      tape.dataset.dragging = ''
    }
    tape.scrollLeft = from.left + from.x - e.clientX
  }
  const handlePointerEnd = (e: PointerEvent<HTMLDivElement>) => {
    const from = drag.current
    drag.current = null
    if (!from?.moved) return
    const tape = e.currentTarget
    const { scrollLeft } = tape
    delete tape.dataset.dragging
    // Snapping jumps; the tape is to glide to its place.
    tape.scrollLeft = scrollLeft
    moveTo(Math.round(scrollLeft / CELL), 'smooth')
  }

  return (
    <div className='relative mt-2' dir='ltr'>
      <div
        ref={ref}
        id={id}
        role='listbox'
        aria-label={label}
        tabIndex={-1}
        className={styles.tape}
        onScroll={handleScroll}
        onWheel={takeOver}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerEnd}
        onPointerCancel={handlePointerEnd}
      >
        {options.map((option, i) => {
          const selected = option === current
          const heads = option.group && option.group !== options[i - 1]?.group
          return (
            <div
              key={option.value}
              id={optionId(id, i)}
              role='option'
              aria-label={option.name ?? option.label}
              aria-selected={selected}
              aria-disabled={option.disabled || undefined}
              data-testid={option.testId}
              onClick={() => onPick(option)}
              className={cn(
                styles.cell,
                'group/cell cursor-pointer text-muted-foreground transition-colors hover:text-foreground',
                selected && 'text-foreground',
                option.disabled && 'cursor-not-allowed opacity-50'
              )}
            >
              <span
                aria-hidden
                className='absolute inset-x-0 top-0 flex h-5 items-center justify-center truncate text-[0.65rem] text-muted-foreground'
              >
                {option.icon ?? (heads ? option.group : null)}
              </span>
              <span aria-hidden className={styles.ticks} />
              <span
                aria-hidden
                className='block truncate px-1.5 pt-2 pb-1 text-center text-xs'
              >
                {option.label}
              </span>
            </div>
          )
        })}
      </div>
      <div aria-hidden className={styles.needle} />
    </div>
  )
}
