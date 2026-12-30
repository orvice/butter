import { useRef, useState } from 'react'
import {
  PlaneProcessingStatus,
  type PlaneProcessingRecord,
} from '@/gen/agents/v1/plane_pb'
import { timestampDate } from '@bufbuild/protobuf/wkt'
import { Send } from 'lucide-react'
import { usePlaneProcessingRecords } from '@/api/plane'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { canRetryReply } from './reply-delivery'
import { RetryReplyDialog } from './retry-reply-dialog'

/** How many records the card shows until all are asked for. */
const LATEST = 8

const labels: Record<number, string> = {
  [PlaneProcessingStatus.RECEIVED]: 'Received',
  [PlaneProcessingStatus.PROCESSING]: 'Processing',
  [PlaneProcessingStatus.SUCCEEDED]: 'Succeeded',
  [PlaneProcessingStatus.FAILED]: 'Failed',
  [PlaneProcessingStatus.CANCELLED]: 'Cancelled',
  [PlaneProcessingStatus.QUEUED]: 'Queued',
  [PlaneProcessingStatus.FAILED_UNCERTAIN]: 'Uncertain — review required',
}

function recordTime(record: PlaneProcessingRecord) {
  const value = record.updatedAt ?? record.receivedAt
  return value ? timestampDate(value).toLocaleString() : '—'
}

export function PlaneProcessingList() {
  const { data = [], isLoading, error } = usePlaneProcessingRecords()
  const { canManage } = useCanManageWorkspace()
  const [showAll, setShowAll] = useState(false)
  // Kept while the dialog closes, and when the record leaves the list.
  const [retried, setRetried] = useState<PlaneProcessingRecord>()
  const [isRetryOpen, setIsRetryOpen] = useState(false)
  const returnFocusTo = useRef<HTMLElement | null>(null)

  return (
    <Card>
      <CardHeader>
        <CardTitle className='text-base'>Plane processing</CardTitle>
        <p className='text-sm text-muted-foreground'>
          Prompt batches, actor provenance, execution and delivery outcomes.
        </p>
      </CardHeader>
      <CardContent>
        {isLoading && <p className='text-sm text-muted-foreground'>Loading…</p>}
        {error && (
          <p className='text-sm text-destructive'>
            Unable to load Plane processing records.
          </p>
        )}
        {!isLoading && !error && data.length === 0 && (
          <p className='text-sm text-muted-foreground'>
            No Plane activity yet.
          </p>
        )}
        <ul role='list' className='divide-y'>
          {(showAll ? data : data.slice(0, LATEST)).map((record) => (
            <li
              key={record.id}
              tabIndex={-1}
              className='grid grid-cols-[1fr_auto] gap-3 py-3 text-sm sm:grid-cols-[1fr_auto_auto]'
            >
              <div className='min-w-0'>
                <p className='truncate font-medium'>
                  {record.eventAction || record.eventType || 'Activity'}
                </p>
                <p className='truncate text-xs text-muted-foreground'>
                  {record.runId} · {record.activityId}
                </p>
                <p className='text-xs break-all text-muted-foreground'>
                  Actor: {record.actorUserId || 'unknown'} · Agent:{' '}
                  {record.agentId || '—'}
                </p>
                {record.invocationId && (
                  <p className='text-xs break-all text-muted-foreground'>
                    Invocation: {record.invocationId}
                  </p>
                )}
                {record.batchActivityIds.length > 1 && (
                  <p className='text-xs break-all text-muted-foreground'>
                    Batch: {record.batchActivityIds.join(', ')}
                  </p>
                )}
                {(record.queueConfirmationStatus ||
                  record.replyDeliveryStatus) && (
                  <p className='text-xs text-muted-foreground'>
                    Queue confirmation: {record.queueConfirmationStatus || '—'}{' '}
                    · Reply delivery: {record.replyDeliveryStatus || '—'}
                  </p>
                )}
                {record.memoryCaptureDisabledReason && (
                  <p className='text-xs text-muted-foreground'>
                    Memory capture disabled:{' '}
                    {record.memoryCaptureDisabledReason}
                  </p>
                )}
                {record.failureReason && (
                  <p className='truncate text-xs text-destructive'>
                    {record.failureReason}
                  </p>
                )}
              </div>
              <Badge
                className='self-start'
                variant={
                  record.status === PlaneProcessingStatus.FAILED ||
                  record.status === PlaneProcessingStatus.FAILED_UNCERTAIN
                    ? 'destructive'
                    : 'secondary'
                }
              >
                {labels[record.status] ?? 'Unknown'}
              </Badge>
              <time className='hidden text-xs text-muted-foreground sm:block'>
                {recordTime(record)}
              </time>
              {canManage && canRetryReply(record) && (
                <Button
                  type='button'
                  variant='outline'
                  size='sm'
                  className='col-span-full justify-self-start'
                  aria-label={`Retry reply to ${record.activityId}`}
                  onClick={(event) => {
                    returnFocusTo.current = event.currentTarget
                    setRetried(record)
                    setIsRetryOpen(true)
                  }}
                >
                  <Send aria-hidden className='size-4' />
                  Retry reply
                </Button>
              )}
            </li>
          ))}
        </ul>
        {data.length > LATEST && (
          <Button
            type='button'
            variant='ghost'
            size='sm'
            className='mt-2'
            onClick={() => setShowAll(!showAll)}
          >
            {showAll ? 'Show fewer' : `Show all ${data.length}`}
          </Button>
        )}
      </CardContent>
      {retried && (
        <RetryReplyDialog
          key={retried.id}
          record={retried}
          open={isRetryOpen}
          onClose={(sent) => {
            // A reply that was sent loses its button, so its record gets focus.
            if (sent) {
              returnFocusTo.current =
                returnFocusTo.current?.closest('li') ?? null
            }
            setIsRetryOpen(false)
          }}
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            returnFocusTo.current?.focus()
          }}
        />
      )}
    </Card>
  )
}
