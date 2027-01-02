import type { QuotaExceeded } from '@/gen/agents/v1/quota_pb'
import { toast } from 'sonner'
import { UsageLink } from '@/components/request-error'
import { describeExceeded } from './quota'

// One ID for all of them, so that trying again does not pile them up.
const ID = 'quota-exceeded'

/**
 * Says which limit refused a request, until something succeeds or after a
 * while: on a small screen it covers the button that was pressed.
 */
export function toastQuotaExceeded(exceeded: QuotaExceeded) {
  const { title, text } = describeExceeded(exceeded)
  toast.error(title, {
    id: ID,
    duration: 15_000,
    closeButton: true,
    description: (
      <>
        {text} <UsageLink onClick={dismissQuotaToast} />
      </>
    ),
  })
}

export function dismissQuotaToast() {
  toast.dismiss(ID)
}
