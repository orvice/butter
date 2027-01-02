import type { RefObject } from 'react'
import { QuotaResource } from '@/gen/agents/v1/quota_pb'
import { formatAmount, formatLimit, QUOTA_RESOURCES } from '@/lib/quota'
import { ConfirmDialog } from '@/components/confirm-dialog'
import type { LoweredLimit } from './limits'

/** What it means to use more than a limit allows. */
function consequence(resource: QuotaResource): string {
  switch (resource) {
    case QuotaResource.WORKSPACES_PER_USER:
      return 'Users who created more than that keep their workspaces, but cannot create another one. Who they are is not shown here.'
    case QuotaResource.STORAGE_BYTES:
      return 'Nothing is deleted there, but no more files and images can be saved. Files that exist may not be changeable either, until something is deleted.'
    case QuotaResource.CONCURRENT_RUNS:
    case QuotaResource.RUNS_PER_DAY:
      return 'Runs that are going on are not stopped, but no new one starts there until the number is below the limit.'
    default:
      return 'Nothing is deleted there, but nothing new can be added until the number is below the limit.'
  }
}

interface LowerDialogProps {
  limits: LoweredLimit[]
  /** The form that asks, which has the focus again afterwards. */
  form: RefObject<HTMLFormElement | null>
  isSaving: boolean
  onConfirm: () => void
  onCancel: () => void
}

/** Shows before limits are lowered who already uses more than they allow. */
export function LowerDialog({
  limits,
  form,
  isSaving,
  onConfirm,
  onCancel,
}: LowerDialogProps) {
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && !isSaving && onCancel()}
      onCloseAutoFocus={(event) => {
        event.preventDefault()
        form.current?.focus({ preventScroll: true })
      }}
      className='max-h-[calc(100dvh-2rem)] overflow-y-auto'
      title='Lower these limits?'
      desc={
        limits.some(({ over }) => over.length > 0)
          ? 'More is in use than they allow.'
          : 'More may be in use than they allow.'
      }
      confirmText={isSaving ? 'Saving…' : 'Save anyway'}
      isLoading={isSaving}
      handleConfirm={onConfirm}
    >
      <div className='space-y-5 text-sm'>
        {limits.map(({ resource, from, to, over }) => {
          const label = QUOTA_RESOURCES[resource]?.label
          return (
            <section key={resource} className='space-y-2'>
              <h3 className='font-medium'>
                {label}: {formatLimit(resource, to)}{' '}
                <span className='font-normal text-muted-foreground'>
                  (was {formatLimit(resource, from)})
                </span>
              </h3>
              {over.length > 0 && (
                <>
                  <p>
                    {over.length === 1
                      ? '1 workspace uses more:'
                      : `${over.length} workspaces use more:`}
                  </p>
                  {/* Focusable, so that the keyboard can scroll it. */}
                  <ul
                    tabIndex={0}
                    aria-label={`Workspaces over the limit: ${label}`}
                    className='max-h-40 divide-y overflow-y-auto rounded-md border focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none'
                  >
                    {over.map(({ id, name, slug, used }) => (
                      <li
                        key={id}
                        className='flex justify-between gap-3 px-3 py-1.5'
                      >
                        <span className='min-w-0 truncate'>
                          {name}{' '}
                          <span className='text-muted-foreground'>{slug}</span>
                        </span>
                        <span className='shrink-0 tabular-nums'>
                          {formatAmount(resource, used)}
                        </span>
                      </li>
                    ))}
                  </ul>
                </>
              )}
              <p className='text-muted-foreground'>{consequence(resource)}</p>
            </section>
          )
        })}
      </div>
    </ConfirmDialog>
  )
}
