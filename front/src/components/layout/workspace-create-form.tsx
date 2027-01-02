import { useId, useRef, useState } from 'react'
import { QuotaResource } from '@/gen/agents/v1/quota_pb'
import { Code, ConnectError } from '@connectrpc/connect'
import { toast } from 'sonner'
import { useMyUsage } from '@/api/quotas'
import { limitOf } from '@/lib/quota'
import { slugify } from '@/lib/workspace-slug'
import { useWorkspace } from '@/context/workspace-provider'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { RequestError } from '@/components/request-error'

/** Creates a workspace, which then is the selected one. */
export function WorkspaceCreateForm({
  suggestedName = '',
  suggestedSlug = '',
  onCreated,
  onLeave,
}: {
  suggestedName?: string
  suggestedSlug?: string
  onCreated?: () => void
  /** Runs when a link leads elsewhere. Without it there is none. */
  onLeave?: () => void
}) {
  const { createWorkspace, isCreating } = useWorkspace()
  const id = useId()
  const slugInput = useRef<HTMLInputElement>(null)
  const [name, setName] = useState(suggestedName)
  const [description, setDescription] = useState('')
  const [slugError, setSlugError] = useState('')
  const [error, setError] = useState<Error>()
  // The slug follows the name until the user edits it.
  const [editedSlug, setEditedSlug] = useState<string | null>(null)
  const slug =
    editedSlug ??
    (name === suggestedName ? suggestedSlug : slugify(name) || suggestedSlug)

  async function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    setError(undefined)
    try {
      await createWorkspace({
        name: name.trim(),
        slug: slugify(slug),
        description: description.trim(),
      })
      toast.success('Workspace created')
      onCreated?.()
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.AlreadyExists) {
        setSlugError('This slug is taken. Choose another one.')
        slugInput.current?.focus()
        return
      }
      setError(ConnectError.from(err))
    }
  }

  return (
    <form onSubmit={(e) => void handleSubmit(e)} className='space-y-4'>
      <div className='space-y-2'>
        <Label htmlFor={`${id}-name`}>Name</Label>
        <Input
          id={`${id}-name`}
          value={name}
          onChange={(e) => {
            setName(e.target.value)
            setSlugError('')
          }}
          pattern='.*\S.*'
          title='A name'
          readOnly={isCreating}
          required
        />
      </div>
      <div className='space-y-2'>
        <Label htmlFor={`${id}-slug`}>Slug</Label>
        <Input
          ref={slugInput}
          id={`${id}-slug`}
          value={slug}
          onChange={(e) => {
            setEditedSlug(
              e.target.value.toLowerCase().replace(/[^a-z0-9]+/g, '-')
            )
            setSlugError('')
          }}
          pattern='.*[a-z0-9].*'
          title='Letters or digits'
          autoCapitalize='none'
          autoCorrect='off'
          spellCheck={false}
          readOnly={isCreating}
          aria-invalid={slugError !== ''}
          aria-describedby={`${id}-slug-${slugError ? 'error' : 'help'}`}
          required
        />
        {slugError ? (
          <p id={`${id}-slug-error`} className='text-sm text-destructive'>
            {slugError}
          </p>
        ) : (
          <p id={`${id}-slug-help`} className='text-sm text-muted-foreground'>
            A short, unique name of lowercase letters, digits and dashes.
          </p>
        )}
      </div>
      <div className='space-y-2'>
        <Label htmlFor={`${id}-description`}>Description (optional)</Label>
        <Textarea
          id={`${id}-description`}
          value={description}
          onChange={(e) => setDescription(e.target.value)}
          readOnly={isCreating}
        />
      </div>
      {error ? (
        <RequestError
          title='The workspace was not created'
          error={error}
          linksToUsage={onLeave !== undefined}
          onLeave={onLeave}
        />
      ) : (
        <CreatedWorkspaces />
      )}
      <Button type='submit' disabled={isCreating}>
        {isCreating ? 'Creating…' : 'Create workspace'}
      </Button>
    </form>
  )
}

/** How many workspaces the user has created, if there is a limit. */
function CreatedWorkspaces() {
  const { data } = useMyUsage()
  const usage = data?.find(
    ({ limit }) => limit?.resource === QuotaResource.WORKSPACES_PER_USER
  )
  const limit = limitOf(usage?.limit)
  if (!usage || limit === null) return null
  const isFull = usage.used >= limit
  return (
    <p className='text-sm text-muted-foreground'>
      You have created {String(usage.used)} of {limit} workspaces.
      {isFull && ' For another one, delete one and wait for 24 hours.'}
    </p>
  )
}
