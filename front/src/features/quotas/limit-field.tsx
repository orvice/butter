import { useId, type ReactNode } from 'react'
import { QuotaResource } from '@/gen/agents/v1/quota_pb'
import { QUOTA_RESOURCES } from '@/lib/quota'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  COUNT_PATTERN,
  SIZE_PATTERN,
  SIZE_UNITS,
  type LimitDraft,
  type SizeUnit,
} from './limits'

interface LimitFieldProps {
  resource: QuotaResource
  draft: LimitDraft
  onChange: (draft: LimitDraft) => void
  /** What helps to decide, next to the fields. */
  hint: ReactNode
  /** The label of the choice to follow the global limit, if there is one. */
  globalLabel?: string
}

/** Edits the limit on one resource. */
export function LimitField({
  resource,
  draft,
  onChange,
  hint,
  globalLabel,
}: LimitFieldProps) {
  const id = useId()
  const info = QUOTA_RESOURCES[resource]
  const isSize = resource === QuotaResource.STORAGE_BYTES
  if (!info) return null // of a newer server
  const { label, description } = info

  return (
    <div
      role='group'
      aria-labelledby={`${id}-label`}
      aria-describedby={`${id}-description`}
      className='flex flex-col gap-3 py-4 first:pt-0 last:pb-0 sm:flex-row sm:items-center sm:justify-between sm:gap-6'
    >
      <div className='min-w-0'>
        <div id={`${id}-label`} className='text-sm font-medium'>
          {label}
        </div>
        <p
          id={`${id}-description`}
          className='mt-0.5 text-xs leading-5 text-muted-foreground'
        >
          {description}
        </p>
      </div>
      <div className='shrink-0 space-y-1.5 sm:w-80'>
        <div className='flex gap-2'>
          <Select
            value={draft.choice}
            onValueChange={(choice) =>
              onChange({ ...draft, choice: choice as LimitDraft['choice'] })
            }
          >
            <SelectTrigger
              aria-label={label}
              aria-describedby={`${id}-hint`}
              className='min-w-0 flex-1'
            >
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {globalLabel && (
                <SelectItem value='global'>{globalLabel}</SelectItem>
              )}
              <SelectItem value='unlimited'>Unlimited</SelectItem>
              <SelectItem value='max'>At most</SelectItem>
            </SelectContent>
          </Select>
          {draft.choice === 'max' && (
            <Input
              inputMode={isSize ? 'decimal' : 'numeric'}
              autoComplete='off'
              required
              pattern={isSize ? SIZE_PATTERN : COUNT_PATTERN}
              title={
                isSize ? 'A number, 0 or more' : 'A whole number, 0 or more'
              }
              aria-label={`${label}, at most`}
              className='w-24 text-end tabular-nums'
              value={draft.amount}
              onChange={(event) =>
                onChange({ ...draft, amount: event.target.value.trim() })
              }
            />
          )}
          {draft.choice === 'max' && isSize && (
            <Select
              value={draft.unit}
              onValueChange={(unit) =>
                onChange({ ...draft, unit: unit as SizeUnit })
              }
            >
              <SelectTrigger aria-label={`${label}, unit`} className='w-20'>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {Object.keys(SIZE_UNITS).map((unit) => (
                  <SelectItem key={unit} value={unit}>
                    {unit}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}
        </div>
        <p id={`${id}-hint`} className='text-xs text-muted-foreground'>
          {hint}
        </p>
      </div>
    </div>
  )
}
