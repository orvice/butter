import { useId, useState } from 'react'
import { useInfiniteQuery, useMutation } from '@tanstack/react-query'
import type { WorkStationConnection } from '@/gen/agents/v1/workstation_pb'
import { Search } from 'lucide-react'
import { toast } from 'sonner'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { FormError, Section } from './connection-parts'
import {
  isPaused,
  MAX_SCOPES,
  plural,
  providerName,
  scopeNoun,
  scopeState,
} from './labels'
import { Ago, ToneDot } from './parts'
import {
  UNCACHED,
  useNow,
  useReloadConnections,
  type Station,
} from './use-station'

/** Chooses what a connection shares. Nothing is shared before it is saved. */
export function ScopePicker({
  station: { client, prefix },
  station,
  connection,
}: {
  station: Station
  connection: WorkStationConnection
}) {
  const reload = useReloadConnections(station)
  const now = useNow()
  const noun = (count: number) => scopeNoun(connection.provider, count)
  const listId = useId()
  const usable = !isPaused(connection)
  const saved = connection.scopes.map((scope) => scope.id)
  // Null follows what is saved.
  const [draft, setDraft] = useState<string[] | null>(null)
  const selected = draft ?? saved
  const [search, setSearch] = useState('')
  const [confirming, setConfirming] = useState(false)
  // Asking the source costs some of its rate limit, so only a connection that
  // shares nothing yet does it unasked.
  const [asked, setAsked] = useState(!saved.length)
  const discovery = useInfiniteQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'discovery', connection.id],
    initialPageParam: '',
    queryFn: ({ signal, pageParam }) =>
      client.discoverScopes(
        { id: connection.id, pageToken: pageParam },
        { signal }
      ),
    getNextPageParam: (last) => last.nextPageToken || undefined,
    enabled: asked && usable,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
    retry: false,
  })
  const names = new Map(connection.scopes.map((s) => [s.id, s.name]))
  for (const page of discovery.data?.pages ?? [])
    for (const scope of page.scopes)
      if (!names.has(scope.id)) names.set(scope.id, scope.name)
  const needle = search.trim().toLowerCase()
  const candidates = [...names].filter(([, name]) =>
    name.toLowerCase().includes(needle)
  )
  const added = selected.filter((id) => !saved.includes(id))
  const removed = saved.filter((id) => !selected.includes(id))
  const changed = added.length + removed.length > 0
  const blocked = connection.scopes.some(
    (scope) => scopeState(connection, scope).tone === 'blocked'
  )

  const save = useMutation({
    mutationFn: (scopeIds: string[]) =>
      client.setSelectedScopes({
        id: connection.id,
        expectedRevision: connection.revision,
        scopeIds,
      }),
    onSuccess: async (_, scopeIds) => {
      // The draft is what is saved now. Reading it again first keeps the
      // boxes from showing the old choice in between.
      await reload()
      setDraft(null)
      setConfirming(false)
      toast.success(
        scopeIds.length
          ? `Sharing ${scopeIds.length} ${noun(scopeIds.length)}`
          : 'Nothing is shared anymore'
      )
    },
    onError: () => {
      void reload() // the form reports it
    },
  })

  return (
    <Section
      title={`Shared ${noun(2)}`}
      description='Titles and descriptions of everything selected are visible to every member of this workspace, also to people without an account at the source.'
    >
      <div className='space-y-4'>
        {names.size > 0 && (
          <div className='relative'>
            <Search
              aria-hidden
              className='pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground'
            />
            <Input
              type='search'
              className='ps-9'
              value={search}
              aria-label={`Search ${noun(2)}`}
              aria-controls={listId}
              placeholder={`Search ${names.size} loaded ${noun(names.size)}`}
              onChange={(event) => setSearch(event.target.value)}
            />
          </div>
        )}
        {names.size > 0 && (
          <ul
            id={listId}
            aria-label={`Available ${noun(2)}`}
            className='max-h-96 divide-y overflow-y-auto rounded-md border'
          >
            {candidates.map(([id, name]) => {
              const scope = connection.scopes.find((s) => s.id === id)
              const state = scope && scopeState(connection, scope)
              const checked = selected.includes(id)
              return (
                <li key={id}>
                  <label
                    className={cn(
                      'flex min-h-11 cursor-pointer items-center gap-3 px-3 py-2 text-sm hover:bg-muted/50',
                      save.isPending && 'pointer-events-none opacity-60'
                    )}
                  >
                    <Checkbox
                      aria-label={name}
                      checked={checked}
                      onCheckedChange={(on) =>
                        setDraft(
                          on === true
                            ? [...selected, id]
                            : selected.filter((other) => other !== id)
                        )
                      }
                    />
                    <span className='min-w-0 flex-1 break-words'>{name}</span>
                    {state && checked && (
                      <span className='flex shrink-0 flex-col items-end text-xs text-muted-foreground sm:flex-row sm:items-center sm:gap-3'>
                        {scope.lastSuccessAt && (
                          <span>
                            {plural(scope.scannedItems, 'item')} ·{' '}
                            <Ago at={scope.lastSuccessAt} now={now} />
                          </span>
                        )}
                        <span className='inline-flex items-center gap-1.5 text-foreground'>
                          <ToneDot tone={state.tone} />
                          {state.label}
                        </span>
                      </span>
                    )}
                    {!checked && saved.includes(id) && (
                      <span className='shrink-0 text-xs text-muted-foreground'>
                        Stops being shared
                      </span>
                    )}
                  </label>
                </li>
              )
            })}
            {!candidates.length && (
              <li className='px-3 py-4 text-sm text-muted-foreground'>
                {discovery.hasNextPage
                  ? `No match among the loaded ${noun(2)}. Load more to search further.`
                  : 'No match.'}
              </li>
            )}
          </ul>
        )}
        {connection.scopes.map(
          (scope) =>
            scope.unresolvedTerminalCount > 0 && (
              <p key={scope.id} className='text-sm text-muted-foreground'>
                {plural(scope.unresolvedTerminalCount, 'ended item')} of{' '}
                {scope.name}{' '}
                {scope.unresolvedTerminalCount === 1 ? 'is' : 'are'} not shown:{' '}
                {providerName(connection.provider)} doesn't say when{' '}
                {scope.unresolvedTerminalCount === 1 ? 'it' : 'they'} ended.
              </p>
            )
        )}
        {!usable ? (
          !names.size && (
            <p className='text-sm text-muted-foreground'>
              Butter needs a working API key to list the {noun(2)}.
            </p>
          )
        ) : discovery.error ? (
          <div className='space-y-2'>
            <FormError error={discovery.error} />
            <Button
              variant='outline'
              size='sm'
              onClick={() =>
                void (discovery.data
                  ? discovery.fetchNextPage()
                  : discovery.refetch())
              }
            >
              Try again
            </Button>
          </div>
        ) : !asked ? (
          <Button variant='outline' size='sm' onClick={() => setAsked(true)}>
            Find more {noun(2)}
          </Button>
        ) : discovery.isFetching ? (
          <p role='status' className='text-sm text-muted-foreground'>
            Asking {providerName(connection.provider)} for {noun(2)}…
          </p>
        ) : discovery.hasNextPage ? (
          <Button
            variant='outline'
            size='sm'
            onClick={() => void discovery.fetchNextPage()}
          >
            Load more {noun(2)}
          </Button>
        ) : (
          !names.size && (
            <p className='text-sm text-muted-foreground'>
              This API key can't read any {noun(2)}.
            </p>
          )
        )}
        {!confirming && <FormError error={save.error} />}
        <div className='flex flex-wrap items-center gap-3 border-t pt-4'>
          <Button
            disabled={
              !changed || save.isPending || selected.length > MAX_SCOPES
            }
            onClick={() => {
              save.reset()
              if (removed.length) setConfirming(true)
              else save.mutate(selected)
            }}
          >
            {save.isPending && !confirming ? 'Saving…' : 'Save selection'}
          </Button>
          {changed && (
            <Button
              variant='ghost'
              disabled={save.isPending}
              onClick={() => {
                save.reset()
                setDraft(null)
              }}
            >
              Discard changes
            </Button>
          )}
          {blocked && usable && !changed && (
            <Button
              variant='outline'
              disabled={save.isPending}
              onClick={() => save.mutate(saved)}
            >
              Check access again
            </Button>
          )}
          <span
            className={cn(
              'ms-auto text-sm tabular-nums',
              selected.length > MAX_SCOPES
                ? 'text-destructive'
                : 'text-muted-foreground'
            )}
          >
            {selected.length} of at most {MAX_SCOPES} selected
          </span>
        </div>
      </div>
      <ConfirmDialog
        open={confirming}
        onOpenChange={(open) => !open && setConfirming(false)}
        title={`Stop sharing ${removed.length} ${noun(removed.length)}?`}
        desc={
          <>
            The items of{' '}
            {removed
              .slice(0, 3)
              .map((id) => names.get(id))
              .join(', ')}
            {removed.length > 3 && ` and ${removed.length - 3} more`} disappear
            for everyone in this workspace right away. Selecting{' '}
            {removed.length === 1 ? 'it' : 'them'} again starts a new full sync.
          </>
        }
        confirmText={save.isPending ? 'Saving…' : 'Stop sharing'}
        destructive
        isLoading={save.isPending}
        handleConfirm={() => save.mutate(selected)}
      >
        <FormError error={save.error} />
      </ConfirmDialog>
    </Section>
  )
}
