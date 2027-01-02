import { Link } from '@tanstack/react-router'
import { ConnectError } from '@connectrpc/connect'
import { describeExceeded, quotaExceeded } from '@/lib/quota'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

interface UsageLinkProps {
  onClick?: () => void
}

/**
 * Opens the page that shows what the workspace uses of its limits, in a new
 * tab: what was refused is still to be sent from this one.
 */
export function UsageLink({ onClick }: UsageLinkProps) {
  return (
    <Link
      to='/usage'
      target='_blank'
      onClick={onClick}
      className='font-medium text-foreground underline underline-offset-4'
    >
      See usage<span className='sr-only'> (opens in a new tab)</span>
    </Link>
  )
}

interface RequestErrorProps {
  /** Says what did not happen. A limit has a title of its own. */
  title: string
  error: Error
  /** Whether the usage page can be opened from here. */
  linksToUsage?: boolean
}

/**
 * Says in a form or a dialog why its request failed. Toasts are out of reach
 * while a dialog is open, for the pointer as well as for the keyboard.
 */
export function RequestError({
  title,
  error,
  linksToUsage = true,
}: RequestErrorProps) {
  const exceeded = quotaExceeded(error)
  const notice = exceeded && describeExceeded(exceeded)
  return (
    <Alert variant='destructive'>
      <AlertTitle className='line-clamp-none'>
        {notice?.title ?? title}
      </AlertTitle>
      <AlertDescription className='wrap-anywhere'>
        {notice?.text ?? ConnectError.from(error).rawMessage}
        {notice && linksToUsage && <UsageLink />}
      </AlertDescription>
    </Alert>
  )
}
