import { useState, type FormEvent, type ReactNode } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from '@tanstack/react-router'
import type { WorkStationConnection } from '@/gen/agents/v1/workstation_pb'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { EmptyState } from '@/components/empty-state'
import {
  Crumbs,
  FormError,
  KeyHelp,
  OwnersOnly,
  Section,
} from './connection-parts'
import {
  connectionState,
  isPaused,
  problems,
  providerName,
  scopeNoun,
} from './labels'
import { ProviderIcon, ToneDot } from './parts'
import { ScopePicker } from './scope-picker'
import {
  useConnections,
  useForgetConnection,
  useReloadConnections,
  useStation,
  type Station,
} from './use-station'

export function WorkStationConnectionPage() {
  const { id } = useParams({
    from: '/_authenticated/work-station/connections/$id',
  })
  return (
    <Page>
      <OwnersOnly>
        <ConnectionPage key={id} id={id} />
      </OwnersOnly>
    </Page>
  )
}

function ConnectionPage({ id }: { id: string }) {
  const station = useStation()
  const { data, error, isPending } = useConnections(station)
  const connection = data?.connections.find((c) => c.id === id)
  if (isPending) return <Skeleton className='h-64 w-full' />
  if (!connection)
    return (
      <>
        <PageHeader
          breadcrumb={<Crumbs connections />}
          title={data ? 'Connection not found' : 'Connection'}
        />
        {data ? (
          <EmptyState
            title='It is not in this workspace'
            description='It was deleted, or it belongs to another workspace.'
            action={
              <Button variant='outline' asChild>
                <Link to='/work-station/connections'>All connections</Link>
              </Button>
            }
          />
        ) : (
          <FormError error={error} />
        )}
      </>
    )
  return <ConnectionDetail station={station} connection={connection} />
}

type Props = { station: Station; connection: WorkStationConnection }

function ConnectionDetail({ station, connection }: Props) {
  const state = connectionState(connection)
  const trouble = problems([connection])[0]
  return (
    <>
      <PageHeader
        className='max-w-3xl'
        breadcrumb={<Crumbs connections />}
        title={connection.name}
        subtitle={
          <span className='flex flex-wrap items-center gap-x-4 gap-y-1'>
            <span className='inline-flex items-center gap-2'>
              <ProviderIcon provider={connection.provider} />
              {connection.webBaseUrl || providerName(connection.provider)}
              {connection.externalWorkspaceSlug &&
                ` · ${connection.externalWorkspaceSlug}`}
            </span>
            <span className='inline-flex items-center gap-2'>
              <ToneDot tone={state.tone} />
              {state.label}
            </span>
          </span>
        }
      />
      <PageScroll className='max-w-3xl space-y-6'>
        {trouble && (
          <p className='rounded-md bg-warning-muted px-3 py-2 text-sm text-warning-foreground'>
            {trouble.text}{' '}
            {isPaused(connection) &&
              (connection.credentialSet
                ? 'Replace the key below, or test it again once the source accepts it.'
                : 'Add a key below to resume.')}
          </p>
        )}
        <ScopePicker station={station} connection={connection} />
        <Settings station={station} connection={connection} />
        <Danger station={station} connection={connection} />
      </PageScroll>
    </>
  )
}

function Settings({ station, connection }: Props) {
  const reload = useReloadConnections(station)
  // Null follows the saved name.
  const [draft, setDraft] = useState<string | null>(null)
  const [key, setKey] = useState('')
  const name = draft ?? connection.name
  const save = useMutation({
    mutationFn: () =>
      station.client.updateConnection({
        id: connection.id,
        expectedRevision: connection.revision,
        name,
        apiKey: key || undefined,
      }),
    onSuccess: () => {
      toast.success(
        key ? 'API key replaced. A full sync is starting.' : 'Name saved'
      )
      setKey('')
      setDraft(null)
    },
    onError: () => undefined, // the form reports it
    onSettled: reload,
  })
  const test = useMutation({
    mutationFn: () => station.client.testConnection({ id: connection.id }),
    onSuccess: ({ connection: tested }) => {
      if (tested?.paused)
        toast.error(
          `${providerName(connection.provider)} rejected the key. Replace it to resume.`
        )
      else toast.success('The key works. A full sync is starting.')
    },
    onError: () => undefined, // the form reports it
    onSettled: reload,
  })
  const pending = save.isPending || test.isPending
  const changed = !!key || name.trim() !== connection.name
  return (
    <Section title='Settings'>
      <form
        className='space-y-5'
        onSubmit={(event: FormEvent) => {
          event.preventDefault()
          test.reset()
          save.mutate()
        }}
      >
        <div className='space-y-2'>
          <Label htmlFor='station-name'>Connection name</Label>
          <Input
            id='station-name'
            value={name}
            maxLength={128}
            required
            onChange={(event) => setDraft(event.target.value)}
          />
        </div>
        <div className='space-y-2'>
          <Label htmlFor='station-key'>
            {connection.credentialSet ? 'Replace API key' : 'API key'}
          </Label>
          <Input
            id='station-key'
            type='password'
            autoComplete='new-password'
            value={key}
            maxLength={16384}
            placeholder={
              connection.credentialSet ? 'Leave empty to keep the key' : ''
            }
            aria-describedby='station-key-help'
            onChange={(event) => setKey(event.target.value)}
          />
          <p id='station-key-help' className='text-sm text-muted-foreground'>
            <KeyHelp provider={connection.provider} /> It must be a key of the
            same account as before.
          </p>
        </div>
        <FormError error={save.error ?? test.error} />
        <div className='flex flex-wrap items-center gap-2'>
          <Button type='submit' disabled={pending || !changed}>
            {save.isPending ? 'Saving…' : 'Save settings'}
          </Button>
          {connection.credentialSet && (
            <Button
              type='button'
              variant='outline'
              disabled={pending}
              onClick={() => {
                save.reset()
                test.mutate()
              }}
            >
              {test.isPending
                ? 'Testing…'
                : connection.paused
                  ? 'Test and resume'
                  : 'Test connection'}
            </Button>
          )}
        </div>
        <p className='text-sm text-muted-foreground'>
          A new key and a test both start a full sync. The items of this
          connection are hidden until it is done.
        </p>
      </form>
    </Section>
  )
}

function Danger({ station, connection }: Props) {
  const reload = useReloadConnections(station)
  const forget = useForgetConnection(station)
  const navigate = useNavigate()
  const [confirming, setConfirming] = useState<'clear' | 'delete' | null>(null)
  const clear = useMutation({
    mutationFn: () =>
      station.client.updateConnection({
        id: connection.id,
        expectedRevision: connection.revision,
        // Not what is typed above and not saved.
        name: connection.name,
        apiKey: '',
      }),
    onSuccess: () => {
      toast.success('API key cleared')
      setConfirming(null)
    },
    onError: () => undefined, // the dialog reports it
    onSettled: reload,
  })
  const remove = useMutation({
    mutationFn: () =>
      station.client.deleteConnection({
        id: connection.id,
        expectedRevision: connection.revision,
      }),
    onSuccess: async () => {
      toast.success(`${connection.name} deleted`)
      await navigate({ to: '/work-station/connections', replace: true })
      forget(connection.id)
      await reload()
    },
    onError: () => {
      void reload() // the dialog reports it
    },
  })
  const scopes = scopeNoun(connection.provider, 2)
  return (
    <Section title='Stop sharing'>
      <div className='space-y-4'>
        {connection.credentialSet && (
          <Row text='Pause this connection by removing its key. The choice of what it shares stays.'>
            <Button
              variant='outline'
              onClick={() => {
                clear.reset()
                setConfirming('clear')
              }}
            >
              Clear API key
            </Button>
          </Row>
        )}
        <Row text='Remove the connection, its key and everything it shares.'>
          <Button
            variant='destructive'
            onClick={() => {
              remove.reset()
              setConfirming('delete')
            }}
          >
            Delete connection
          </Button>
        </Row>
      </div>
      <ConfirmDialog
        open={confirming === 'clear'}
        onOpenChange={(open) => !open && setConfirming(null)}
        title='Clear the API key?'
        desc={`${connection.name} stops syncing, and its items disappear for everyone in this workspace right away. Butter can't show you the key again, so have it at hand if you want to resume.`}
        confirmText={clear.isPending ? 'Clearing…' : 'Clear key'}
        destructive
        isLoading={clear.isPending}
        handleConfirm={() => clear.mutate()}
      >
        <FormError error={clear.error} />
      </ConfirmDialog>
      <ConfirmDialog
        open={confirming === 'delete'}
        onOpenChange={(open) => !open && setConfirming(null)}
        title={`Delete ${connection.name}?`}
        desc={`Its key, its selected ${scopes} and their items disappear for everyone in this workspace right away. This can't be undone. Nothing changes in ${providerName(connection.provider)}.`}
        confirmText={remove.isPending ? 'Deleting…' : 'Delete'}
        destructive
        isLoading={remove.isPending}
        handleConfirm={() => remove.mutate()}
      >
        <FormError error={remove.error} />
      </ConfirmDialog>
    </Section>
  )
}

function Row({ text, children }: { text: string; children: ReactNode }) {
  return (
    <div className='flex flex-wrap items-center justify-between gap-3'>
      <p className='min-w-0 flex-1 basis-64 text-sm text-muted-foreground'>
        {text}
      </p>
      {children}
    </div>
  )
}
