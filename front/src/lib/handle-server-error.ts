import { ConnectError } from '@connectrpc/connect'
import { toast } from 'sonner'
import { quotaExceeded } from './quota'
import { toastQuotaExceeded } from './quota-toast'

export function handleServerError(error: unknown) {
  if (import.meta.env.DEV) {
    // eslint-disable-next-line no-console
    console.log(error)
  }

  const exceeded = quotaExceeded(error)
  if (exceeded) {
    toastQuotaExceeded(exceeded)
    return
  }

  let errMsg = 'Something went wrong!'

  if (error instanceof ConnectError && error.rawMessage.length > 0) {
    errMsg = error.rawMessage
  }

  toast.error(errMsg)
}
