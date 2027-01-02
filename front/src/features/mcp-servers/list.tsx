import { useEffect, useState } from 'react'
import { Link, useNavigate, useSearch } from '@tanstack/react-router'
import {
  Server,
  MoreHorizontal,
  Pencil,
  Trash2,
  LogIn,
  Unplug,
  ScrollText,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  useDisconnectMCPServerOAuth,
  useDeleteMCPServer,
  useMCPServerOAuthStatus,
  useMCPServers,
  useStartMCPServerOAuth,
} from '@/api/mcp-servers'
import { MCP_TRANSPORT_LABELS } from '@/lib/constants'
import type {
  MCPOAuthConnectionState,
  MCPServer,
  MCPServerAuthType,
} from '@/types/api'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import {
  StatusBadge,
  StatusPending,
  type RunStatus,
} from '@/components/butter/primitives'
import { DataTable, type Column } from '@/components/data-table'
import { DeleteDialog } from '@/components/delete-dialog'
import { gatewayLogLink } from '@/features/mcp-gateway/links'
import { ServerStatusBadge, ServerStatusInline } from './status-cell'
import { ServerTools } from './tools'

export function MCPServerList() {
  const { data, isLoading } = useMCPServers()
  const deleteMutation = useDeleteMCPServer()
  // Not in the menu: it unmounts on a click, and the callbacks of a mutate()
  // call do not run once its component is gone.
  const startOAuth = useStartMCPServerOAuth()
  const disconnectOAuth = useDisconnectMCPServerOAuth()
  const navigate = useNavigate()
  const { canManage } = useCanManageWorkspace()
  const { mcp_oauth: oauthResult } = useSearch({ from: '/_authenticated/mcp-servers/' })
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null)

  useEffect(() => {
    if (!oauthResult) return
    if (oauthResult === 'success') {
      toast.success('OAuth connection completed')
    } else {
      toast.error('OAuth connection failed')
    }
    navigate({
      to: '.',
      replace: true,
      search: (prev) => ({ ...prev, mcp_oauth: undefined, server_id: undefined }),
    })
  }, [oauthResult, navigate])

  const connect = (serverId: string) =>
    startOAuth.mutate(
      { serverId, returnUrl: `${window.location.origin}/mcp-servers` },
      { onSuccess: (started) => window.location.assign(started.authorization_url) }
    )
  const disconnect = (serverId: string) =>
    disconnectOAuth.mutate(serverId, {
      onSuccess: () => toast.success('OAuth connection disconnected'),
    })

  const servers = data?.mcp_servers ?? []

  const columns: Column<MCPServer>[] = [
    {
      header: 'Server',
      cell: (row) => (
        <div className='min-w-0'>
          <Link
            to='/mcp-servers/$id/edit'
            params={{ id: row.id ?? '' }}
            className='font-medium underline-offset-4 hover:underline'
          >
            {row.name}
          </Link>
          <div className='max-w-sm truncate font-mono text-xs text-muted-foreground'>
            {row.url || '-'}
          </div>
        </div>
      ),
    },
    {
      header: 'Transport',
      cell: (row) =>
        MCP_TRANSPORT_LABELS[row.transport ?? 'MCP_SERVER_TRANSPORT_UNSPECIFIED'],
    },
    {
      header: 'Status',
      cell: (row) => <ServerStatusBadge id={row.id ?? ''} />,
    },
    {
      header: 'Sign-in',
      cell: (row) => (
        <AuthCell
          server={row}
          connecting={startOAuth.isPending}
          onConnect={() => connect(row.id ?? '')}
        />
      ),
    },
    {
      header: 'Tools',
      cell: (row) => <ServerStatusInline id={row.id ?? ''} />,
    },
    {
      header: '',
      cell: (row) => (
        <div className='flex justify-end'>
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button variant='ghost' size='icon' aria-label={`Actions for ${row.name}`}>
                <MoreHorizontal className='h-4 w-4' />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align='end'>
              <DropdownMenuItem
                onClick={() =>
                  navigate({ to: '/mcp-servers/$id/edit', params: { id: row.id ?? '' } })
                }
              >
                <Pencil className='mr-2 h-4 w-4' /> Edit
              </DropdownMenuItem>
              {authType(row) === 'MCP_SERVER_AUTH_TYPE_OAUTH2' && row.id && (
                <>
                  <DropdownMenuItem
                    disabled={startOAuth.isPending}
                    onClick={() => connect(row.id ?? '')}
                  >
                    <LogIn className='mr-2 h-4 w-4' /> Connect OAuth
                  </DropdownMenuItem>
                  <DropdownMenuItem
                    disabled={disconnectOAuth.isPending}
                    onClick={() => disconnect(row.id ?? '')}
                  >
                    <Unplug className='mr-2 h-4 w-4' /> Disconnect OAuth
                  </DropdownMenuItem>
                </>
              )}
              {canManage && (
                <DropdownMenuItem asChild>
                  <Link {...gatewayLogLink({ server: row.id })}>
                    <ScrollText className='mr-2 h-4 w-4' /> Gateway log
                  </Link>
                </DropdownMenuItem>
              )}
              <DropdownMenuItem
                className='text-destructive'
                onClick={() => setDeleteTarget(row.id ?? null)}
              >
                <Trash2 className='mr-2 h-4 w-4' /> Delete
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      ),
    },
  ]

  return (
    <Page>
      <PageHeader
        title='MCP Servers'
        subtitle='The servers whose tools agents in this workspace can use.'
        actions={
          <Button size='sm' asChild>
            <Link to='/mcp-servers/create'>
              <Server className='size-4' /> Add Server
            </Link>
          </Button>
        }
      />
      <PageScroll>
        <DataTable
          columns={columns}
          data={servers}
          isLoading={isLoading}
          emptyMessage='No MCP servers configured'
          emptyDescription='Add a server to expose tools and resources that agents can call.'
          emptyAction={
            <Button onClick={() => navigate({ to: '/mcp-servers/create' })}>
              <Server className='mr-2 h-4 w-4' />
              Add Server
            </Button>
          }
        />

        <ServerTools
          nameOf={(id) => servers.find((server) => server.id === id)?.name ?? id}
        />
      </PageScroll>

      <DeleteDialog
        open={!!deleteTarget}
        onOpenChange={(open) => !open && setDeleteTarget(null)}
        title='Delete MCP Server'
        description='Are you sure you want to delete this MCP server? This action cannot be undone.'
        loading={deleteMutation.isPending}
        onConfirm={() => {
          if (deleteTarget) {
            deleteMutation.mutate(deleteTarget, {
              onSuccess: () => {
                toast.success('MCP server deleted')
                setDeleteTarget(null)
              },
              onError: (err) => toast.error(err.message),
            })
          }
        }}
      />
    </Page>
  )
}

const OAUTH_STATES: Record<
  MCPOAuthConnectionState,
  { status: RunStatus; label: string; action?: string }
> = {
  MCPO_AUTH_CONNECTION_STATE_UNSPECIFIED: { status: 'never', label: 'OAuth' },
  MCPO_AUTH_CONNECTION_STATE_DISCONNECTED: {
    status: 'waiting',
    label: 'Not signed in',
    action: 'Connect',
  },
  MCPO_AUTH_CONNECTION_STATE_CONNECTED: {
    status: 'success',
    label: 'Signed in',
  },
  MCPO_AUTH_CONNECTION_STATE_REAUTHORIZATION_REQUIRED: {
    status: 'waiting',
    label: 'Sign in again',
    action: 'Reconnect',
  },
  MCPO_AUTH_CONNECTION_STATE_ERROR: {
    status: 'failed',
    label: 'Error',
    action: 'Reconnect',
  },
}

// AuthCell says how agents sign in to the server. One that needs a person for
// that has the way there next to it.
function AuthCell({
  server,
  connecting,
  onConnect,
}: {
  server: MCPServer
  connecting: boolean
  onConnect: () => void
}) {
  const type = authType(server)
  const isOAuth = type === 'MCP_SERVER_AUTH_TYPE_OAUTH2'
  const { data, isLoading } = useMCPServerOAuthStatus(server.id ?? '', isOAuth)
  if (!isOAuth) {
    return (
      <span className='text-muted-foreground'>
        {type === 'MCP_SERVER_AUTH_TYPE_STATIC_HEADERS' ? 'Headers' : 'None'}
      </span>
    )
  }
  if (isLoading || !data?.status) return <StatusPending />
  const { action, ...state } =
    OAUTH_STATES[data.status.state ?? 'MCPO_AUTH_CONNECTION_STATE_UNSPECIFIED']
  return (
    <div className='flex flex-wrap items-center gap-x-3 gap-y-1.5'>
      <StatusBadge {...state} title={data.status.detail || undefined} />
      {action && (
        <Button
          size='sm'
          variant='secondary'
          disabled={connecting}
          aria-label={`${action} ${server.name}`}
          onClick={onConnect}
        >
          {action}
        </Button>
      )}
    </div>
  )
}

function authType(server: MCPServer): MCPServerAuthType {
  if (server.auth?.type && server.auth.type !== 'MCP_SERVER_AUTH_TYPE_UNSPECIFIED') {
    return server.auth.type
  }
  return server.headers && Object.keys(server.headers).length > 0
    ? 'MCP_SERVER_AUTH_TYPE_STATIC_HEADERS'
    : 'MCP_SERVER_AUTH_TYPE_NONE'
}
