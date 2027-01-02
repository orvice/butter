import { Link } from '@tanstack/react-router'
import type { WorkStationConnection } from '@/gen/agents/v1/workstation_pb'
import { ChevronDown } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { plural, scopeState, syncSummary } from './labels'
import { Ago, ProviderIcon, ToneDot } from './parts'

/** One line on how current the list is, and behind it the state per source. */
export function SyncStatus({
  connections,
  canManage,
  now,
}: {
  connections: WorkStationConnection[]
  canManage: boolean
  now: number
}) {
  const summary = syncSummary(connections, now)
  if (!summary) return null
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button variant='ghost' className='font-normal text-muted-foreground'>
          <ToneDot tone={summary.tone} />
          {summary.label}
          <ChevronDown aria-hidden />
        </Button>
      </PopoverTrigger>
      <PopoverContent
        align='end'
        aria-label='Sync status'
        className='max-h-[min(28rem,var(--radix-popover-content-available-height))] w-[min(26rem,calc(100vw-2rem))] space-y-4 overflow-y-auto'
      >
        {connections
          .filter((connection) => connection.scopes.length > 0)
          .map((connection) => (
            <section key={connection.id}>
              <h3 className='flex items-center gap-2 text-sm font-medium'>
                <ProviderIcon provider={connection.provider} />
                {canManage ? (
                  <Link
                    to='/work-station/connections/$id'
                    params={{ id: connection.id }}
                    className='truncate underline-offset-4 hover:underline'
                  >
                    {connection.name}
                  </Link>
                ) : (
                  <span className='truncate'>{connection.name}</span>
                )}
              </h3>
              <ul className='mt-1 space-y-2'>
                {connection.scopes.map((scope) => {
                  const state = scopeState(connection, scope)
                  return (
                    <li key={scope.id} className='text-sm'>
                      <span className='flex items-center justify-between gap-3'>
                        <span className='truncate'>{scope.name}</span>
                        <span className='inline-flex shrink-0 items-center gap-1.5'>
                          <ToneDot tone={state.tone} />
                          {state.label}
                        </span>
                      </span>
                      <span className='text-xs text-muted-foreground'>
                        {scope.lastSuccessAt ? (
                          <>
                            Last synced{' '}
                            <Ago at={scope.lastSuccessAt} now={now} /> ·{' '}
                            {plural(scope.scannedItems, 'item')}
                          </>
                        ) : (
                          'Not synced yet'
                        )}
                      </span>
                    </li>
                  )
                })}
              </ul>
            </section>
          ))}
      </PopoverContent>
    </Popover>
  )
}
