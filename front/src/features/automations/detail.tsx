import { useMemo, useState } from 'react'
import { Link, useNavigate, useParams, useSearch } from '@tanstack/react-router'
import { toast } from 'sonner'
import { timestampDate } from '@bufbuild/protobuf/wkt'
import { useAgents } from '@/api/agents'
import {
  useAutomation,
  useAutomationRun,
  useAutomationRuns,
  useAutomationStepRuns,
  useRunAutomationNow,
} from '@/api/automations'
import { Page } from '@/components/butter/page-parts'
import { AgentAvatar, StatusBadge, type RunStatus } from '@/components/butter/primitives'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  type Automation,
  AutomationConcurrencyPolicy,
  AutomationDeliveryType,
  AutomationNotifyOn,
  type AutomationRun,
  AutomationRunStatus,
  type AutomationStepRun,
  AutomationStepType,
} from '@/gen/agents/v1/automation_pb'
import {
  ArrowLeft,
  ChevronDown,
  ChevronRight,
  Clock,
  Pencil,
  Play,
  TriangleAlert,
} from 'lucide-react'
import { cn } from '@/lib/utils'
import { automationRunStatus, isRunSettled, stepRunStatus } from './run-status'
import { describeTrigger, isSimpleJob } from './simple-job'

function formatTime(ts?: AutomationRun['startedAt']) {
  return ts ? timestampDate(ts).toLocaleString() : '—'
}

function formatDuration(ms: bigint) {
  const n = Number(ms)
  if (n < 1000) return `${n}ms`
  return `${(n / 1000).toFixed(1)}s`
}

const DELIVERY_LABELS: Record<number, string> = {
  [AutomationDeliveryType.UNSPECIFIED]: 'log',
  [AutomationDeliveryType.LOG]: 'log',
  [AutomationDeliveryType.WEBHOOK]: 'webhook',
  [AutomationDeliveryType.NOTIFY_GROUP]: 'notify group',
  [AutomationDeliveryType.TELEGRAM_DESTINATION]: 'telegram destination',
}

function StepRunRow({ step }: { step: AutomationStepRun }) {
  const [open, setOpen] = useState(false)
  const hasDetail = !!(step.error || step.outputJson || step.inputJson)
  return (
    <div className='border-t border-border'>
      <button
        type='button'
        disabled={!hasDetail}
        onClick={() => setOpen((v) => !v)}
        className='flex w-full items-center gap-3 px-4 py-2.5 text-left text-sm enabled:hover:bg-muted/40'
      >
        <span className='w-5 text-xs tabular-nums text-muted-foreground'>{step.order + 1}</span>
        <span className='min-w-0 flex-1 truncate font-medium'>{step.stepName}</span>
        {step.attemptCount > 1 && (
          <span className='text-xs text-muted-foreground'>×{step.attemptCount}</span>
        )}
        <StatusBadge status={stepRunStatus(step.status)} />
        {hasDetail && (
          <ChevronDown
            className={cn('size-4 text-muted-foreground transition-transform', open && 'rotate-180')}
          />
        )}
      </button>
      {open && (
        <div className='space-y-2 border-t border-border bg-muted/30 px-4 py-3'>
          {step.error && <p className='text-sm text-danger-foreground'>{step.error}</p>}
          {step.outputJson && (
            <pre className='scrollbar-thin max-h-60 overflow-auto font-mono text-xs leading-5 whitespace-pre-wrap'>
              {step.outputJson}
              {step.truncated ? '\n… (truncated)' : ''}
            </pre>
          )}
        </div>
      )}
    </div>
  )
}

function Stat({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className='rounded-lg border border-border bg-card px-3 py-2.5'>
      <p className='text-xs text-muted-foreground'>{label}</p>
      <p className='mt-0.5 truncate text-sm font-medium'>{value}</p>
    </div>
  )
}

function Row({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className='flex items-center justify-between gap-4 py-2'>
      <dt className='text-muted-foreground'>{label}</dt>
      <dd className='text-right font-medium'>{value}</dd>
    </div>
  )
}

function RunPanel({ run, defaultOpen = false }: { run: AutomationRun; defaultOpen?: boolean }) {
  const [open, setOpen] = useState(defaultOpen)
  const settled = isRunSettled(run.status)
  const { data: steps = [], isLoading } = useAutomationStepRuns(open ? run.id : undefined, !settled)
  const status = automationRunStatus(run.status)

  return (
    <div className='rounded-lg border border-border bg-card' data-run-id={run.id}>
      <div className='flex flex-wrap items-center justify-between gap-2 border-b border-border px-4 py-3'>
        <div className='flex flex-wrap items-center gap-3'>
          <StatusBadge status={status} />
          {run.status === AutomationRunStatus.SKIPPED && (
            <span className='text-xs text-muted-foreground'>Skipped</span>
          )}
          <span className='text-sm text-muted-foreground'>{formatTime(run.startedAt)}</span>
          <code className='rounded bg-muted px-1.5 py-0.5 font-mono text-[0.68rem] text-muted-foreground'>
            {run.id}
          </code>
        </div>
        <span className='inline-flex items-center gap-1.5 text-xs text-muted-foreground'>
          <Clock className='size-3.5' />
          {status === 'running' ? 'In progress' : formatDuration(run.durationMs)}
        </span>
      </div>

      {run.error && (
        <div className='border-b border-border bg-danger-muted/40 px-4 py-3'>
          <div className='flex items-start gap-2 text-sm text-danger-foreground'>
            <TriangleAlert className='mt-0.5 size-4 shrink-0' />
            <div>
              <p className='font-medium'>Error</p>
              <p className='mt-0.5 text-danger-foreground/90'>{run.error}</p>
            </div>
          </div>
        </div>
      )}

      {status === 'waiting' && (
        <div className='border-b border-border bg-warning-muted/40 px-4 py-3'>
          <div className='flex items-start gap-2 text-sm'>
            <TriangleAlert className='mt-0.5 size-4 shrink-0 text-warning-foreground' />
            <div>
              <p className='font-medium text-warning-foreground'>Waiting for human input</p>
              <p className='mt-0.5 text-foreground'>
                This run paused at a human-input step. Reply in the linked chat session to resume it.
              </p>
            </div>
          </div>
        </div>
      )}

      <button
        type='button'
        onClick={() => setOpen((v) => !v)}
        className='flex w-full items-center gap-2 px-4 py-2.5 text-left text-sm hover:bg-muted/40'
      >
        <span className='text-[0.7rem] font-medium uppercase tracking-wide text-muted-foreground'>
          Steps
        </span>
        <ChevronDown
          className={cn('ml-auto size-4 text-muted-foreground transition-transform', open && 'rotate-180')}
        />
      </button>
      {open &&
        (isLoading ? (
          <Skeleton className='m-4 h-10' />
        ) : steps.length === 0 ? (
          <p className='border-t border-border px-4 py-3 text-sm text-muted-foreground'>
            No steps recorded for this run.
          </p>
        ) : (
          steps.map((step) => <StepRunRow key={step.id} step={step} />)
        ))}
    </div>
  )
}

export function AutomationDetailPage() {
  const { name } = useParams({ from: '/_authenticated/automations/$name/' })
  const { run: focusRunId } = useSearch({ from: '/_authenticated/automations/$name/' })
  const navigate = useNavigate()
  const { data: job, isLoading } = useAutomation(name ?? '')
  const { data: runData, isLoading: loadingRuns } = useAutomationRuns(name, 100)
  const { data: focusRun } = useAutomationRun(focusRunId)
  const { data: agentsData } = useAgents()
  const runNow = useRunAutomationNow()
  const [tab, setTab] = useState<'overview' | 'runs' | 'definition'>(focusRunId ? 'runs' : 'overview')

  const runs = useMemo(() => runData ?? [], [runData])
  const latest = runs[0]

  function startRun(automation: Automation) {
    runNow.mutate(automation.name, {
      onSuccess: (run) => {
        toast.success(`${automation.name} triggered`)
        setTab('runs')
        // The run id goes in the URL: the run and its steps are followed live
        // and the same id can be opened from the list, mobile, or MCP.
        navigate({
          to: '/automations/$name',
          params: { name: automation.name },
          search: { run: run.id },
          replace: true,
        })
      },
      onError: (err) => toast.error(err.message),
    })
  }

  if (isLoading) {
    return (
      <div className='p-6'>
        <Skeleton className='h-96 w-full' />
      </div>
    )
  }

  if (!job) {
    return (
      <div className='flex h-full items-center justify-center'>
        <p className='text-sm text-muted-foreground'>Automation not found.</p>
      </div>
    )
  }

  const simple = isSimpleJob(job)
  // A step references its agent by immutable agent_id; the stored agent_name
  // is only a historical display snapshot.
  const invoke = job.steps.find((st) => st.invokeAgent)?.invokeAgent
  const agentLabel = invoke
    ? agentsData?.agents?.find((a) => a.agent_id === invoke.agentId)?.name ||
      invoke.agentName ||
      invoke.agentId
    : ''
  const enabled = job.enabled
  const shownRun = focusRun ?? latest
  const status: RunStatus = enabled ? automationRunStatus(latest?.status ?? 0) : 'disabled'
  const delivery = DELIVERY_LABELS[job.delivery?.type ?? AutomationDeliveryType.LOG] ?? 'log'
  const trigger = describeTrigger(job)

  const tabs = [
    { key: 'overview' as const, label: 'Overview' },
    { key: 'runs' as const, label: `Recent runs (${runs.length})` },
    { key: 'definition' as const, label: 'Definition' },
  ]

  return (
    <Page>
      {/* header */}
      <div className='border-b border-border px-4 py-4 md:px-6'>
        <Link
          to='/automations'
          className='mb-3 inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground'
        >
          <ArrowLeft className='size-3.5' />
          Automations
          <ChevronRight className='size-3' />
          <span className='text-foreground'>{job.name}</span>
        </Link>
        <div className='flex flex-col gap-3 md:flex-row md:items-center md:justify-between'>
          <div className='flex min-w-0 items-start gap-3'>
            <AgentAvatar name={agentLabel || job.name} size='lg' />
            <div className='min-w-0'>
              <div className='flex flex-wrap items-center gap-2'>
                <h1 className='text-lg font-semibold tracking-tight'>{job.name}</h1>
                <StatusBadge status={status} />
              </div>
              <p className='mt-0.5 text-sm text-muted-foreground'>
                {simple ? (
                  <>
                    Runs <span className='text-foreground'>{agentLabel}</span> on{' '}
                    <code className='rounded bg-muted px-1 py-0.5 font-mono text-xs'>{trigger}</code>
                  </>
                ) : (
                  <>
                    <span className='text-foreground'>{trigger}</span> trigger,{' '}
                    {job.steps.length} {job.steps.length === 1 ? 'step' : 'steps'}
                  </>
                )}
              </p>
            </div>
          </div>
          <div className='flex items-center gap-2'>
            {simple && (
              <Button
                variant='outline'
                size='sm'
                onClick={() => navigate({ to: '/automations/$name/edit', params: { name: job.name } })}
              >
                <Pencil />
                Edit
              </Button>
            )}
            <Button size='sm' disabled={runNow.isPending} onClick={() => startRun(job)}>
              <Play />
              Run now
            </Button>
          </div>
        </div>

        {/* tabs */}
        <div className='mt-4 flex gap-1'>
          {tabs.map((t) => (
            <button
              key={t.key}
              type='button'
              onClick={() => setTab(t.key)}
              className={cn(
                'rounded-md px-3 py-1.5 text-sm font-medium transition-colors',
                tab === t.key
                  ? 'bg-secondary text-secondary-foreground'
                  : 'text-muted-foreground hover:text-foreground',
              )}
            >
              {t.label}
            </button>
          ))}
        </div>
      </div>

      <div className='scrollbar-thin min-h-0 flex-1 overflow-y-auto'>
        <div className='mx-auto w-full max-w-4xl px-4 py-5 md:px-6'>
          {tab === 'overview' && (
            <div className='space-y-4'>
              <div className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
                <Stat label='Trigger' value={<code className='font-mono text-xs'>{trigger}</code>} />
                <Stat label={simple ? 'Agent' : 'Steps'} value={simple ? agentLabel : job.steps.length} />
                <Stat label='Last run' value={latest ? formatTime(latest.startedAt) : 'Never'} />
                <Stat label='Delivery' value={delivery} />
              </div>
              {loadingRuns && !focusRun ? (
                <Skeleton className='h-40' />
              ) : shownRun ? (
                <div>
                  <h2 className='mb-2 text-sm font-medium'>
                    {focusRun ? 'Selected run' : 'Latest run'}
                  </h2>
                  <RunPanel key={shownRun.id} run={shownRun} defaultOpen />
                </div>
              ) : (
                <div className='rounded-lg border border-dashed border-border bg-card/40 px-6 py-10 text-center'>
                  <p className='text-sm font-medium'>This automation has never run</p>
                  <p className='mt-1 text-sm text-muted-foreground'>
                    Run it now to see execution details here.
                  </p>
                  <Button
                    size='sm'
                    className='mt-4'
                    disabled={runNow.isPending}
                    onClick={() => startRun(job)}
                  >
                    <Play />
                    Run now
                  </Button>
                </div>
              )}
            </div>
          )}

          {tab === 'runs' && (
            <div className='space-y-4'>
              {focusRun && (
                <div>
                  <h2 className='mb-2 text-sm font-medium'>Selected run</h2>
                  <RunPanel key={focusRun.id} run={focusRun} defaultOpen />
                </div>
              )}
              {loadingRuns ? (
                <Skeleton className='h-40' />
              ) : runs.length === 0 && !focusRun ? (
                <p className='py-16 text-center text-sm text-muted-foreground'>
                  No runs recorded yet.
                </p>
              ) : (
                runs
                  .filter((r) => r.id !== focusRun?.id)
                  .map((r) => <RunPanel key={r.id} run={r} />)
              )}
            </div>
          )}

          {tab === 'definition' && (
            <div className='space-y-4'>
              <div className='rounded-lg border border-border bg-card p-4'>
                <h2 className='text-sm font-medium'>Trigger</h2>
                <dl className='mt-3 divide-y divide-border text-sm'>
                  <Row
                    label={job.trigger?.schedule ? 'Schedule (cron)' : 'Type'}
                    value={
                      <code className='rounded bg-muted px-1.5 py-0.5 font-mono text-xs'>{trigger}</code>
                    }
                  />
                  {job.trigger?.schedule && (
                    <Row label='Timezone' value={job.trigger.schedule.timezone || 'UTC'} />
                  )}
                  <Row label='Enabled' value={enabled ? 'Yes' : 'No'} />
                  <Row
                    label='Concurrency'
                    value={(AutomationConcurrencyPolicy[job.policy?.concurrency ?? 0] ?? 'SKIP').toLowerCase()}
                  />
                  {job.policy?.timeout ? (
                    <Row label='Timeout' value={`${Number(job.policy.timeout.seconds)}s`} />
                  ) : null}
                  {job.policy?.retry?.maxAttempts ? (
                    <Row
                      label='Retry'
                      value={`${job.policy.retry.maxAttempts} attempts, ${Number(job.policy.retry.backoff?.seconds ?? 0)}s backoff`}
                    />
                  ) : null}
                </dl>
              </div>
              <div className='rounded-lg border border-border bg-card p-4'>
                <h2 className='text-sm font-medium'>Steps</h2>
                <ol className='mt-3 divide-y divide-border text-sm'>
                  {job.steps.map((step, index) => (
                    <li key={`${step.name}-${index}`} className='py-2'>
                      <div className='flex items-center justify-between gap-4'>
                        <span className='font-medium'>
                          {index + 1}. {step.name}
                        </span>
                        <span className='text-xs text-muted-foreground'>
                          {AutomationStepType[step.type]?.toLowerCase().replace(/_/g, ' ')}
                        </span>
                      </div>
                      {step.invokeAgent?.input && (
                        <pre className='scrollbar-thin mt-2 overflow-auto rounded-md bg-muted/60 p-2.5 font-mono text-xs leading-5 whitespace-pre-wrap'>
                          {step.invokeAgent.input}
                        </pre>
                      )}
                    </li>
                  ))}
                </ol>
              </div>
              <div className='rounded-lg border border-border bg-card p-4'>
                <h2 className='text-sm font-medium'>Delivery</h2>
                <dl className='mt-3 divide-y divide-border text-sm'>
                  <Row label='Delivery' value={delivery} />
                  <Row
                    label='Notify on'
                    value={(AutomationNotifyOn[job.notifyOn] ?? 'ALWAYS').toLowerCase()}
                  />
                  {job.delivery?.webhookUrl && (
                    <Row
                      label='Webhook'
                      value={<span className='break-all font-mono text-xs'>{job.delivery.webhookUrl}</span>}
                    />
                  )}
                  {job.delivery?.notifyGroupName && (
                    <Row label='Notify group' value={job.delivery.notifyGroupName} />
                  )}
                  {job.delivery?.telegramDestinationId && (
                    <Row label='Telegram destination' value={job.delivery.telegramDestinationId} />
                  )}
                </dl>
              </div>
            </div>
          )}
        </div>
      </div>
    </Page>
  )
}
