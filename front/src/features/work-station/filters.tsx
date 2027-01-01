import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useInfiniteQuery, useQuery } from '@tanstack/react-query'
import type { WorkStationConnection } from '@/gen/agents/v1/workstation_pb'
import { Check, ChevronDown, Search, X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from '@/components/ui/command'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import {
  personName,
  providerName,
  providesKind,
  scopeNoun,
  scopeState,
  statusOptions,
} from './labels'
import { ProviderIcon } from './parts'
import { UNCACHED, useDebounced, type Station } from './use-station'

export type Filters = {
  kind: string
  status: string
  provider: string
  connection: string
  scope: string
  project: string
  assignee: string
  q: string
}

type Option = {
  value: string
  label: string
  hint?: string
  icon?: ReactNode
  /** The options of one group follow each other under this heading. */
  group?: string
}

/**
 * One filter of the toolbar: a button that opens a list to choose from. With a
 * search it is a list to type in, without one it is a menu.
 */
function FilterMenu({
  label,
  value,
  valueLabel,
  options,
  onSelect,
  onClear,
  open,
  onOpenChange,
  search,
  footer,
}: {
  label: string
  value: string
  /** Names the chosen value on the button. Without it nothing is chosen. */
  valueLabel?: string
  options: Option[]
  onSelect: (value: string) => void
  /** Missing for a filter that always has a value. */
  onClear?: () => void
  open: boolean
  onOpenChange: (open: boolean) => void
  search?: { value: string; onChange: (value: string) => void }
  footer?: ReactNode
}) {
  const names = [...new Set(options.map((option) => option.group ?? ''))]
  const groups = names.map((name) => ({
    name,
    options: options.filter((option) => (option.group ?? '') === name),
  }))
  const clearable = !!onClear && !!valueLabel
  const trigger = (
    <Button
      variant='outline'
      className={cn(
        'min-w-0 shrink px-3 font-normal',
        valueLabel && 'bg-accent',
        clearable && 'rounded-e-none border-e-0 pe-2'
      )}
    >
      <span className='truncate'>
        {label}
        {valueLabel && (
          <>
            : <span className='font-medium'>{valueLabel}</span>
          </>
        )}
      </span>
      {!clearable && (
        <ChevronDown aria-hidden className='text-muted-foreground' />
      )}
    </Button>
  )
  return (
    <div className='inline-flex max-w-full'>
      {search ? (
        <Popover open={open} onOpenChange={onOpenChange}>
          <PopoverTrigger asChild>{trigger}</PopoverTrigger>
          <PopoverContent align='start' className='w-72 p-0'>
            {/* The server or the caller matches, so cmdk only moves the focus. */}
            <Command
              shouldFilter={false}
              defaultValue={value}
              label={`Search ${label.toLowerCase()}`}
            >
              <CommandInput
                value={search.value}
                onValueChange={search.onChange}
                maxLength={256}
                placeholder={`Search ${label.toLowerCase()}…`}
              />
              <CommandList label={label}>
                {groups.map((group) => (
                  <CommandGroup
                    key={group.name}
                    heading={group.name || undefined}
                  >
                    {group.options.map((option) => (
                      <CommandItem
                        key={option.value}
                        value={option.value}
                        onSelect={() => {
                          onSelect(option.value)
                          onOpenChange(false)
                        }}
                      >
                        <OptionText option={option} />
                        {option.value === value && (
                          <>
                            <Check aria-hidden className='ms-auto' />
                            <span className='sr-only'>(selected)</span>
                          </>
                        )}
                      </CommandItem>
                    ))}
                  </CommandGroup>
                ))}
              </CommandList>
              {footer}
            </Command>
          </PopoverContent>
        </Popover>
      ) : (
        <DropdownMenu open={open} onOpenChange={onOpenChange}>
          <DropdownMenuTrigger asChild>{trigger}</DropdownMenuTrigger>
          <DropdownMenuContent align='start' className='max-w-80 min-w-52'>
            <DropdownMenuRadioGroup value={value} onValueChange={onSelect}>
              {groups.map((group) => (
                <DropdownMenuGroup
                  key={group.name}
                  aria-label={group.name || undefined}
                >
                  {group.name && (
                    <DropdownMenuLabel className='truncate text-xs text-muted-foreground'>
                      {group.name}
                    </DropdownMenuLabel>
                  )}
                  {group.options.map((option) => (
                    <DropdownMenuRadioItem
                      key={option.value}
                      value={option.value}
                    >
                      <OptionText option={option} />
                    </DropdownMenuRadioItem>
                  ))}
                </DropdownMenuGroup>
              ))}
            </DropdownMenuRadioGroup>
            {footer}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      {clearable && (
        <Button
          variant='outline'
          size='icon'
          className='w-8 rounded-s-none border-s-0 bg-accent'
          aria-label={`Clear ${label.toLowerCase()} filter`}
          onClick={onClear}
        >
          <X aria-hidden className='text-muted-foreground' />
        </Button>
      )}
    </div>
  )
}

function OptionText({ option }: { option: Option }) {
  return (
    <>
      {option.icon}
      <span className='min-w-0 truncate'>{option.label}</span>
      {option.hint && (
        <span className='min-w-0 truncate text-xs text-muted-foreground'>
          {option.hint}
        </span>
      )}
    </>
  )
}

export function StatusFilter({
  filters,
  onChange,
}: {
  filters: Filters
  onChange: (status: string) => void
}) {
  const [open, setOpen] = useState(false)
  const options = statusOptions(filters.kind)
  return (
    <FilterMenu
      label='Status'
      value={filters.status}
      valueLabel={
        options.find((option) => option.value === filters.status)?.label
      }
      options={options}
      onSelect={onChange}
      open={open}
      onOpenChange={setOpen}
    />
  )
}

type Source = Pick<Filters, 'provider' | 'connection' | 'scope'>

// Platform, connection and scope are one choice of where the work comes from.
// The options are the connections the page has already loaded.
export function SourceFilter({
  connections,
  filters,
  onChange,
}: {
  connections: WorkStationConnection[]
  filters: Filters
  onChange: (source: Source) => void
}) {
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const sources = new Map<string, Source & Option>()
  const add = (source: Source, option: Omit<Option, 'value'>) => {
    const value = sourceValue(source)
    sources.set(value, { ...source, ...option, value })
  }
  const shared = connections.filter(
    (c) => c.scopes.length > 0 && providesKind(c.provider, filters.kind)
  )
  const providers = [...new Set(shared.map((c) => c.provider))].sort()
  if (providers.length > 1 || filters.provider)
    for (const provider of new Set([...providers, filters.provider]))
      if (provider)
        add(
          { provider, connection: '', scope: '' },
          {
            label: providerName(provider),
            icon: <ProviderIcon provider={provider} />,
            group: 'Platforms',
          }
        )
  for (const connection of shared) {
    if (connection.scopes.length > 1)
      add(
        { provider: '', connection: connection.id, scope: '' },
        {
          label: `All ${scopeNoun(connection.provider, 2)}`,
          group: connection.name,
        }
      )
    for (const scope of connection.scopes) {
      const state = scopeState(connection, scope)
      add(
        { provider: '', connection: connection.id, scope: scope.id },
        {
          label: scope.name,
          hint:
            state.tone === 'paused' || state.tone === 'blocked'
              ? state.label
              : undefined,
          group: connection.name,
        }
      )
    }
  }
  const chosen = filters.provider || filters.connection || filters.scope
  const needle = search.trim().toLowerCase()
  const options = [...sources.values()].filter((option) =>
    `${option.group} ${option.label}`.toLowerCase().includes(needle)
  )
  return (
    <FilterMenu
      label='Source'
      value={sourceValue(filters)}
      valueLabel={chosen ? sourceLabel(filters, connections) : undefined}
      options={options}
      onSelect={(value) => {
        const source = sources.get(value)
        if (source)
          onChange({
            provider: source.provider,
            connection: source.connection,
            scope: source.scope,
          })
      }}
      onClear={() => onChange({ provider: '', connection: '', scope: '' })}
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        setSearch('')
      }}
      search={
        sources.size > 7 ? { value: search, onChange: setSearch } : undefined
      }
      footer={!options.length && <Note>No matching sources.</Note>}
    />
  )
}

function sourceValue({ provider, connection, scope }: Source) {
  return [provider, connection, scope].map(encodeURIComponent).join('/')
}

function sourceLabel(source: Source, connections: WorkStationConnection[]) {
  const connection = connections.find((c) => c.id === source.connection)
  if (source.scope) {
    const scopes = connection
      ? connection.scopes
      : connections.flatMap((c) => c.scopes)
    return scopes.find((s) => s.id === source.scope)?.name ?? 'Unknown source'
  }
  if (source.connection) return connection?.name ?? 'Unknown source'
  return providerName(source.provider)
}

// Options come exclusively from the workspace's visible local projection.
// Searching or paging this selector never calls a provider discovery API.
export function FacetFilter({
  station,
  dimension,
  label,
  filters,
  onChange,
}: {
  station: Station
  dimension: 'project' | 'assignee'
  label: string
  filters: Filters
  onChange: (value: string) => void
}) {
  const { client, prefix } = station
  const value = filters[dimension]
  const [open, setOpen] = useState(false)
  const [search, setSearch] = useState('')
  const needle = useDebounced(search.trim())
  const context = {
    kind: filters.kind,
    connectionId: filters.connection,
    scopeId: filters.scope,
    provider: filters.provider,
  }
  const facets = useInfiniteQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'facets', dimension, context, needle],
    initialPageParam: '',
    queryFn: ({ signal, pageParam }) =>
      client.listFilterOptions(
        {
          ...context,
          dimension,
          search: needle,
          pageSize: 50,
          pageToken: pageParam,
        },
        { signal }
      ),
    getNextPageParam: (last) => last.nextPageToken || undefined,
    placeholderData: (previous) => previous,
    enabled: open,
  })
  // A project chosen by a link has only its ID. An assignee has its name.
  const chosen = useQuery({
    ...UNCACHED,
    queryKey: [...prefix, 'facet-name', dimension, filters.kind, value],
    queryFn: async ({ signal }) => {
      const { options } = await client.listFilterOptions(
        { kind: filters.kind, dimension, search: value, pageSize: 50 },
        { signal }
      )
      return options.find((option) => option.id === value)?.name ?? ''
    },
    enabled: dimension === 'project' && !!value,
    staleTime: Infinity,
  })
  const found = new Map(
    facets.data?.pages.flatMap((page) =>
      page.options.map((option) => [option.id, option.name] as const)
    )
  )
  const names = [...found].map(([id, name]) => ({
    id,
    name: dimension === 'assignee' ? personName(name) : name,
  }))
  const options = names
    .map(({ id, name }) => ({
      value: id,
      label: name,
      // Two people with the same name are not the same person.
      hint: names.some((other) => other.name === name && other.id !== id)
        ? id.slice(0, id.indexOf(':'))
        : undefined,
    }))
    .sort((a, b) => a.label.localeCompare(b.label))
  const valueLabel =
    dimension === 'assignee'
      ? personName(value)
      : (found.get(value) ?? (chosen.data || 'Selected'))
  return (
    <FilterMenu
      label={label}
      value={value}
      valueLabel={value ? valueLabel : undefined}
      options={options}
      onSelect={onChange}
      onClear={() => onChange('')}
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        setSearch('')
      }}
      search={{ value: search, onChange: setSearch }}
      footer={
        facets.error ? (
          <Note>
            Unable to load options.{' '}
            <Button
              variant='link'
              className='h-auto p-0'
              onClick={() => void facets.refetch()}
            >
              Try again
            </Button>
          </Note>
        ) : facets.isPending ? (
          <Note>Loading…</Note>
        ) : !options.length ? (
          <Note>
            {needle
              ? `No ${label.toLowerCase()} matches “${needle}”.`
              : `No ${label.toLowerCase()} in the synced work.`}
          </Note>
        ) : (
          facets.hasNextPage && (
            <div className='border-t p-1'>
              <Button
                variant='ghost'
                size='sm'
                className='w-full'
                disabled={facets.isFetchingNextPage}
                onClick={() => void facets.fetchNextPage()}
              >
                Load more
              </Button>
            </div>
          )
        )
      }
    />
  )
}

function Note({ children }: { children: ReactNode }) {
  return (
    <p role='status' className='px-3 py-4 text-sm text-muted-foreground'>
      {children}
    </p>
  )
}

/** Searches once the typing pauses, and never in the middle of a composition. */
export function SearchField({
  value,
  onChange,
}: {
  value: string
  onChange: (value: string) => void
}) {
  const [text, setText] = useState(value)
  const [composing, setComposing] = useState(false)
  // What this field asked for and the URL does not show yet. Any other change
  // of the value came from elsewhere, like "Clear filters".
  const requested = useRef<string[]>([])
  const change = useRef(onChange)
  useEffect(() => {
    change.current = onChange
  })
  useEffect(() => {
    const index = requested.current.indexOf(value)
    if (index >= 0) requested.current.splice(0, index + 1)
    else setText(value)
  }, [value])
  useEffect(() => {
    const next = text.trim()
    if (composing || next === value.trim()) return
    const timer = setTimeout(() => {
      requested.current.push(next)
      change.current(next)
    }, 300)
    return () => clearTimeout(timer)
  }, [text, value, composing])
  return (
    <div className='relative min-w-48 flex-1'>
      <Search
        aria-hidden
        className='pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground'
      />
      <Input
        type='search'
        aria-label='Search title or ID'
        placeholder='Search title or ID'
        className='ps-9'
        value={text}
        maxLength={256}
        onChange={(event) => setText(event.target.value)}
        onCompositionStart={() => setComposing(true)}
        onCompositionEnd={() => setComposing(false)}
      />
    </div>
  )
}
