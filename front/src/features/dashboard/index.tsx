import { useMemo, type ReactNode } from 'react'
import { Link, type LinkProps } from '@tanstack/react-router'
import type { AutomationRun } from '@/gen/agents/v1/automation_pb'
import type { Invocation } from '@/types/api'
import { timestampMs } from '@bufbuild/protobuf/wkt'
import { toast } from 'sonner'
import { useAgents } from '@/api/agents'
import { useRunAutomationNow } from '@/api/automations'
import { useWorkspace } from '@/context/workspace-provider'
import { useAuth } from '@/hooks/use-auth'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageScroll } from '@/components/butter/page-parts'
import { AgentAvatar } from '@/components/butter/primitives'
import { Row, Rows } from '@/components/butter/rows'
import { MorphText } from '@/components/chat/motion'
import { agentIconUrl } from '@/features/agents/icon-utils'
import { isSelectableAgent } from '@/features/agui-chat/agents'
import { PlaneProcessingList } from '@/features/plane/processing-list'
import { RunRuler } from './run-ruler'
import {
  agentNameOf,
  ago,
  automationOf,
  isGoingOn,
  runsByHour,
  threadOf,
} from './runs'
import {
  useLatestRuns,
  useNeedsYou,
  useNow,
  useSystemHealth,
  type NeedsYouItem,
} from './use-needs-you'

const SHOWN = 5
const QUICK_STARTS = 6

// Home answers, in this order: does anything need me, what happened lately,
// and what goes on. It reads what the user may see of the selected workspace,
// so it works for every member; only how the deployment does is for global
// admins.
export function Dashboard() {
  const needsYou = useNeedsYou()
  const latest = useLatestRuns()
  const now = useNow()
  const { selectedWorkspaceId } = useWorkspace()

  const runs = useMemo(() => latest.data?.invocations ?? [], [latest.data])
  const goingOn = runs.filter(isGoingOn)
  const finished = runs
    .filter((run) => run.status === 'INVOCATION_STATUS_SUCCEEDED')
    .slice(0, SHOWN)
  const hours = useMemo(
    () => runsByHour(runs, !latest.data?.next_page_token, now),
    [runs, latest.data, now]
  )
  const count = needsYou.items.length

  return (
    <Page>
      <PageScroll className='mx-auto max-w-5xl space-y-9 pb-6'>
        {selectedWorkspaceId && needsYou.isLoading ? (
          <HomeSkeleton />
        ) : (
          <>
            <header>
              <h1 className='text-[1.75rem] leading-tight font-semibold tracking-tight'>
                <MorphText text={headline(count, needsYou.unread.length > 0)} />
              </h1>
              <p className='mt-1 text-sm text-muted-foreground'>
                {goingOn.length === 0
                  ? 'No runs going on.'
                  : `${goingOn.length} ${goingOn.length === 1 ? 'run' : 'runs'} going on.`}{' '}
                <SystemsNormal />
              </p>
              {needsYou.unread.length > 0 && (
                <p
                  role='alert'
                  className='mt-3 flex flex-wrap items-center gap-x-3 gap-y-1 text-sm'
                >
                  Could not read {needsYou.unread.join(', ')}.
                  <Button
                    size='sm'
                    variant='secondary'
                    onClick={needsYou.retry}
                  >
                    Try again
                  </Button>
                </p>
              )}
            </header>

            {count > 0 && (
              <Section title='Needs you'>
                <Rows label='Needs you'>
                  {needsYou.items.map((item) => (
                    <NeedsYouRow key={item.id} item={item} now={now} />
                  ))}
                </Rows>
              </Section>
            )}

            {runs.length > 0 && hours.some((hour) => hour.runs > 0) && (
              <Section
                title={
                  hours.length === 1
                    ? 'This hour'
                    : `Last ${hours.length} hours`
                }
                aside='Agent runs'
              >
                <RunRuler hours={hours} />
              </Section>
            )}

            {(goingOn.length > 0 || finished.length > 0) && (
              <div className='grid items-start gap-x-6 gap-y-9 lg:grid-cols-2'>
                {goingOn.length > 0 && (
                  <Section title='Running now'>
                    <RunRows runs={goingOn.slice(0, SHOWN)} now={now} />
                  </Section>
                )}
                {finished.length > 0 && (
                  <Section title='Finished'>
                    <RunRows runs={finished} now={now} />
                  </Section>
                )}
              </div>
            )}

            <QuickStarts />
            <PlaneProcessingList />
          </>
        )}
      </PageScroll>
    </Page>
  )
}

function headline(count: number, unread: boolean): string {
  if (count === 0) return unread ? 'Home' : 'Nothing needs you'
  return count === 1 ? '1 thing needs you' : `${count} things need you`
}

function SystemsNormal() {
  const health = useSystemHealth().data?.health
  const normal =
    health &&
    [health.mongodb, health.redis, health.runner].every(
      (part) => part?.status === 'STATUS_HEALTHY'
    )
  return normal ? (
    <span className='text-success-foreground'>All systems normal.</span>
  ) : null
}

function Section({
  title,
  aside,
  children,
}: {
  title: string
  aside?: string
  children: ReactNode
}) {
  return (
    <section className='min-w-0'>
      <div className='mb-2.5 flex items-baseline justify-between gap-4'>
        <h2 className='text-sm font-semibold'>{title}</h2>
        {aside && (
          <span className='text-[0.8rem] text-muted-foreground'>{aside}</span>
        )}
      </div>
      {children}
    </section>
  )
}

const startOf = (run: AutomationRun) =>
  run.startedAt ? timestampMs(run.startedAt) : 0

// NeedsYouRow is one thing that waits for the user, and the way to settle it.
function NeedsYouRow({ item, now }: { item: NeedsYouItem; now: number }) {
  switch (item.kind) {
    case 'system':
      return (
        <Row
          signal='failed'
          title={`${item.part} is ${item.down ? 'down' : 'degraded'}`}
          detail={item.detail || 'Part of this Butter deployment'}
        />
      )
    case 'waiting':
      return (
        <Row
          signal='waiting'
          title={`${item.run.automationName} waits for an answer`}
          detail='Paused at a question for a person'
          meta={ago(startOf(item.run), now)}
          actions={<OpenRun run={item.run} label='Answer' />}
        />
      )
    case 'automation-failed':
      return (
        <Row
          signal='failed'
          title={`${item.run.automationName} failed`}
          detail={item.run.error || 'The run ended with an error'}
          meta={ago(startOf(item.run), now)}
          actions={
            <>
              <OpenRun run={item.run} />
              <RunAgain name={item.run.automationName} />
            </>
          }
        />
      )
    case 'agent-failed':
      return (
        <Row
          signal='failed'
          title={`${agentNameOf(item.run)} failed`}
          detail={item.run.error || 'The run ended with an error'}
          meta={ago(Date.parse(item.run.started_at ?? ''), now)}
          actions={<OpenInvocation run={item.run} />}
        />
      )
    case 'sign-in':
      return (
        <Row
          signal='waiting'
          title={`${item.server} needs you to sign in again`}
          detail='Agents cannot use this MCP server until then'
          actions={
            <Button size='sm' variant='secondary' asChild>
              <Link to='/mcp-servers'>Reconnect</Link>
            </Button>
          }
        />
      )
  }
}

function OpenRun({
  run,
  label = 'Open run',
}: {
  run: AutomationRun
  label?: 'Open run' | 'Answer'
}) {
  return (
    <Button
      size='sm'
      variant={label === 'Answer' ? 'default' : 'secondary'}
      asChild
    >
      <Link
        to='/automations/$name'
        params={{ name: run.automationName }}
        search={{ run: run.id }}
        aria-label={
          label === 'Answer'
            ? `Answer ${run.automationName}`
            : `Open run of ${run.automationName}`
        }
      >
        {label}
      </Link>
    </Button>
  )
}

function RunAgain({ name }: { name: string }) {
  const runNow = useRunAutomationNow()
  return (
    <Button
      size='sm'
      variant='secondary'
      disabled={runNow.isPending}
      aria-label={`Run ${name} again`}
      onClick={() =>
        runNow.mutate(name, {
          onSuccess: () => toast.success(`${name} started`),
        })
      }
    >
      Run again
    </Button>
  )
}

// useRunLink is where a run can be read: the user's own thread, the
// automation that started it, or its session.
function useRunLink() {
  const { user } = useAuth()
  return (run: Invocation): LinkProps => {
    const thread = threadOf(run, user?.id ?? '')
    if (thread) return { to: '/chat', search: { thread } }
    const automation = automationOf(run)
    if (automation) {
      return { to: '/automations/$name', params: { name: automation } }
    }
    return {
      to: '/sessions/detail',
      search: { app: run.app_name, user: run.user_id, sid: run.session_id },
    }
  }
}

function OpenInvocation({ run }: { run: Invocation }) {
  const linkOf = useRunLink()
  return (
    <Button size='sm' variant='secondary' asChild>
      <Link {...linkOf(run)} aria-label={`Open run of ${agentNameOf(run)}`}>
        Open run
      </Link>
    </Button>
  )
}

function RunRows({ runs, now }: { runs: readonly Invocation[]; now: number }) {
  const linkOf = useRunLink()
  return (
    <Rows>
      {runs.map((run) => {
        const running = isGoingOn(run)
        const time = running ? run.started_at : run.finished_at
        return (
          <Row
            key={run.id}
            signal={running ? 'running' : 'done'}
            title={agentNameOf(run)}
            detail={run.input}
            meta={time && ago(Date.parse(time), now)}
            link={linkOf(run)}
          />
        )
      })}
    </Rows>
  )
}

// QuickStarts lead to a new chat with an agent, by its Agent ID as Chat takes
// it.
function QuickStarts() {
  const { data } = useAgents({ page_size: QUICK_STARTS * 2 })
  const agents = (data?.agents ?? [])
    .filter(isSelectableAgent)
    .slice(0, QUICK_STARTS)
  if (agents.length === 0) return null
  return (
    <Section title='Start a chat'>
      <div className='flex flex-wrap gap-2'>
        {agents.map((agent) => (
          <Link
            key={agent.agent_id}
            to='/chat'
            search={{ agent: agent.agent_id }}
            className='inline-flex h-9 max-w-full items-center gap-2 rounded-lg border bg-card ps-2 pe-3 text-[0.8rem] font-medium transition-[background-color,scale] outline-none hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring active:scale-[0.97] motion-reduce:active:scale-100'
          >
            <AgentAvatar
              name={agent.name}
              iconUrl={agentIconUrl(agent) || undefined}
              size='sm'
              className='size-5 rounded text-[0.65rem]'
            />
            <span className='truncate'>{agent.name}</span>
          </Link>
        ))}
      </div>
    </Section>
  )
}

function HomeSkeleton() {
  return (
    <div role='status' aria-label='Loading home' className='space-y-9'>
      <div className='space-y-2'>
        <Skeleton className='h-8 w-64' />
        <Skeleton className='h-4 w-48' />
      </div>
      <Skeleton className='h-44 rounded-xl' />
      <Skeleton className='h-40 rounded-xl' />
    </div>
  )
}
