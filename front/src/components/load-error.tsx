import { ConnectError } from '@connectrpc/connect'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'

interface LoadErrorProps {
  title: string
  error: Error
  isRetrying?: boolean
  onRetry: () => void
}

/** Says what could not be loaded and why, and offers to try again. */
export function LoadError({
  title,
  error,
  isRetrying,
  onRetry,
}: LoadErrorProps) {
  return (
    <Alert variant='destructive' className='mb-4'>
      <AlertTitle>{title}</AlertTitle>
      <AlertDescription className='wrap-anywhere'>
        {ConnectError.from(error).rawMessage}
        <Button
          type='button'
          variant='outline'
          size='sm'
          disabled={isRetrying}
          onClick={onRetry}
        >
          Try again
        </Button>
      </AlertDescription>
    </Alert>
  )
}
