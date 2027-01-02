import { useMCPServerStatus } from '@/api/mcp-servers'
import type { MCPServerState } from '@/types/api'
import {
  StatusBadge,
  StatusPending,
  type RunStatus,
} from '@/components/butter/primitives'

const STATES: Record<MCPServerState, { status: RunStatus; label: string }> = {
  STATE_UNSPECIFIED: { status: 'never', label: 'Unknown' },
  STATE_CONFIGURED: { status: 'never', label: 'Configured' },
  STATE_CONNECTED: { status: 'success', label: 'Connected' },
  STATE_DISCONNECTED: { status: 'failed', label: 'Disconnected' },
  STATE_ERROR: { status: 'failed', label: 'Error' },
}

export function ServerStatusBadge({ id }: { id: string }) {
  const { data, isLoading } = useMCPServerStatus(id)
  if (isLoading || !data) return <StatusPending />
  return <StatusBadge {...STATES[data.status.state ?? 'STATE_UNSPECIFIED']} />
}

export function ServerStatusInline({ id }: { id: string }) {
  const { data } = useMCPServerStatus(id)
  const count = data?.status.tool_count ?? 0
  const state = (data?.status.state ?? 'STATE_UNSPECIFIED') as MCPServerState
  if (state === 'STATE_CONNECTED') {
    return <span className='text-sm'>{count}</span>
  }
  return <span className='text-sm text-muted-foreground'>-</span>
}
