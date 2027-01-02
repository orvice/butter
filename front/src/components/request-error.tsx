import { Link } from '@tanstack/react-router'
import { ConnectError } from '@connectrpc/connect'
import { describeExceeded, quotaExceeded } from '@/lib/quota'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'

interface UsageLinkProps {
  onClick?: () => void
}

/** Opens the page that shows what the workspace uses of its limits. */
export function UsageLink({ onClick }: UsageLinkProps) {
  return (
    <Link
      to='/usage'
      onClick={onClick}
      className='font-medium text-foreground underline underline-offset-4'
    >
      See usage
    </Link>
  )
}

interface RequestErrorProps {
  /** Says what did not happen. A limit has a title of its own. */
  title: string
  error: Error
  /** Whether the usage page can be opened from here. */
  linksToUsage?: boolean
  /** Runs when the link to the usage page is followed. */
  onLeave?: () => void
}

/**
 * Says in a form or a dialog why its request failed. Toasts are out of reach
 * while a dialog is open, for the pointer as well as for the keyboard.
 */
export function RequestError({
  title,
  error,
  linksToUsage = true,
  onLeave,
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
        {notice && linksToUsage && <UsageLink onClick={onLeave} />}
      </AlertDescription>
    </Alert>
  )
}
