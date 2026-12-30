import { LinearAppCredentialState } from '@/gen/agents/v1/linear_pb'
import { TriangleAlert } from 'lucide-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'

export function CredentialStateBadge({
  state,
}: {
  state: LinearAppCredentialState
}) {
  if (state === LinearAppCredentialState.COMPLETE) {
    return <Badge variant='outline'>Secrets set</Badge>
  }
  return (
    <Badge variant='outline' className='text-muted-foreground'>
      Secrets missing
    </Badge>
  )
}

/**
 * Anyone admitted to a Linear App can drive its Agent. For a Pi or Cursor
 * Agent that means running commands on the ButterBox (ADR-0015 §10).
 */
export function BoxAgentWarning() {
  return (
    <Alert>
      <TriangleAlert className='h-4 w-4' />
      <AlertTitle>This Agent runs commands on a ButterBox</AlertTitle>
      <AlertDescription>
        Anyone admitted to this Linear App can make the Agent run commands on
        its box, including anything the box user can reach. Restrict the
        allowlist to people you would give that access.
      </AlertDescription>
    </Alert>
  )
}
