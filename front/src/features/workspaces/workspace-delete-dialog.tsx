import { useId, useState } from 'react'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfirmDialog } from '@/components/confirm-dialog'

type WorkspaceDeleteDialogProps = {
  open: boolean
  onOpenChange: (open: boolean) => void
  name: string
  onConfirm: () => void
  loading?: boolean
}

/** Deleting a workspace takes everything in it along, so its name is asked. */
export function WorkspaceDeleteDialog(props: WorkspaceDeleteDialogProps) {
  // Mounted anew each time, so that no name is left from the last time.
  return props.open ? <OpenDialog {...props} /> : null
}

function OpenDialog({
  open,
  onOpenChange,
  name,
  onConfirm,
  loading = false,
}: WorkspaceDeleteDialogProps) {
  const id = useId()
  const [typed, setTyped] = useState('')
  const matches = typed.trim() === name.trim()

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      title='Delete workspace'
      desc={
        <div className='space-y-2'>
          <p>
            This deletes everything in <strong>{name}</strong> for all its
            members: agents, conversations, skills, files, automations,
            channels, connections and API tokens. It takes effect at once and
            cannot be undone.
          </p>
          <p>
            What is kept elsewhere stays there, such as memories on a mem0
            server and agent content in a Git repository.
          </p>
        </div>
      }
      form={`${id}-form`}
      confirmText={loading ? 'Deleting…' : 'Delete workspace'}
      destructive
      disabled={!matches}
      isLoading={loading}
    >
      <form
        id={`${id}-form`}
        className='space-y-2'
        onSubmit={(event) => {
          event.preventDefault()
          if (matches && !loading) onConfirm()
        }}
      >
        <Label htmlFor={`${id}-name`}>
          <span>
            Type <strong>{name}</strong> to confirm
          </span>
        </Label>
        <Input
          id={`${id}-name`}
          value={typed}
          onChange={(event) => setTyped(event.target.value)}
          autoComplete='off'
          autoCapitalize='off'
          spellCheck={false}
          disabled={loading}
        />
      </form>
    </ConfirmDialog>
  )
}
