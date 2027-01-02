import type { QuotaExceeded } from '@/gen/agents/v1/quota_pb'
import { toast } from 'sonner'
import { UsageLink } from '@/components/request-error'
import { describeExceeded } from './quota'

// One ID for all of them, so that trying again does not pile them up.
const ID = 'quota-exceeded'

/** Says which limit refused a request. It stays until something succeeds. */
export function toastQuotaExceeded(exceeded: QuotaExceeded) {
  const { title, text } = describeExceeded(exceeded)
  toast.error(title, {
    id: ID,
    duration: Infinity,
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
