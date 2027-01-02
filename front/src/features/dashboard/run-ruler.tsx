import { useState, type KeyboardEvent, type PointerEvent } from 'react'
import { cn } from '@/lib/utils'
import type { Hour } from './runs'

const BAR_HEIGHT = 72

const clock = (time: number) =>
  new Date(time).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })

const count = (n: number) => `${n} ${n === 1 ? 'run' : 'runs'}`

// RunRuler shows how many runs each of the last hours had, and how many of
// them failed. It reads like the dial in Chat: the needle stands at one hour,
// the current one until the pointer or the arrow keys move it, and the line
// on top says what that hour had.
export function RunRuler({ hours }: { hours: readonly Hour[] }) {
  const last = hours.length - 1
  // Counted from the current hour, which a new one does not move.
  const [back, setBack] = useState(0)
  const at = Math.max(0, last - back)
  const { start, runs, failed } = hours[at]
  const most = Math.max(...hours.map((h) => h.runs), 1)
  const height = (n: number) =>
    n === 0 ? 0 : Math.max(3, Math.round((n / most) * BAR_HEIGHT))
  const name = at === last ? 'This hour' : clock(start)

  const point = (e: PointerEvent<HTMLDivElement>) => {
    const box = e.currentTarget.getBoundingClientRect()
    const to = Math.floor(((e.clientX - box.left) / box.width) * hours.length)
    setBack(last - Math.min(Math.max(to, 0), last))
  }
  const handleKeyDown = (e: KeyboardEvent) => {
    const to = {
      ArrowLeft: at - 1,
      ArrowDown: at - 1,
      ArrowRight: at + 1,
      ArrowUp: at + 1,
      Home: 0,
      End: last,
    }[e.key]
    if (to === undefined) return
    e.preventDefault()
    setBack(last - Math.min(Math.max(to, 0), last))
  }

  return (
    <div className='rounded-xl border bg-card px-4 pt-4 pb-3 sm:px-5'>
      <p className='flex items-baseline gap-2.5' aria-hidden>
        <span className='text-xl font-semibold tracking-tight tabular-nums'>
          {name}
        </span>
        <span className='text-[0.8rem] text-muted-foreground'>
          {runs === 0 ? 'No runs' : count(runs)}
          {failed > 0 && (
            <>
              , <span className='text-danger-foreground'>{failed} failed</span>
            </>
          )}
        </span>
      </p>
      <div
        role='slider'
        tabIndex={0}
        aria-label='Hour'
        aria-valuemin={0}
        aria-valuemax={last}
        aria-valuenow={at}
        aria-valuetext={`${name}, ${count(runs)}, ${failed} failed`}
        onPointerDown={point}
        onPointerMove={point}
        onPointerLeave={() => setBack(0)}
        onKeyDown={handleKeyDown}
        className='relative mt-3 flex cursor-ew-resize touch-pan-y items-end rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-4 focus-visible:ring-offset-card'
        style={{ height: BAR_HEIGHT + 8 }}
      >
        {hours.map((hour, i) => (
          <div
            key={hour.start}
            className='flex flex-1 flex-col items-center gap-0.5'
          >
            <span
              className='w-[3px] rounded-full bg-danger'
              style={{ height: height(hour.failed) }}
            />
            <span
              className={cn(
                'w-[3px] rounded-full bg-muted-foreground/50 transition-colors',
                i === at && 'bg-foreground'
              )}
              // An hour without runs keeps a mark on the ruler.
              style={{
                height: Math.max(height(hour.runs - hour.failed), 2),
              }}
            />
          </div>
        ))}
        <span
          aria-hidden
          className='pointer-events-none absolute top-0 h-full w-0.5 -translate-x-1/2 rounded-full bg-signal transition-[left] duration-200 ease-out motion-reduce:transition-none'
          style={{ left: `${((at + 0.5) / hours.length) * 100}%` }}
        />
      </div>
      <div
        aria-hidden
        className='mt-2 flex justify-between font-mono text-xs text-muted-foreground tabular-nums'
      >
        {last > 0 && <span>{clock(hours[0].start)}</span>}
        {last >= 8 && <span>{clock(hours[Math.round(last / 2)].start)}</span>}
        <span>now</span>
      </div>
    </div>
  )
}
