import { useMemo, useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import type {
  Agent,
  AgentLifecycleStatus,
  AgentRuntimeStatus,
} from '@/types/api'
import {
  Bot,
  ArchiveRestore,
  ListTodo,
  MoreVertical,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  Trash2,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  useAgents,
  useDeleteAgent,
  useRestoreAgent,
  useReloadAgents,
  useInvokeAgent,
  useAgentRuntimeStatuses,
} from '@/api/agents'
import { AGENT_TYPE_LABELS } from '@/lib/constants'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import {
  ListTools,
  SearchField,
  Segmented,
  type SegmentOption,
} from '@/components/butter/list-tools'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { AgentAvatar, StatusBadge } from '@/components/butter/primitives'
import { Rows } from '@/components/butter/rows'
import { DeleteDialog } from '@/components/delete-dialog'
import { EmptyState } from '@/components/empty-state'
import { RequestError } from '@/components/request-error'
import { agentIconUrl } from './icon-utils'

type RuntimeState = 'running' | 'idle' | 'failed'
type RuntimeFilter = 'all' | RuntimeState

const FILTERS: readonly SegmentOption<RuntimeFilter>[] = [
  { value: 'all', label: 'All' },
  { value: 'running', label: 'Working' },
  { value: 'idle', label: 'Idle' },
  { value: 'failed', label: 'Failed' },
]

function runtimeStatusOf(rt?: AgentRuntimeStatus): RuntimeState {
  switch (rt?.state) {
    case 'AGENT_RUNTIME_STATE_RUNNING':
      return 'running'
    case 'AGENT_RUNTIME_STATE_FAILED':
      return 'failed'
    default:
      return 'idle'
  }
}

const ACTIVE_LIFECYCLES = new Set<AgentLifecycleStatus | undefined>([
  undefined,
  'AGENT_LIFECYCLE_STATUS_UNSPECIFIED',
  'AGENT_LIFECYCLE_STATUS_ACTIVE',
])

function isRunnable(agent: Agent): boolean {
  return ACTIVE_LIFECYCLES.has(agent.lifecycle_status)
}

// AgentState is what an agent does, or what its last run came to. One that
// cannot run says why instead.
function AgentState({
  agent,
  runtime,
}: {
  agent: Agent
  runtime?: AgentRuntimeStatus
}) {
  switch (agent.lifecycle_status) {
    case 'AGENT_LIFECYCLE_STATUS_DELETED':
      return <StatusBadge status='disabled' label='Deleted' />
    case 'AGENT_LIFECYCLE_STATUS_DELETING':
      return <StatusBadge status='running' label='Deleting' />
    case 'AGENT_LIFECYCLE_STATUS_MIGRATION_REQUIRED':
      return <StatusBadge status='waiting' label='Migration required' />
  }
  const lastRun = timeAgo(runtime?.last_run_at)
  const inFlight = runtime?.in_flight ?? 0
  switch (runtimeStatusOf(runtime)) {
    case 'running':
      return (
        <StatusBadge
          status='running'
          label={inFlight > 1 ? `Working on ${inFlight} runs` : 'Working'}
        />
      )
    case 'failed':
      return (
        <StatusBadge
          status='failed'
          label={lastRun ? `Failed ${lastRun}` : 'Failed'}
        />
      )
    default:
      return (
        <StatusBadge
          status='never'
          label={lastRun ? `Ran ${lastRun}` : 'Not run yet'}
        />
      )
  }
}

function timeAgo(ts?: string): string | null {
  if (!ts) return null
  const d = Date.now() - new Date(ts).getTime()
  if (d < 60_000) return `${Math.max(1, Math.floor(d / 1000))}s ago`
  if (d < 3600_000) return `${Math.floor(d / 60_000)}m ago`
  if (d < 86_400_000) return `${Math.floor(d / 3600_000)}h ago`
  return `${Math.floor(d / 86_400_000)}d ago`
}

function AgentRow({
  agent,
  runtime,
  onDelete,
  onRun,
  onRestore,
  restoring,
}: {
  agent: Agent
  runtime?: AgentRuntimeStatus
  onDelete: () => void
  onRun: () => void
  onRestore: () => void
  restoring: boolean
}) {
  const navigate = useNavigate()
  const runnable = isRunnable(agent)
  const deleted = agent.lifecycle_status === 'AGENT_LIFECYCLE_STATUS_DELETED'
  // The protocols that API tokens may run the agent over.
  const access = [
    agent.enable_a2a ? ['A2A'] : [],
    agent.enable_openai_api ? ['OpenAI API'] : [],
    agent.enable_agui ? ['AG-UI'] : [],
  ].flat()

  return (
    <li>
      <div className='group grid grid-cols-[2rem_minmax(0,1fr)_auto] items-center gap-x-3.5 gap-y-2 px-4 py-3 transition-colors hover:bg-muted/40 lg:grid-cols-[2rem_minmax(0,1.5fr)_minmax(0,1fr)_minmax(0,11rem)_auto]'>
        <AgentAvatar name={agent.name} iconUrl={agentIconUrl(agent)} />
        <div className='min-w-0'>
          <h3 className='truncate text-sm font-medium'>{agent.name}</h3>
          <p className='truncate text-[0.8rem] text-muted-foreground'>
            {agent.description || 'No description.'}
          </p>
        </div>
        <div className='min-w-0 text-xs text-muted-foreground max-lg:hidden'>
          <p className='flex gap-2.5 truncate'>
            <span>
              {AGENT_TYPE_LABELS[agent.type ?? 'AGENT_TYPE_UNSPECIFIED']}
            </span>
            {access.map((name) => (
              <span
                key={name}
                title={`API tokens can run this agent over ${name}`}
              >
                {name}
              </span>
            ))}
          </p>
          <p className='mt-0.5 truncate font-mono'>{agent.agent_id}</p>
        </div>
        <div className='max-lg:order-last max-lg:col-start-2'>
          <AgentState agent={agent} runtime={runtime} />
        </div>
        <div className='flex items-center justify-end gap-1'>
          {runnable ? (
            <Button
              size='sm'
              variant='secondary'
              // With a mouse it shows in the row that is pointed at.
              className='transition-opacity group-focus-within:opacity-100 group-hover:opacity-100 pointer-fine:lg:opacity-0'
              asChild
            >
              <Link to='/chat' search={{ agent: agent.agent_id }}>
                Start chat
              </Link>
            </Button>
          ) : deleted ? (
            <Button
              size='sm'
              variant='secondary'
              disabled={restoring}
              onClick={onRestore}
            >
              {restoring ? 'Restoring...' : 'Restore agent'}
            </Button>
          ) : null}
          <DropdownMenu>
            <DropdownMenuTrigger
              className='inline-flex size-8 items-center justify-center rounded-lg text-muted-foreground outline-none hover:bg-muted hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring'
              aria-label={`Open actions for ${agent.name}`}
            >
              <MoreVertical className='size-4' />
            </DropdownMenuTrigger>
            <DropdownMenuContent align='end' sideOffset={6}>
              {runnable && (
                <>
                  <DropdownMenuItem
                    onClick={() =>
                      navigate({
                        to: '/agents/$name/edit',
                        params: { name: agent.agent_id ?? '' },
                      })
                    }
                  >
                    <Pencil /> Edit
                  </DropdownMenuItem>
                  <DropdownMenuItem onClick={onRun}>
                    <Play /> Run once
                  </DropdownMenuItem>
                </>
              )}
              {deleted && (
                <DropdownMenuItem disabled={restoring} onClick={onRestore}>
                  <ArchiveRestore /> Restore agent
                </DropdownMenuItem>
              )}
              {!runnable && (
                <DropdownMenuItem asChild>
                  <Link to='/operations'>
                    <ListTodo /> View operations
                  </Link>
                </DropdownMenuItem>
              )}
              {runnable && <DropdownMenuSeparator />}
              {runnable && (
                <DropdownMenuItem variant='destructive' onClick={onDelete}>
                  <Trash2 /> Delete
                </DropdownMenuItem>
              )}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      </div>
    </li>
  )
}

export function AgentList() {
  const { data, isLoading } = useAgents()
  const agents = useMemo(() => data?.agents ?? [], [data?.agents])
  // Query runtime status by immutable agent_id.
  const statusParams = useMemo(
    () => ({
      agent_ids: agents.flatMap((a) => (a.agent_id ? [a.agent_id] : [])),
    }),
    [agents]
  )
  const { data: runtimeData } = useAgentRuntimeStatuses(statusParams)

  const runtimeMap = useMemo(() => {
    const m = new Map<string, AgentRuntimeStatus>()
    for (const s of runtimeData?.statuses ?? []) {
      if (s.agent_id) m.set(s.agent_id, s)
    }
    return m
  }, [runtimeData])

  const deleteMutation = useDeleteAgent()
  const restoreMutation = useRestoreAgent()
  const reloadMutation = useReloadAgents()
  const invokeMutation = useInvokeAgent()

  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState<RuntimeFilter>('all')
  const [deleteTarget, setDeleteTarget] = useState<Agent | null>(null)
  const [invokeTarget, setInvokeTarget] = useState<Agent | null>(null)
  const [invokeInput, setInvokeInput] = useState('')
  const [invokeResult, setInvokeResult] = useState<{
    session_id: string
    response: string
  } | null>(null)

  const filtered = useMemo(
    () =>
      agents.filter(
        (a) =>
          (filter === 'all' ||
            runtimeStatusOf(runtimeMap.get(a.agent_id ?? '')) === filter) &&
          (a.name.toLowerCase().includes(query.toLowerCase()) ||
            (a.description ?? '').toLowerCase().includes(query.toLowerCase()))
      ),
    [agents, query, filter, runtimeMap]
  )

  return (
    <Page>
      <PageHeader
        title='Agents'
        subtitle='Browse agents and start a conversation, or configure how they work.'
        actions={
          <>
            <Button
              variant='outline'
              size='sm'
              onClick={() =>
                reloadMutation.mutate(undefined, {
                  onSuccess: () => toast.success('Agents reloaded'),
                })
              }
              disabled={reloadMutation.isPending}
            >
              <RefreshCw
                className={cn(
                  'size-4',
                  reloadMutation.isPending && 'motion-safe:animate-spin'
                )}
              />
              Hot-reload
            </Button>
            <Button size='sm' asChild>
              <Link to='/agents/create'>
                <Plus className='size-4' />
                Create Agent
              </Link>
            </Button>
          </>
        }
      />
      <PageScroll>
        {isLoading ? (
          <div className='space-y-2'>
            {Array.from({ length: 6 }).map((_, i) => (
              <Skeleton key={i} className='h-14 rounded-xl' />
            ))}
          </div>
        ) : agents.length === 0 ? (
          <EmptyState
            icon={<Bot />}
            title='No agents yet'
            description='Agents are configurable assistants with their own model, tools, and instructions. Create one to start chatting and automating.'
            action={
              <Button asChild>
                <Link to='/agents/create'>
                  <Plus />
                  Create your first Agent
                </Link>
              </Button>
            }
          />
        ) : (
          <>
            <ListTools>
              <SearchField
                value={query}
                onValueChange={setQuery}
                placeholder='Search agents'
              />
              <Segmented
                label='State'
                options={FILTERS}
                value={filter}
                onValueChange={setFilter}
              />
            </ListTools>

            {filtered.length === 0 ? (
              <p className='py-16 text-center text-sm text-muted-foreground'>
                No agents match your filters.
              </p>
            ) : (
              <Rows label='Agents'>
                {filtered.map((a) => (
                  <AgentRow
                    key={a.agent_id}
                    agent={a}
                    runtime={runtimeMap.get(a.agent_id ?? '')}
                    onDelete={() => setDeleteTarget(a)}
                    onRun={() => {
                      setInvokeTarget(a)
                      invokeMutation.reset()
                      setInvokeResult(null)
                      setInvokeInput('')
                    }}
                    onRestore={() => {
                      if (!a.agent_id) return
                      restoreMutation.mutate(a.agent_id, {
                        onSuccess: () => toast.success('Agent restored'),
                      })
                    }}
                    restoring={
                      restoreMutation.isPending &&
                      restoreMutation.variables === a.agent_id
                    }
                  />
                ))}
              </Rows>
            )}
          </>
        )}
      </PageScroll>

      <DeleteDialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title='Delete agent'
        description={`Delete "${deleteTarget?.name}"? The agent will stop running, but its Agent ID and configuration are kept, so that it can be restored.`}
        loading={deleteMutation.isPending}
        confirmLabel='Delete agent'
        onConfirm={() => {
          if (deleteTarget) {
            deleteMutation.mutate(
              {
                agent_id: deleteTarget.agent_id,
                operation_id: crypto.randomUUID(),
              },
              {
                onSuccess: () => {
                  toast.success('Agent deleted')
                  setDeleteTarget(null)
                },
              }
            )
          }
        }}
      />

      {/* Invoke dialog */}
      <Dialog
        open={!!invokeTarget}
        onOpenChange={(o) => {
          if (!o) {
            setInvokeTarget(null)
            setInvokeResult(null)
          }
        }}
      >
        <DialogContent className='max-w-2xl'>
          <DialogHeader>
            <DialogTitle className='flex items-center gap-2'>
              <Play className='size-4' /> Run {invokeTarget?.name}
            </DialogTitle>
            <DialogDescription>
              Sends a one-off invocation via the API. Creates an ephemeral
              session.
            </DialogDescription>
          </DialogHeader>

          {!invokeResult ? (
            <div className='space-y-2'>
              <Label htmlFor='invoke-input'>Input</Label>
              <Textarea
                id='invoke-input'
                rows={5}
                placeholder='What should the agent do?'
                value={invokeInput}
                onChange={(e) => setInvokeInput(e.target.value)}
              />
              {invokeMutation.error && (
                <RequestError
                  title='The agent did not answer'
                  error={invokeMutation.error}
                />
              )}
            </div>
          ) : (
            <div className='space-y-2'>
              <div className='text-xs text-muted-foreground'>
                Session:{' '}
                <span className='font-mono'>{invokeResult.session_id}</span>
              </div>
              <div className='rounded-md border bg-muted p-3 text-sm whitespace-pre-wrap'>
                {invokeResult.response || (
                  <span className='text-muted-foreground italic'>
                    (empty response)
                  </span>
                )}
              </div>
            </div>
          )}

          <DialogFooter>
            {!invokeResult ? (
              <>
                <Button variant='outline' onClick={() => setInvokeTarget(null)}>
                  Cancel
                </Button>
                <Button
                  disabled={!invokeInput.trim() || invokeMutation.isPending}
                  onClick={() =>
                    invokeTarget &&
                    invokeMutation.mutate(
                      {
                        agent_id: invokeTarget.agent_id ?? '',
                        input: invokeInput.trim(),
                      },
                      { onSuccess: (res) => setInvokeResult(res) }
                    )
                  }
                >
                  {invokeMutation.isPending ? 'Running…' : 'Run'}
                </Button>
              </>
            ) : (
              <Button onClick={() => setInvokeTarget(null)}>Done</Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Page>
  )
}
