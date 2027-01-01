import { useId, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import type { MCPGatewayCall } from '@/gen/agents/v1/mcp_gateway_pb'
import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt'
import { ChevronRight } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { gatewayLogLink } from './links'
import { CALL_RESULT_NAMES, CALL_RESULTS, type LogSearch } from './log-search'

interface CallTableProps {
  calls: MCPGatewayCall[]
  /** The filters in force, which the links in a record add to. */
  search: LogSearch
}

// Narrow screens show these columns only in the opened record.
const WIDE_ONLY = 'hidden lg:table-cell'

export function CallTable({ calls, search }: CallTableProps) {
  return (
    <div className='rounded-[0.6rem] border border-transparent bg-card shadow-card'>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Time</TableHead>
            <TableHead className={WIDE_ONLY}>Key</TableHead>
            <TableHead className={WIDE_ONLY}>Server</TableHead>
            <TableHead>Tool</TableHead>
            <TableHead>Result</TableHead>
            <TableHead className={WIDE_ONLY}>Duration</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {calls.map((call) => (
            <CallRows key={call.id} call={call} search={search} />
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

const formatTime = (time: Timestamp | undefined) =>
  time ? timestampDate(time).toLocaleString() : '—'

function formatDuration(ms: bigint): string {
  return ms < 1000n ? `${ms} ms` : `${(Number(ms) / 1000).toFixed(1)} s`
}

function ResultBadge({ call }: { call: MCPGatewayCall }) {
  const name = CALL_RESULT_NAMES.find(
    (candidate) => CALL_RESULTS[candidate].value === call.result
  )
  if (!name) return <Badge variant='outline'>Unknown</Badge>
  const { label, className } = CALL_RESULTS[name]
  return <Badge className={className}>{label}</Badge>
}

/** A call, and once it is opened a second row with the rest of its record. */
function CallRows({
  call,
  search,
}: {
  call: MCPGatewayCall
  search: LogSearch
}) {
  const [isOpen, setIsOpen] = useState(false)
  const detailsId = useId()
  // A denied call can name a tool of any length.
  const clipped = 'max-w-24 truncate sm:max-w-48'

  return (
    <>
      <TableRow>
        <TableCell className='p-0'>
          <button
            type='button'
            aria-expanded={isOpen}
            aria-controls={isOpen ? detailsId : undefined}
            onClick={() => setIsOpen(!isOpen)}
            className='flex w-full items-center gap-2 rounded-md px-2 py-3 text-start text-xs whitespace-normal outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:ring-inset sm:whitespace-nowrap'
          >
            <ChevronRight
              aria-hidden
              className={cn(
                'size-4 shrink-0 text-muted-foreground transition-transform',
                isOpen && 'rotate-90'
              )}
            />
            {formatTime(call.startedAt)}
          </button>
        </TableCell>
        <TableCell className={cn(WIDE_ONLY, clipped)}>
          {call.keyName || call.keyId}
        </TableCell>
        <TableCell className={cn(WIDE_ONLY, clipped)}>
          {call.serverId}
        </TableCell>
        <TableCell className={cn('font-mono text-xs', clipped)}>
          {call.tool || (
            <span className='text-muted-foreground'>{call.method}</span>
          )}
        </TableCell>
        <TableCell>
          <ResultBadge call={call} />
        </TableCell>
        <TableCell className={cn(WIDE_ONLY, 'text-xs tabular-nums')}>
          {formatDuration(call.durationMs)}
        </TableCell>
      </TableRow>
      {isOpen && (
        <TableRow id={detailsId} className='bg-muted/30 hover:bg-muted/30'>
          <TableCell colSpan={6} className='p-4 whitespace-normal'>
            <CallDetails call={call} search={search} />
          </TableCell>
        </TableRow>
      )}
    </>
  )
}

function CallDetails({
  call,
  search,
}: {
  call: MCPGatewayCall
  search: LogSearch
}) {
  const filterLink = 'text-xs text-muted-foreground underline'
  return (
    <div className='space-y-4 text-sm wrap-anywhere'>
      <dl className='grid gap-3 sm:grid-cols-2 lg:grid-cols-4'>
        <Detail term='Key'>
          {call.keyName || call.keyId}{' '}
          <Link
            {...gatewayLogLink({ ...search, key: call.keyId })}
            className={filterLink}
          >
            Filter by key
          </Link>
        </Detail>
        <Detail term='Server'>
          {call.serverId}{' '}
          <Link
            {...gatewayLogLink({ ...search, server: call.serverId })}
            className={filterLink}
          >
            Filter by server
          </Link>
        </Detail>
        <Detail term='Method'>{call.method}</Detail>
        <Detail term='Tool'>{call.tool || '—'}</Detail>
        <Detail term='Duration'>{formatDuration(call.durationMs)}</Detail>
        <Detail term='Error code'>{call.errorCode || '—'}</Detail>
        <Detail term='Deleted after'>{formatTime(call.expiresAt)}</Detail>
      </dl>
      <div className='space-y-1'>
        <h3 className='text-xs text-muted-foreground'>Arguments</h3>
        {call.arguments ? (
          <>
            <pre className='rounded-md border bg-background p-3 font-mono text-xs wrap-anywhere whitespace-pre-wrap'>
              {call.arguments}
            </pre>
            <p className='text-xs text-muted-foreground'>
              Originally {call.argumentsSize.toLocaleString()} bytes.{' '}
              {call.argumentsTruncated && 'Cut: only the beginning is kept. '}
              Secrets are recognized by the names of their fields, so one under
              another name can still be here.
            </p>
          </>
        ) : (
          <p className='text-sm'>None on record</p>
        )}
      </div>
    </div>
  )
}

function Detail({ term, children }: { term: string; children: ReactNode }) {
  return (
    <div>
      <dt className='text-xs text-muted-foreground'>{term}</dt>
      <dd>{children}</dd>
    </div>
  )
}
