import type { PlaneProcessingRecord } from '@/gen/agents/v1/plane_pb'
import { toast } from 'sonner'
import { usePlaneDelivery, useRetryPlaneDelivery } from '@/api/plane'
import { Code, ConnectError } from '@/api/transport'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { replyDeliveryKey } from './reply-delivery'

interface RetryReplyDialogProps {
  record: PlaneProcessingRecord
  open: boolean
  onClose: (sent: boolean) => void
  onCloseAutoFocus: (event: Event) => void
}

/**
 * Has the stored reply of a record sent to Plane once more. The person
 * confirms it, because Plane may have received the reply before.
 */
export function RetryReplyDialog({
  record,
  open,
  onClose,
  onCloseAutoFocus,
}: RetryReplyDialogProps) {
  const key = replyDeliveryKey(record)
  const { data: delivery, error: readError } = usePlaneDelivery(key, open)
  const retry = useRetryPlaneDelivery()

  const isGone =
    readError instanceof ConnectError && readError.code === Code.NotFound
  const isDelivered = delivery?.status === 'delivered'

  function close(sent: boolean) {
    retry.reset()
    onClose(sent)
  }

  function send() {
    retry.mutate(
      { key, owner: record.botUserId },
      {
        onSuccess: () => {
          toast.success('Plane confirmed the reply')
          close(true)
        },
      }
    )
  }

  let desc =
    'Butter sends the stored reply once more and does not run the agent again. If an earlier attempt did reach Plane, the reply appears there twice, so check the run in Plane first.'
  if (isGone) {
    desc = 'Butter no longer has this reply, so it cannot send it again.'
  } else if (isDelivered) {
    desc = 'Plane has confirmed this reply in the meantime.'
  }

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(next) => {
        // The result is shown here, so the dialog waits for it.
        if (!next && !retry.isPending) close(false)
      }}
      onCloseAutoFocus={onCloseAutoFocus}
      title='Send this reply again?'
      desc={desc}
      confirmText={retry.isPending ? 'Sending…' : 'Send again'}
      isLoading={retry.isPending}
      disabled={isGone || isDelivered}
      handleConfirm={send}
    >
      {delivery && !isDelivered && (
        <div className='space-y-1 text-sm wrap-anywhere text-muted-foreground'>
          <p>Attempts so far: {delivery.attempts}</p>
          {delivery.lastError && !retry.error && (
            <p>Last error: {delivery.lastError}</p>
          )}
        </div>
      )}
      {retry.isPending && (
        <p className='text-sm text-muted-foreground'>
          Waiting for Plane. This can take up to 30 seconds.
        </p>
      )}
      {retry.error && !isDelivered && (
        <Alert variant='destructive'>
          <AlertTitle>The retry was not confirmed</AlertTitle>
          <AlertDescription className='wrap-anywhere'>
            {ConnectError.from(retry.error).rawMessage}
          </AlertDescription>
        </Alert>
      )}
    </ConfirmDialog>
  )
}
