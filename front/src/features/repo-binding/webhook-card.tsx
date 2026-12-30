import { useRef, useState } from 'react'
import { GitHostKind, type GitHost } from '@/gen/agents/v1/githost_pb'
import type { WorkspaceRepoBinding } from '@/gen/agents/v1/repobinding_pb'
import { Info, KeyRound, RefreshCw, Webhook } from 'lucide-react'
import { useGitHosts } from '@/api/git-hosts'
import { useConfigureWebhookSecret } from '@/api/repo-binding'
import { BASE_URL } from '@/api/transport'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { CopyField } from '@/components/copy-field'

/** What the Git host calls the two values, and where they go. */
function hostForm(host: GitHost | undefined) {
  if (host?.kind === GitHostKind.GITLAB) {
    return {
      url: 'URL',
      secret: 'Secret token',
      steps:
        'open Settings → Webhooks, add a webhook with these two values, and choose Push events as its trigger.',
    }
  }
  return {
    url: 'Payload URL',
    secret: 'Secret',
    steps:
      'open Settings → Webhooks, add a webhook with these two values, and choose “Just the push event”.',
  }
}

/**
 * Generates the secret with which the Git host reports pushes. The server
 * shows it only in the answer, so it lives in the mutation until the dialog
 * closes.
 */
export function WebhookCard({ binding }: { binding: WorkspaceRepoBinding }) {
  const { canManage, isLoading: isLoadingRole } = useCanManageWorkspace()
  const { data: hosts } = useGitHosts()
  const configure = useConfigureWebhookSecret()
  const [confirmOpen, setConfirmOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)

  const host = hosts?.hosts.find((h) => h.id === binding.gitHostId)
  const hostName = host?.name || 'the Git host'
  const form = hostForm(host)
  const generated = configure.data
  // Without git.webhook_base_url the server knows only the path.
  const hasAddress = /^https?:/.test(generated?.callbackUrl ?? '')

  function generate() {
    configure.mutate(undefined, { onSuccess: () => setConfirmOpen(false) })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className='flex items-center gap-2 text-base'>
          <Webhook className='h-4 w-4' />
          Webhook
        </CardTitle>
        <CardDescription>
          Lets the Git host report a push, so that Butter syncs it at once
          instead of at its next regular check.
        </CardDescription>
      </CardHeader>
      <CardContent className='space-y-4'>
        {binding.webhookSecretSet ? (
          <div>
            <Badge className='bg-success-muted text-success-foreground'>
              Secret set
            </Badge>
          </div>
        ) : (
          <div className='text-sm text-muted-foreground'>No secret</div>
        )}
        {canManage ? (
          <Button
            ref={trigger}
            type='button'
            variant='outline'
            disabled={configure.isPending}
            onClick={() =>
              binding.webhookSecretSet ? setConfirmOpen(true) : generate()
            }
          >
            {configure.isPending ? (
              <RefreshCw className='mr-2 h-4 w-4 animate-spin' />
            ) : (
              <KeyRound className='mr-2 h-4 w-4' />
            )}
            {binding.webhookSecretSet ? 'Replace secret' : 'Generate secret'}
          </Button>
        ) : (
          !isLoadingRole && (
            <p className='text-xs text-muted-foreground'>
              Only owners and admins of the workspace can generate the secret.
            </p>
          )
        )}
      </CardContent>

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title='Replace webhook secret?'
        desc={`The current secret stops working at once. Butter refuses what ${hostName} reports until you enter the new one there.`}
        confirmText='Replace secret'
        destructive
        isLoading={configure.isPending}
        handleConfirm={generate}
      />

      <Dialog
        open={!!generated}
        onOpenChange={(open) => {
          if (!open) configure.reset()
        }}
      >
        <DialogContent
          className='sm:max-w-xl'
          onInteractOutside={(event) => event.preventDefault()}
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            trigger.current?.focus()
          }}
        >
          <DialogHeader>
            <DialogTitle>Webhook secret</DialogTitle>
            <DialogDescription>
              Copy the secret now. It is only shown once.
            </DialogDescription>
          </DialogHeader>
          {generated && (
            <div className='space-y-4'>
              <CopyField
                id='repo-webhook-url'
                label={form.url}
                value={
                  new URL(
                    generated.callbackUrl,
                    BASE_URL || window.location.origin
                  ).href
                }
              />
              <CopyField
                id='repo-webhook-secret'
                label={form.secret}
                value={generated.webhookSecret}
              />
              <p className='text-sm text-muted-foreground'>
                In{' '}
                <span className='font-mono break-all text-foreground'>
                  {generated.binding?.repository}
                </span>{' '}
                on {hostName}, {form.steps}
              </p>
              {!hasAddress && (
                <Alert>
                  <Info />
                  <AlertTitle>Check the address</AlertTitle>
                  <AlertDescription>
                    Butter does not know its public address, so this is the one
                    of this page. If {hostName} cannot reach it, ask a platform
                    administrator to set git.webhook_base_url.
                  </AlertDescription>
                </Alert>
              )}
            </div>
          )}
          <DialogFooter>
            <Button type='button' onClick={() => configure.reset()}>
              Done
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  )
}
