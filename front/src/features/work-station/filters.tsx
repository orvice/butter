import { useEffect, useRef, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { WorkStationConnection } from '@/gen/agents/v1/workstation_pb'
import {
  ArrowDownUp,
  Check,
  ChevronDown,
  Search,
  X,
  type LucideIcon,
} from 'lucide-react'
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
  SORTS,
  statusOptions,
  type Kind,
} from './labels'
import { Note, ProviderIcon } from './parts'
import { useFacet } from './use-facet'
import { UNCACHED, type Station } from './use-station'

export type Filters = {
  kind: Kind
  status: string
  provider: string
  connection: string
  scope: string
  project: string
  assignee: string
  /** Assigned to the user. Instead of assignee, never with it. */
  mine: boolean
  q: string
  sort: string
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
export function FilterMenu({
  label,
  noun = label.toLowerCase(),
  clearLabel = `Clear ${noun} filter`,
  quiet: Quiet,
  modal,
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
  /** What the search is for. */
  noun?: string
  clearLabel?: string
  /** Looks like text, for what is not a filter. On a phone it is this icon. */
  quiet?: LucideIcon
  /** Needed inside a dialog, which keeps the rest of the page from scrolling. */
  modal?: boolean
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
      variant={Quiet ? 'ghost' : 'outline'}
      className={cn(
        'min-w-0 shrink px-3 font-normal',
        valueLabel && !Quiet && 'bg-accent',
        !Quiet && 'max-sm:px-2.5',
        clearable && 'rounded-e-none border-e-0 pe-2'
      )}
    >
      {Quiet && (
        <Quiet aria-hidden className='text-muted-foreground sm:hidden' />
      )}
      <span className={cn('truncate', Quiet && 'max-sm:sr-only')}>
        {label}
        {valueLabel && (
          <>
            : <span className='font-medium'>{valueLabel}</span>
          </>
        )}
      </span>
      {!clearable && (
        <ChevronDown
          aria-hidden
          className={cn('text-muted-foreground', Quiet && 'max-sm:hidden')}
        />
      )}
    </Button>
  )
  return (
    <div className='inline-flex max-w-full'>
      {search ? (
        <Popover open={open} onOpenChange={onOpenChange} modal={modal}>
          <PopoverTrigger asChild>{trigger}</PopoverTrigger>
          <PopoverContent align='start' className='w-72 p-0'>
            {/* The server or the caller matches, so cmdk only moves the focus. */}
            <Command
              shouldFilter={false}
              defaultValue={value}
              label={`Search ${noun}`}
            >
              <CommandInput
                value={search.value}
                onValueChange={search.onChange}
                maxLength={256}
                placeholder={`Search ${noun}…`}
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
          aria-label={clearLabel}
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
  const { names, menu } = useFacet(station, dimension, {
    kind: filters.kind,
    connectionId: filters.connection,
    scopeId: filters.scope,
    provider: filters.provider,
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
  const valueLabel =
    dimension === 'assignee'
      ? personName(value)
      : (names.get(value) ?? (chosen.data || 'Selected'))
  return (
    <FilterMenu
      {...menu}
      label={label}
      value={value}
      valueLabel={value ? valueLabel : undefined}
      onSelect={onChange}
      onClear={() => onChange('')}
    />
  )
}

export function SortMenu({
  sort,
  onChange,
}: {
  sort: string
  onChange: (sort: string) => void
}) {
  const [open, setOpen] = useState(false)
  return (
    <FilterMenu
      quiet={ArrowDownUp}
      label='Sort'
      value={sort}
      valueLabel={SORTS.find((option) => option.value === sort)?.label}
      options={SORTS}
      onSelect={onChange}
      open={open}
      onOpenChange={setOpen}
    />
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
