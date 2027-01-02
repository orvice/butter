import { Link } from '@tanstack/react-router'
import type { WorkStationConnection } from '@/gen/agents/v1/workstation_pb'
import { Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { DataTable, type Column } from '@/components/data-table'
import { Crumbs, FormError, OwnersOnly } from './connection-parts'
import {
  connectionState,
  lastSynced,
  providerName,
  scopeNoun,
  timeAgo,
} from './labels'
import { ProviderIcon, ToneDot } from './parts'
import { useConnections, useNow, useStation } from './use-station'

export function WorkStationConnectionsPage() {
  return (
    <Page>
      <OwnersOnly>
        <ConnectionList />
      </OwnersOnly>
    </Page>
  )
}

function ConnectionList() {
  const { data, error, isPending } = useConnections(useStation())
  const now = useNow()
  const add = (
    <Button asChild>
      <Link to='/work-station/connections/create'>
        <Plus aria-hidden />
        Add connection
      </Link>
    </Button>
  )
  const columns: Column<WorkStationConnection>[] = [
    {
      header: 'Connection',
      cell: (c) => (
        <div className='flex items-center gap-3'>
          <ProviderIcon provider={c.provider} />
          <div className='min-w-0'>
            <Link
              to='/work-station/connections/$id'
              params={{ id: c.id }}
              className='font-medium underline-offset-4 hover:underline'
            >
              {c.name}
            </Link>
            <div className='text-xs text-muted-foreground'>
              {providerName(c.provider)}
              {c.externalWorkspaceSlug && ` · ${c.externalWorkspaceSlug}`}
            </div>
          </div>
        </div>
      ),
    },
    {
      header: 'Shared',
      cell: (c) =>
        `${c.scopes.length} ${scopeNoun(c.provider, c.scopes.length)}`,
    },
    {
      header: 'Status',
      cell: (c) => {
        const state = connectionState(c)
        return (
          <span className='inline-flex items-center gap-2'>
            <ToneDot tone={state.tone} />
            {state.label}
          </span>
        )
      },
    },
    {
      header: 'Last synced',
      cell: (c) => {
        const at = lastSynced(c.scopes)
        return at ? timeAgo(at, now) : 'Never'
      },
    },
  ]
  return (
    <>
      <PageHeader
        breadcrumb={<Crumbs />}
        title='Connections'
        subtitle='What Work Station reads. Everything a connection shares, descriptions included, is visible to every member of this workspace.'
        actions={data?.connections.length ? add : undefined}
      />
      <PageScroll className='space-y-4'>
        <FormError error={error} />
        {(data || isPending) && (
          <DataTable
            columns={columns}
            data={data?.connections}
            isLoading={isPending}
            emptyMessage='No connections yet'
            emptyDescription='Connect GitHub, GitLab, Linear or Plane, then choose what to share.'
            emptyAction={add}
          />
        )}
      </PageScroll>
    </>
  )
}
