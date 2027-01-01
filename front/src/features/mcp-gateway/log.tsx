import { useState, type FormEvent, type ReactNode } from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { ChevronLeft, ChevronRight, Filter, Lock } from 'lucide-react'
import {
  useMCPGatewayCalls,
  useMCPGatewayKeys,
  type MCPGatewayCallFilter,
} from '@/api/mcp-gateway'
import { useMCPServers } from '@/api/mcp-servers'
import { useWorkspaceMembers } from '@/api/workspaces'
import { useAuth } from '@/hooks/use-auth'
import { useWorkspace } from '@/hooks/use-workspace'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { EmptyState } from '@/components/empty-state'
import { CallTable } from './call-table'
import { LoadError } from './load-error'
import {
  CALL_RESULT_NAMES,
  CALL_RESULTS,
  type CallResultName,
  type LogSearch,
} from './log-search'
import { isoTime, MAX_INPUT_TIME, toInputTime } from './time-input'

/** What MCP clients called through the gateway. */
export function GatewayLogPage() {
  const { isLoading: isLoadingUser, isAdmin } = useAuth()
  const { selectedWorkspaceId } = useWorkspace()
  const { canManage, isLoading: isLoadingRole } = useCanManageWorkspace()
  // What the role comes from: without it, nobody knows who may read the log.
  const {
    data: members,
    error,
    refetch,
  } = useWorkspaceMembers(isAdmin ? '' : selectedWorkspaceId)

  let content: ReactNode
  if (canManage) {
    content = <GatewayLog />
  } else if (isLoadingUser || isLoadingRole) {
    content = <Skeleton className='h-40' />
  } else if (error && !members) {
    content = (
      <LoadError
        title='Your role in this workspace could not be loaded'
        error={error}
        onRetry={() => void refetch()}
      />
    )
  } else {
    content = (
      <EmptyState
        icon={<Lock className='size-6' />}
        title='Only owners and admins can read this log'
        description='It shows what the clients of everybody in the workspace sent to its tools. Ask an owner or admin if you need something from it.'
      />
    )
  }

  return (
    <Page>
      <PageHeader
        title='MCP Gateway log'
        subtitle='The tool calls and tool listings that came through the gateway. What the servers answered is not kept.'
      />
      <PageScroll>{content}</PageScroll>
    </Page>
  )
}

function GatewayLog() {
  const { selectedWorkspaceId } = useWorkspace()
  const search = useSearch({ from: '/_authenticated/mcp-gateway-log' })
  return (
    <>
      <LogFilters search={search} />
      {/* Other filters start on the first page, however they were changed. */}
      <CallLog
        key={JSON.stringify([selectedWorkspaceId, search])}
        workspaceId={selectedWorkspaceId}
        search={search}
      />
    </>
  )
}

function toCallFilter(search: LogSearch): MCPGatewayCallFilter {
  return {
    keyId: search.key,
    serverId: search.server,
    tool: search.tool,
    result: search.result && CALL_RESULTS[search.result].value,
    from: search.from,
    to: search.to,
  }
}

interface CallLogProps {
  workspaceId: string
  search: LogSearch
}

function CallLog({ workspaceId, search }: CallLogProps) {
  // The tokens of the pages up to the one that is shown.
  const [tokens, setTokens] = useState([''])
  const { data, isPending, isFetching, error, refetch } = useMCPGatewayCalls(
    workspaceId,
    toCallFilter(search),
    tokens[tokens.length - 1]
  )
  const isFiltered = Object.values(search).some(Boolean)
  const nextToken = data?.nextPageToken

  return (
    <section aria-label='Calls' aria-busy={isFetching}>
      {error && (
        <LoadError
          title='The log could not be loaded'
          error={error}
          isRetrying={isFetching}
          onRetry={() => void refetch()}
        />
      )}
      {isPending && (
        <div role='status' className='space-y-3'>
          <span className='sr-only'>Loading the log…</span>
          {Array.from({ length: 5 }, (_, i) => (
            <Skeleton key={i} className='h-12' />
          ))}
        </div>
      )}
      {data && data.calls.length === 0 && (
        <EmptyState
          title={
            isFiltered ? 'No calls match these filters' : 'No calls on record'
          }
          description={
            isFiltered
              ? 'Calls are also deleted once their server’s retention time is over.'
              : 'Calls appear here once a client uses a gateway key.'
          }
        />
      )}
      {data && data.calls.length > 0 && (
        <CallTable calls={data.calls} search={search} />
      )}
      {(tokens.length > 1 || nextToken) && (
        <nav
          aria-label='Pages of the log'
          className='mt-3 flex items-center justify-end gap-2 text-xs text-muted-foreground'
        >
          <Button
            type='button'
            size='icon'
            variant='outline'
            aria-label='Previous page'
            disabled={tokens.length === 1}
            onClick={() => setTokens(tokens.slice(0, -1))}
          >
            <ChevronLeft />
          </Button>
          <span aria-live='polite'>Page {tokens.length}</span>
          <Button
            type='button'
            size='icon'
            variant='outline'
            aria-label='Next page'
            disabled={!nextToken}
            onClick={() => nextToken && setTokens([...tokens, nextToken])}
          >
            <ChevronRight />
          </Button>
        </nav>
      )}
    </section>
  )
}

const toInput = (time: string | undefined) =>
  time ? toInputTime(new Date(time)) : ''

function LogFilters({ search }: { search: LogSearch }) {
  const { selectedWorkspaceId } = useWorkspace()
  const { data: keys } = useMCPGatewayKeys(selectedWorkspaceId)
  const { data: servers } = useMCPServers()
  const navigate = useNavigate({ from: '/mcp-gateway-log' })

  // What the address holds is edited here until it is applied. A link or the
  // back button replaces it.
  const [draft, setDraft] = useState(search)
  const [applied, setApplied] = useState(search)
  if (applied !== search) {
    setApplied(search)
    setDraft(search)
  }
  const edit = (change: LogSearch) => setDraft({ ...draft, ...change })

  function apply(next: LogSearch) {
    setDraft(next)
    void navigate({ search: next })
  }
  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    apply({ ...draft, tool: draft.tool?.trim() || undefined })
  }

  return (
    <search>
      <Card className='mb-4 py-0'>
        <CardContent className='p-4'>
          <form
            className='grid gap-3 sm:grid-cols-2 xl:grid-cols-4'
            onSubmit={handleSubmit}
          >
            <FilterSelect
              id='gateway-log-key'
              label='Key'
              all='All keys'
              value={draft.key}
              options={(keys ?? []).map((key) => ({
                value: key.id,
                label: `${key.name} (${key.prefix}…)`,
              }))}
              onChange={(key) => edit({ key })}
            />
            <FilterSelect
              id='gateway-log-server'
              label='Server'
              all='All servers'
              value={draft.server}
              options={(servers?.mcp_servers ?? []).flatMap(({ id, name }) =>
                id ? [{ value: id, label: name }] : []
              )}
              onChange={(server) => edit({ server })}
            />
            <div className='space-y-1'>
              <Label htmlFor='gateway-log-tool' className='text-xs'>
                Tool
              </Label>
              <Input
                id='gateway-log-tool'
                placeholder='Exact name'
                autoComplete='off'
                autoCapitalize='none'
                autoCorrect='off'
                spellCheck={false}
                value={draft.tool ?? ''}
                onChange={(event) =>
                  edit({ tool: event.target.value || undefined })
                }
              />
            </div>
            <FilterSelect
              id='gateway-log-result'
              label='Result'
              all='All results'
              value={draft.result}
              options={CALL_RESULT_NAMES.map((name) => ({
                value: name,
                label: CALL_RESULTS[name].label,
              }))}
              onChange={(result) => edit({ result: result as CallResultName })}
            />
            <div className='space-y-1'>
              <Label htmlFor='gateway-log-from' className='text-xs'>
                From
              </Label>
              <Input
                id='gateway-log-from'
                type='datetime-local'
                max={MAX_INPUT_TIME}
                value={toInput(draft.from)}
                onChange={(event) =>
                  edit({ from: isoTime(event.target.value) })
                }
              />
            </div>
            <div className='space-y-1'>
              <Label htmlFor='gateway-log-to' className='text-xs'>
                Before
              </Label>
              <Input
                id='gateway-log-to'
                type='datetime-local'
                min={toInput(draft.from) || undefined}
                max={MAX_INPUT_TIME}
                value={toInput(draft.to)}
                onChange={(event) => edit({ to: isoTime(event.target.value) })}
              />
            </div>
            <div className='flex items-end gap-2 sm:col-span-2'>
              <Button type='submit' className='flex-1'>
                <Filter /> Apply
              </Button>
              <Button type='button' variant='outline' onClick={() => apply({})}>
                Clear
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>
    </search>
  )
}

const ALL = '__all__'

interface FilterSelectProps {
  id: string
  label: string
  /** The label of the choice that does not filter. */
  all: string
  value: string | undefined
  options: Array<{ value: string; label: string }>
  onChange: (value: string | undefined) => void
}

function FilterSelect(props: FilterSelectProps) {
  const { id, label, all, value, options, onChange } = props
  // The records outlive what they name, so a link can name what is gone.
  const isUnknown = value && !options.some((option) => option.value === value)
  return (
    <div className='space-y-1'>
      <Label htmlFor={id} className='text-xs'>
        {label}
      </Label>
      <Select
        value={value ?? ALL}
        onValueChange={(next) => {
          // Radix reports '' when the address brings a value that had no
          // option yet. Nobody chose that.
          if (next) onChange(next === ALL ? undefined : next)
        }}
      >
        <SelectTrigger id={id} className='w-full min-w-0'>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value={ALL}>{all}</SelectItem>
          {isUnknown && <SelectItem value={value}>{value}</SelectItem>}
          {options.map((option) => (
            <SelectItem key={option.value} value={option.value}>
              {option.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}
