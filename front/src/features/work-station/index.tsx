import { useEffect, useRef, useState } from 'react'
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { Link, useNavigate, useRouter, useSearch } from '@tanstack/react-router'
import { Plug, RefreshCw, TriangleAlert, X } from 'lucide-react'
import { toast } from 'sonner'
import { cn } from '@/lib/utils'
import { useWorkspace } from '@/hooks/use-workspace'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import { Button } from '@/components/ui/button'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { EmptyState } from '@/components/empty-state'
import { AccountsDialog, MineFilter } from './accounts'
import {
  FacetFilter,
  SearchField,
  SortMenu,
  SourceFilter,
  StatusFilter,
  type Filters,
} from './filters'
import { ItemSheet } from './item-detail'
import { ItemList, ItemListSkeleton } from './item-list'
import {
  countLabel,
  errorText,
  isPaused,
  inKind,
  KINDS,
  kindWords,
  missingAccounts,
  problems,
  providesKind,
  refreshSummary,
  scopeState,
  SORTS,
  sourceName,
  type Kind,
} from './labels'
import { SyncStatus } from './sync-status'
import {
  POLL_INTERVAL,
  UNCACHED,
  useAccounts,
  useConnections,
  useNow,
  useStation,
  useStationIdentity,
} from './use-station'

const ROUTE = '/_authenticated/work-station/'

export function WorkStationPage() {
  const { selectedWorkspaceId } = useWorkspace()
  const identity = useStationIdentity()
  const navigate = useNavigate()
  // The filters and the open item in the URL are of the workspace that was
  // selected with them. Another one starts without them.
  const [workspaceId, setWorkspaceId] = useState(selectedWorkspaceId)
  if (!workspaceId && selectedWorkspaceId) setWorkspaceId(selectedWorkspaceId)
  const switched = !!workspaceId && workspaceId !== selectedWorkspaceId
  useEffect(() => {
    if (!switched) return
    let current = true
    void navigate({ to: '/work-station', search: {}, replace: true }).then(
      () => {
        if (current) setWorkspaceId(selectedWorkspaceId)
      }
    )
    return () => {
      current = false
    }
  }, [switched, selectedWorkspaceId, navigate])
  return switched ? null : <WorkList key={identity} />
}

function WorkList() {
  const station = useStation()
  const { client, prefix } = station
  const { canOwn } = useCanManageWorkspace()
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const { history } = useRouter()
  const now = useNow()
  const search = useSearch({ from: ROUTE })
  const filters: Filters = {
    kind: search.kind ?? 'ISSUE',
    status: search.status ?? 'open',
    provider: search.provider ?? '',
    connection: search.connection ?? '',
    scope: search.scope ?? '',
    project: search.project ?? '',
    assignee: search.assignee ?? '',
    mine: search.mine ?? false,
    q: search.q ?? '',
    sort: search.sort ?? SORTS[0].value,
  }
  const [pages, setPages] = useState([''])
  const pageToken = pages[pages.length - 1]

  const connections = useConnections(station)
  const wanted = {
    kind: filters.kind,
    status: filters.status,
    keyword: filters.q,
    connectionId: filters.connection,
    scopeId: filters.scope,
    assignee: filters.assignee,
    provider: filters.provider,
    projectId: filters.project,
    assignedToMe: filters.mine,
  }
  const list = useQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'items', wanted, filters.sort, pageToken],
    queryFn: ({ signal }) =>
      client.listItems(
        { ...wanted, sort: filters.sort, pageSize: 50, pageToken },
        { signal }
      ),
    refetchInterval: pages.length === 1 ? POLL_INTERVAL : false,
    placeholderData: keepPreviousData,
  })
  // Counting reads everything that matches, so the list does not wait for it,
  // and it is done less often.
  const total = useQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'total', wanted],
    queryFn: async ({ signal }) => {
      const res = await client.listItems(
        { ...wanted, pageSize: 1, includeTotal: true },
        { signal }
      )
      return res.total ?? null
    },
    refetchInterval: 60_000,
  })
  // The rows of another tab are not what this one is waiting for.
  const items = list.data?.items.filter((item) =>
    inKind(item.kind, filters.kind)
  )
  const waiting = list.isPending || (list.isPlaceholderData && !items?.length)

  function filter(next: Partial<Filters>) {
    setPages([''])
    void navigate({
      to: '/work-station',
      // The route drops empty values and defaults.
      search: { ...filters, ...next } as typeof search,
      replace: true,
      resetScroll: false,
    })
  }
  const filtered =
    filters.status !== 'open' ||
    !!(
      filters.provider ||
      filters.connection ||
      filters.scope ||
      filters.project ||
      filters.assignee ||
      filters.mine ||
      filters.q
    )
  const clearFilters = () =>
    filter({
      status: 'open',
      provider: '',
      connection: '',
      scope: '',
      project: '',
      assignee: '',
      mine: false,
      q: '',
    })

  const all = connections.data?.connections ?? []
  const providers = all.flatMap((c) => (c.scopes.length ? [c.provider] : []))
  const words = kindWords(filters.kind, providers)
  const tabs = KINDS.filter(
    (kind) =>
      kind === 'ISSUE' ||
      kind === filters.kind ||
      providers.some((provider) => providesKind(provider, kind))
  )
  function showKind(kind: Kind) {
    const provider =
      filters.provider ||
      all.find((c) => c.id === filters.connection)?.provider ||
      ''
    filter({
      kind,
      status: 'open',
      project: '',
      ...(provider &&
        !providesKind(provider, kind) && {
          provider: '',
          connection: '',
          scope: '',
        }),
    })
  }

  const accounts = useAccounts(station, all).data?.accounts ?? []
  const known = accounts.some((account) => account.externalId)
  const missing = filters.mine ? missingAccounts(accounts, all, filters) : []
  const mineButton = useRef<HTMLButtonElement>(null)
  const [choosing, setChoosing] = useState(false)
  const showMine = () => filter({ mine: true, assignee: '' })

  const targets = all.filter(
    (c) =>
      c.scopes.length > 0 &&
      !isPaused(c) &&
      (!filters.provider || c.provider === filters.provider) &&
      (!filters.connection || c.id === filters.connection)
  )
  const refresh = useMutation({
    mutationFn: async () => {
      const results = []
      for (let start = 0; start < targets.length; start += 4)
        results.push(
          ...(await Promise.allSettled(
            targets.slice(start, start + 4).map(async (c) => ({
              name: c.name,
              ...(await client.refresh({ id: c.id })),
            }))
          ))
        )
      return results
    },
    onSuccess: async (results) => {
      const summary = refreshSummary(
        results.flatMap((r) => (r.status === 'fulfilled' ? [r.value] : [])),
        Date.now()
      )
      if (summary.text)
        (summary.started ? toast.success : toast.info)(summary.text)
      const failed = results.find((r) => r.status === 'rejected')
      if (failed) toast.error(errorText(failed.reason))
      // An accepted refresh is only an intent: polling shows what it brings.
      setPages([''])
      await queryClient.invalidateQueries({ queryKey: prefix })
    },
  })

  // The sheet opens with a new history entry, so that Back closes it.
  const opened = useRef<HTMLElement | null>(null)
  function closeItem() {
    if (opened.current) history.back()
    else
      void navigate({
        to: '/work-station',
        search: { ...search, item: undefined },
        replace: true,
        resetScroll: false,
      })
  }

  // A connection that shares nothing keeps nothing off the list.
  const troubles = problems(all.filter((c) => c.scopes.length > 0))
  const firstSyncs = all.flatMap((c) =>
    c.scopes.filter((s) => !s.initialized && scopeState(c, s).tone !== 'paused')
  ).length
  const anyShared = all.some((c) => c.scopes.length > 0)
  const connectionsKnown = !!connections.data

  return (
    <Page>
      <PageHeader
        className='mb-4'
        title='Work Station'
        subtitle='Read-only work from your connected trackers, shared with this workspace.'
        actions={
          <>
            <SyncStatus connections={all} canManage={canOwn} now={now} />
            {anyShared && (
              <Button
                variant='outline'
                onClick={() => refresh.mutate()}
                disabled={refresh.isPending || !targets.length}
              >
                <RefreshCw
                  aria-hidden
                  className={cn(
                    refresh.isPending && 'motion-safe:animate-spin'
                  )}
                />
                <span className='max-sm:sr-only'>Refresh</span>
              </Button>
            )}
            {canOwn && (
              <Button variant='outline' asChild>
                <Link to='/work-station/connections'>
                  <Plug aria-hidden />
                  <span className='max-sm:sr-only'>Connections</span>
                </Link>
              </Button>
            )}
          </>
        }
      />
      <PageScroll className='space-y-3'>
        {troubles.length > 0 && (
          <section
            aria-label='Connection problems'
            className='space-y-1 rounded-md bg-warning-muted px-3 py-2 text-sm text-warning-foreground'
          >
            {troubles.slice(0, 3).map(({ connectionId, text }) => (
              <p key={connectionId} className='flex items-start gap-2'>
                <TriangleAlert aria-hidden className='mt-0.5 size-4 shrink-0' />
                <span>
                  {text}{' '}
                  {canOwn ? (
                    <Link
                      to='/work-station/connections/$id'
                      params={{ id: connectionId }}
                      className='font-medium underline underline-offset-4'
                    >
                      Fix connection
                    </Link>
                  ) : (
                    'A workspace owner can fix this.'
                  )}
                </span>
              </p>
            ))}
            {troubles.length > 3 && (
              <p className='ps-6'>
                {troubles.length - 3} more in the sync status above.
              </p>
            )}
          </section>
        )}
        {connections.error && !list.error && (
          <LoadError
            what='the connections'
            error={connections.error}
            retry={() => void connections.refetch()}
          />
        )}
        {connectionsKnown && !anyShared ? (
          <NothingShared
            connections={all.length}
            only={all.length === 1 ? all[0].id : undefined}
            canManage={canOwn}
          />
        ) : (
          <>
            <div className='flex flex-wrap items-center gap-x-4 gap-y-2'>
              {tabs.length > 1 && (
                <Tabs
                  value={filters.kind}
                  onValueChange={(kind) => showKind(kind as Kind)}
                >
                  <TabsList aria-label='Work item type'>
                    {tabs.map((kind) => {
                      const { tab, short } = kindWords(kind, providers)
                      return (
                        <TabsTrigger key={kind} value={kind}>
                          <span className='max-sm:hidden'>{tab}</span>
                          <span className='sm:hidden'>{short}</span>
                        </TabsTrigger>
                      )
                    })}
                  </TabsList>
                </Tabs>
              )}
              <p role='status' className='text-sm text-muted-foreground'>
                {typeof total.data === 'number' &&
                  countLabel(words, total.data)}
              </p>
              <div className='ms-auto'>
                <SortMenu
                  sort={filters.sort}
                  onChange={(sort) => filter({ sort })}
                />
              </div>
            </div>
            <div className='flex flex-wrap items-center gap-2 max-sm:gap-1.5'>
              <SearchField value={filters.q} onChange={(q) => filter({ q })} />
              <MineFilter
                ref={mineButton}
                active={filters.mine}
                onToggle={() => {
                  if (filters.mine) filter({ mine: false })
                  else if (accounts.length && !known) setChoosing(true)
                  else showMine()
                }}
                onEdit={() => setChoosing(true)}
              />
              <StatusFilter
                filters={filters}
                onChange={(status) => filter({ status })}
              />
              <FacetFilter
                station={station}
                dimension='assignee'
                label='Assignee'
                filters={filters}
                onChange={(assignee) => filter({ assignee, mine: false })}
              />
              <SourceFilter
                connections={all}
                filters={filters}
                onChange={(source) => filter({ ...source, project: '' })}
              />
              {/* Elsewhere a project is the source itself. */}
              {(filters.project ||
                (filters.kind === 'ISSUE' &&
                  all.some((c) => c.provider === 'linear'))) && (
                <FacetFilter
                  station={station}
                  dimension='project'
                  label='Project'
                  filters={filters}
                  onChange={(project) => filter({ project })}
                />
              )}
              {filtered && (
                <Button
                  variant='ghost'
                  className='max-sm:w-8 max-sm:px-0'
                  onClick={clearFilters}
                >
                  <X aria-hidden className='sm:hidden' />
                  <span className='max-sm:sr-only'>Clear filters</span>
                </Button>
              )}
            </div>
            {missing.length > 0 && known && (
              <p className='text-sm text-muted-foreground'>
                Without {missing.map(sourceName).join(' and ')}: Butter doesn't
                know who you are there.{' '}
                <Button
                  variant='link'
                  className='h-auto p-0'
                  onClick={() => setChoosing(true)}
                >
                  Choose your account
                </Button>
              </p>
            )}
            {list.error && (
              <LoadError
                what={`the ${words.all}`}
                error={list.error}
                retry={() => {
                  // The token of a later page can be what was refused: it is
                  // good only for the accounts it was made with.
                  if (pages.length > 1) setPages([''])
                  else void list.refetch()
                  if (connections.error) void connections.refetch()
                }}
              />
            )}
            {waiting ? (
              <ItemListSkeleton />
            ) : items?.length ? (
              <ItemList
                items={items}
                search={search}
                now={now}
                busy={list.isPlaceholderData}
                byCreated={filters.sort.startsWith('CREATED')}
                onOpen={(row) => {
                  opened.current = row
                }}
              />
            ) : list.error ? null : filters.mine &&
              accounts.length &&
              !known ? (
              <EmptyState
                title='Who are you here?'
                description='Choose your account at each source to see what is assigned to you.'
                action={
                  <Button onClick={() => setChoosing(true)}>
                    Choose your accounts
                  </Button>
                }
              />
            ) : filtered ? (
              <EmptyState
                title={`No ${words.any} match these filters`}
                description={
                  firstSyncs
                    ? 'Some sources are still on their first sync, so more may appear.'
                    : undefined
                }
                action={
                  <Button variant='outline' onClick={clearFilters}>
                    Clear filters
                  </Button>
                }
              />
            ) : firstSyncs ? (
              <EmptyState
                title='The first sync is running'
                description='Items appear here as soon as a source has been read completely.'
              />
            ) : (
              <EmptyState
                title={`No open ${words.any}`}
                description='Items that ended in the last 90 days are still here.'
                action={
                  <Button
                    variant='outline'
                    onClick={() => filter({ status: 'all' })}
                  >
                    Show all
                  </Button>
                }
              />
            )}
            {(pages.length > 1 || list.data?.nextPageToken) && (
              <nav
                aria-label='Pages'
                className='flex items-center justify-end gap-2 text-sm'
              >
                <span className='me-2 text-muted-foreground'>
                  Page {pages.length}
                </span>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={pages.length === 1 || list.isPlaceholderData}
                  onClick={() => setPages((p) => p.slice(0, -1))}
                >
                  Previous
                </Button>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={!list.data?.nextPageToken || list.isPlaceholderData}
                  onClick={() => {
                    const next = list.data?.nextPageToken
                    if (!next) return
                    setPages((p) => [...p, next])
                    window.scrollTo({ top: 0 })
                  }}
                >
                  Next
                </Button>
              </nav>
            )}
          </>
        )}
      </PageScroll>
      <AccountsDialog
        station={station}
        accounts={accounts}
        connections={all}
        open={choosing}
        onOpenChange={setChoosing}
        doneLabel={filters.mine ? 'Done' : 'Show my work'}
        onDone={() => {
          setChoosing(false)
          if (known) showMine()
        }}
        onClosed={() => mineButton.current?.focus()}
      />
      <ItemSheet
        station={station}
        id={search.item}
        preview={items?.find((item) => item.id === search.item)}
        connections={all}
        now={now}
        onClose={closeItem}
        onClosed={() => {
          opened.current?.focus()
          opened.current = null
        }}
      />
    </Page>
  )
}

function LoadError({
  what,
  error,
  retry,
}: {
  what: string
  error: unknown
  retry: () => void
}) {
  return (
    <div
      role='alert'
      className='flex flex-wrap items-center justify-between gap-3 rounded-md border border-destructive/40 px-4 py-3 text-sm'
    >
      <p>
        <span className='font-medium'>Unable to load {what}.</span>{' '}
        {errorText(error)}
      </p>
      <Button variant='outline' size='sm' onClick={retry}>
        Try again
      </Button>
    </div>
  )
}

function NothingShared({
  connections,
  only,
  canManage,
}: {
  connections: number
  /** The one connection there is, to go to directly. */
  only?: string
  canManage: boolean
}) {
  return (
    <EmptyState
      icon={<Plug aria-hidden className='size-6' />}
      title={connections ? 'Nothing is shared yet' : 'No connections yet'}
      description={
        canManage
          ? connections
            ? 'Choose the repositories, teams or projects that this workspace may read.'
            : 'Connect GitHub, GitLab, Linear or Plane to see their work here.'
          : 'Ask a workspace owner to choose the repositories, teams or projects to share.'
      }
      action={
        canManage && (
          <Button asChild>
            {!connections ? (
              <Link to='/work-station/connections/create'>Add connection</Link>
            ) : only ? (
              <Link to='/work-station/connections/$id' params={{ id: only }}>
                Choose what to share
              </Link>
            ) : (
              <Link to='/work-station/connections'>Open connections</Link>
            )}
          </Button>
        )
      }
    />
  )
}
