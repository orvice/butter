import { useState, type FormEvent, type ReactNode } from 'react'
import type { MCPGatewayKey } from '@/gen/agents/v1/mcp_gateway_pb'
import { ConnectError } from '@connectrpc/connect'
import { toast } from 'sonner'
import {
  useCreateMCPGatewayKey,
  useUpdateMCPGatewayKey,
  type ServerGrant,
} from '@/api/mcp-gateway'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { CreatedKey } from './created-key'
import { effectiveGrants } from './grants'
import { GrantsEditor } from './grants-editor'
import { MAX_INPUT_TIME, toInputTime } from './time-input'

interface KeyDialogProps {
  onClose: () => void
  /** Puts the focus back where the dialog was opened. */
  onCloseAutoFocus: (event: Event) => void
}

function KeyDialog({
  children,
  closable,
  onClose,
  onCloseAutoFocus,
}: KeyDialogProps & { children: ReactNode; closable: boolean }) {
  return (
    <Dialog open onOpenChange={(open) => !open && closable && onClose()}>
      <DialogContent
        className='flex max-h-[calc(100dvh-2rem)] flex-col sm:max-w-2xl'
        // A click beside the dialog must not lose the choices or the secret.
        onInteractOutside={(event) => event.preventDefault()}
        onCloseAutoFocus={onCloseAutoFocus}
      >
        {children}
      </DialogContent>
    </Dialog>
  )
}

interface KeyFormProps {
  title: ReactNode
  description: string
  submitLabel: string
  isPending: boolean
  error: Error | null
  errorTitle: string
  grants: ServerGrant[]
  onGrantsChange: (grants: ServerGrant[]) => void
  /** Gets the grants without those that grant nothing. */
  onSubmit: (grants: ServerGrant[]) => void
  onCancel: () => void
  /** The fields above the choice of tools. */
  children?: ReactNode
}

function KeyForm({
  title,
  description,
  submitLabel,
  isPending,
  error,
  errorTitle,
  grants,
  onGrantsChange,
  onSubmit,
  onCancel,
  children,
}: KeyFormProps) {
  const effective = effectiveGrants(grants)

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    if (!isPending) onSubmit(effective)
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle className='wrap-anywhere'>{title}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
      </DialogHeader>
      <form
        method='post'
        className='flex min-h-0 flex-col gap-4'
        onSubmit={handleSubmit}
      >
        <div className='-mx-6 min-h-0 space-y-5 overflow-y-auto px-6 py-1'>
          {children}
          <GrantsEditor grants={grants} onChange={onGrantsChange} />
        </div>
        {error && (
          <Alert variant='destructive'>
            <AlertTitle>{errorTitle}</AlertTitle>
            <AlertDescription className='wrap-anywhere'>
              {ConnectError.from(error).rawMessage}
            </AlertDescription>
          </Alert>
        )}
        <DialogFooter className='sm:items-center'>
          <p role='status' className='text-sm text-muted-foreground sm:flex-1'>
            {effective.length === 0 &&
              'Nothing is selected, so this key cannot use anything yet.'}
          </p>
          <Button
            type='button'
            variant='outline'
            disabled={isPending}
            onClick={onCancel}
          >
            Cancel
          </Button>
          <Button type='submit' disabled={isPending}>
            {isPending ? 'Saving…' : submitLabel}
          </Button>
        </DialogFooter>
      </form>
    </>
  )
}

/**
 * Creates a key, then shows its secret. The secret lives only in the mutation,
 * which goes when this dialog is unmounted.
 */
export function CreateKeyDialog({ onClose, ...props }: KeyDialogProps) {
  const create = useCreateMCPGatewayKey()
  const [name, setName] = useState('')
  const [expiry, setExpiry] = useState('')
  const [earliest] = useState(() => toInputTime(new Date()))
  const [grants, setGrants] = useState<ServerGrant[]>([])

  return (
    // Closed too early, the dialog would never show the secret.
    <KeyDialog {...props} closable={!create.isPending} onClose={onClose}>
      {create.data ? (
        <CreatedKey
          created={create.data.key}
          secret={create.data.secret}
          onDone={onClose}
        />
      ) : (
        <KeyForm
          title='New gateway key'
          description='MCP clients use it to reach this workspace’s MCP servers through Butter. It is good for nothing else.'
          submitLabel='Create key'
          isPending={create.isPending}
          error={create.error}
          errorTitle='The key was not created'
          grants={grants}
          onGrantsChange={setGrants}
          onCancel={onClose}
          onSubmit={(chosen) =>
            create.mutate({
              name: name.trim(),
              grants: chosen,
              expiresAt: expiry ? new Date(expiry) : undefined,
            })
          }
        >
          <div className='space-y-2'>
            <Label htmlFor='gateway-key-name'>Name</Label>
            <Input
              id='gateway-key-name'
              name='name'
              placeholder='e.g. Claude Code on my laptop'
              autoComplete='off'
              autoFocus
              required
              pattern='.*\S.*'
              value={name}
              onChange={(event) => setName(event.target.value)}
            />
          </div>
          <div className='space-y-2'>
            <Label htmlFor='gateway-key-expiry'>Expires (optional)</Label>
            <Input
              id='gateway-key-expiry'
              name='expires_at'
              type='datetime-local'
              className='w-fit'
              min={earliest}
              max={MAX_INPUT_TIME}
              aria-describedby='gateway-key-expiry-hint'
              value={expiry}
              onChange={(event) => setExpiry(event.target.value)}
            />
            <p
              id='gateway-key-expiry-hint'
              className='text-xs text-muted-foreground'
            >
              Without a time, the key works until it is revoked.
            </p>
          </div>
        </KeyForm>
      )}
    </KeyDialog>
  )
}

/** Changes what a key may use. */
export function EditKeyDialog({
  gatewayKey,
  onClose,
  ...props
}: KeyDialogProps & { gatewayKey: MCPGatewayKey }) {
  const update = useUpdateMCPGatewayKey()
  const [grants, setGrants] = useState<ServerGrant[]>(() =>
    gatewayKey.grants.map(({ serverId, allTools, tools }) => ({
      serverId,
      allTools,
      tools,
    }))
  )

  return (
    <KeyDialog {...props} closable={!update.isPending} onClose={onClose}>
      <KeyForm
        title={`Edit access: ${gatewayKey.name}`}
        description='The change applies from the next request with this key.'
        submitLabel='Save access'
        isPending={update.isPending}
        error={update.error}
        errorTitle='The access was not changed'
        grants={grants}
        onGrantsChange={setGrants}
        onCancel={onClose}
        onSubmit={(chosen) =>
          update.mutate(
            { id: gatewayKey.id, grants: chosen },
            {
              onSuccess: () => {
                toast.success('Access changed')
                onClose()
              },
            }
          )
        }
      />
    </KeyDialog>
  )
}
