import { Link, useNavigate, useParams } from '@tanstack/react-router'
import { ConnectError } from '@connectrpc/connect'
import { toast } from 'sonner'
import { ArrowLeft, ChevronRight } from 'lucide-react'
import { isVersionConflict, useAutomation, useUpdateAutomation } from '@/api/automations'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import type { Automation } from '@/gen/agents/v1/automation_pb'
import { AutomationForm } from './form'
import { SIMPLE_JOB_UPDATE_PATHS, isSimpleJob } from './simple-job'

export function AutomationEditPage() {
  const { name } = useParams({ from: '/_authenticated/automations/$name/edit' })
  const navigate = useNavigate()
  const { data: automation, isLoading } = useAutomation(name ?? '')
  const updateMutation = useUpdateAutomation()

  function handleSubmit(next: Automation) {
    if (!automation) return
    updateMutation.mutate(
      { automation: next, paths: SIMPLE_JOB_UPDATE_PATHS, expectedVersion: automation.version },
      {
        onSuccess: () => {
          toast.success('Automation updated')
          navigate({ to: '/automations/$name', params: { name: next.name } })
        },
        onError: (err) =>
          toast.error(
            isVersionConflict(err)
              ? 'This automation was changed elsewhere. The latest version is loaded; review it and save again.'
              : ConnectError.from(err).rawMessage,
          ),
      },
    )
  }

  if (isLoading) {
    return (
      <div className='p-6'>
        <Skeleton className='h-96 w-full' />
      </div>
    )
  }

  if (!automation) {
    return (
      <div className='flex h-full items-center justify-center'>
        <p className='text-sm text-muted-foreground'>Automation not found.</p>
      </div>
    )
  }

  const simple = isSimpleJob(automation)

  return (
    <Page>
      <PageHeader
        className='max-w-3xl'
        title={`Edit ${automation.name}`}
        subtitle='Update the schedule, agent, reliability, and delivery settings.'
        breadcrumb={
          <Link
            to='/automations/$name'
            params={{ name: automation.name }}
            className='inline-flex min-w-0 items-center gap-1.5 hover:text-foreground'
          >
            <ArrowLeft className='size-3.5 shrink-0' />
            <span>Automations</span>
            <ChevronRight className='size-3 shrink-0' />
            <span className='truncate'>{automation.name}</span>
            <ChevronRight className='size-3 shrink-0' />
            <span className='text-foreground'>Edit</span>
          </Link>
        }
      />
      <PageScroll className='max-w-3xl'>
        {simple ? (
          // Keyed by version: a refetch after a conflict reloads the form
          // from the version another writer saved.
          <AutomationForm
            key={automation.version}
            mode='edit'
            initialValue={automation}
            loading={updateMutation.isPending}
            submitLabel='Save Changes'
            onCancel={() => navigate({ to: '/automations/$name', params: { name: automation.name } })}
            onSubmit={handleSubmit}
          />
        ) : (
          <div className='rounded-lg border border-border bg-card p-5 text-sm'>
            <p className='font-medium'>This automation can&apos;t be edited with the simple form</p>
            <p className='mt-1 text-muted-foreground'>
              The simple form edits a scheduled automation with one agent step. This one uses a
              different trigger, conditions, or several steps. You can still enable, disable, and
              run it from the list or its detail page.
            </p>
            <Button
              className='mt-4'
              variant='outline'
              size='sm'
              onClick={() => navigate({ to: '/automations/$name', params: { name: automation.name } })}
            >
              Back to automation
            </Button>
          </div>
        )}
      </PageScroll>
    </Page>
  )
}
