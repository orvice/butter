import { useRef, useState } from 'react'
import { Link } from '@tanstack/react-router'
import type { MCPGatewayKey } from '@/gen/agents/v1/mcp_gateway_pb'
import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt'
import { Ban, KeyRound, MoreHorizontal, Pencil, ScrollText } from 'lucide-react'
import { toast } from 'sonner'
import { useMCPGatewayKeys, useRevokeMCPGatewayKey } from '@/api/mcp-gateway'
import { useMCPServers } from '@/api/mcp-servers'
import { useWorkspaceMembers } from '@/api/workspaces'
import { useWorkspace } from '@/hooks/use-workspace'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { DataTable, type Column } from '@/components/data-table'
import { LoadError } from '@/components/load-error'
import { effectiveGrants, keyStatus, type KeyStatus } from './grants'
import { CreateKeyDialog, EditKeyDialog } from './key-dialogs'
import { gatewayLogLink, gatewayURL } from './links'

const STATUS: Record<KeyStatus, { label: string; className: string }> = {
  active: {
    label: 'Active',
    className: 'bg-success-muted text-success-foreground',
  },
  expired: {
    label: 'Expired',
    className: 'bg-warning-muted text-warning-foreground',
  },
  revoked: {
    label: 'Revoked',
    className: 'bg-danger-muted text-danger-foreground',
  },
}

type OpenDialog =
  { kind: 'create' } | { kind: 'edit' | 'revoke'; key: MCPGatewayKey }

/** The keys with which MCP clients reach the workspace's servers. */
export function GatewayKeysPage() {
  const { selectedWorkspaceId } = useWorkspace()
  const { canManage } = useCanManageWorkspace()
  const {
    data: keys,
    isLoading,
    error,
    refetch,
  } = useMCPGatewayKeys(selectedWorkspaceId)
  const { data: servers } = useMCPServers()
  const { data: members } = useWorkspaceMembers(selectedWorkspaceId)
  const [dialog, setDialog] = useState<OpenDialog>()
  const returnFocusTo = useRef<HTMLElement | null>(null)

  const serverName = (id: string) =>
    servers?.mcp_servers.find((server) => server.id === id)?.name || id
  function creatorName(id: string) {
    if (!id) return 'Root token'
    const member = members?.members?.find((m) => m.userId === id)
    return member?.displayName || member?.username || id
  }

  function open(next: OpenDialog, trigger: HTMLElement | null) {
    returnFocusTo.current = trigger
    setDialog(next)
  }
  const dialogProps = {
    onClose: () => setDialog(undefined),
    onCloseAutoFocus: (event: Event) => {
      event.preventDefault()
      returnFocusTo.current?.focus()
    },
  }

  const columns: Column<MCPGatewayKey>[] = [
    {
      header: 'Name',
      cell: (key) => (
        <span className='font-medium wrap-anywhere whitespace-normal'>
          {key.name}
        </span>
      ),
    },
    {
      header: 'Prefix',
      cell: (key) => <span className='font-mono text-xs'>{key.prefix}…</span>,
    },
    {
      header: 'May use',
      cell: (key) => <KeyAccess gatewayKey={key} serverName={serverName} />,
    },
    {
      header: 'Created by',
      cell: (key) => (
        <span className='text-xs wrap-anywhere whitespace-normal text-muted-foreground'>
          {creatorName(key.createdBy)}
        </span>
      ),
    },
    {
      header: 'Expires',
      cell: (key) => <KeyTime time={key.expiresAt} />,
    },
    {
      header: 'Last used',
      cell: (key) => <KeyTime time={key.lastUsedAt} />,
    },
    {
      header: 'Status',
      cell: (key) => {
        const { label, className } = STATUS[keyStatus(key)]
        return <Badge className={className}>{label}</Badge>
      },
    },
  ]
  if (canManage) {
    columns.push({
      header: 'Actions',
      cell: (key) => (
        <KeyActions
          gatewayKey={key}
          onOpen={(kind, trigger) => open({ kind, key }, trigger)}
        />
      ),
    })
  }

  return (
    <Page>
      <PageHeader
        title='MCP Gateway keys'
        subtitle='With a key of its own, an MCP client reaches this workspace’s MCP servers through Butter and never sees their credentials.'
        actions={
          canManage ? (
            <Button
              size='sm'
              onClick={(event) => open({ kind: 'create' }, event.currentTarget)}
            >
              <KeyRound /> Create key
            </Button>
          ) : undefined
        }
      />
      <PageScroll>
        {error && (
          <LoadError
            title='The keys could not be loaded'
            error={error}
            onRetry={() => void refetch()}
          />
        )}
        {(keys || !error) && (
          <DataTable
            columns={columns}
            data={keys}
            isLoading={isLoading}
            emptyMessage='No gateway keys yet'
            emptyDescription={
              canManage
                ? 'Create one for each client, so that you can revoke it on its own.'
                : 'Owners and admins of the workspace can create them.'
            }
          />
        )}
        <p className='mt-4 text-xs wrap-anywhere text-muted-foreground'>
          The address of a server is{' '}
          <code className='font-mono text-foreground'>
            {gatewayURL(selectedWorkspaceId, '')}&lt;server ID&gt;
          </code>
          . Send the key as{' '}
          <code className='font-mono whitespace-nowrap'>
            Authorization: Bearer &lt;key&gt;
          </code>{' '}
          or{' '}
          <code className='font-mono whitespace-nowrap'>
            X-MCP-Key: &lt;key&gt;
          </code>
          .
        </p>
      </PageScroll>

      {dialog?.kind === 'create' && <CreateKeyDialog {...dialogProps} />}
      {dialog?.kind === 'edit' && (
        <EditKeyDialog gatewayKey={dialog.key} {...dialogProps} />
      )}
      {dialog?.kind === 'revoke' && (
        <RevokeKeyDialog gatewayKey={dialog.key} {...dialogProps} />
      )}
    </Page>
  )
}

function KeyTime({ time }: { time: Timestamp | undefined }) {
  return (
    <span className='text-xs text-muted-foreground'>
      {time ? timestampDate(time).toLocaleString() : 'Never'}
    </span>
  )
}

interface KeyAccessProps {
  gatewayKey: MCPGatewayKey
  serverName: (id: string) => string
}

function KeyAccess({ gatewayKey, serverName }: KeyAccessProps) {
  const grants = effectiveGrants(gatewayKey.grants)
  if (grants.length === 0) {
    return <span className='text-xs text-muted-foreground'>Nothing yet</span>
  }
  return (
    <ul
      role='list'
      className='space-y-1 text-xs wrap-anywhere whitespace-normal lg:max-w-64'
    >
      {grants.map((grant) => (
        <li key={grant.serverId}>
          {grant.allTools ? (
            `${serverName(grant.serverId)}: all tools`
          ) : (
            <details>
              <summary className='cursor-pointer'>
                {serverName(grant.serverId)}:{' '}
                {grant.tools.length === 1
                  ? '1 tool'
                  : `${grant.tools.length} tools`}
              </summary>
              <span className='font-mono text-muted-foreground'>
                {grant.tools.join(', ')}
              </span>
            </details>
          )}
        </li>
      ))}
    </ul>
  )
}

interface KeyActionsProps {
  gatewayKey: MCPGatewayKey
  onOpen: (kind: 'edit' | 'revoke', trigger: HTMLElement | null) => void
}

function KeyActions({ gatewayKey, onOpen }: KeyActionsProps) {
  const trigger = useRef<HTMLButtonElement>(null)
  const status = keyStatus(gatewayKey)
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button
          ref={trigger}
          variant='ghost'
          size='icon'
          aria-label={`Actions for ${gatewayKey.name}`}
        >
          <MoreHorizontal />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align='end'>
        <DropdownMenuItem asChild>
          <Link {...gatewayLogLink({ key: gatewayKey.id })}>
            <ScrollText /> View log
          </Link>
        </DropdownMenuItem>
        {status === 'active' && (
          <DropdownMenuItem onSelect={() => onOpen('edit', trigger.current)}>
            <Pencil /> Edit access
          </DropdownMenuItem>
        )}
        {status !== 'revoked' && (
          <DropdownMenuItem
            variant='destructive'
            onSelect={() => onOpen('revoke', trigger.current)}
          >
            <Ban /> Revoke
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

interface RevokeKeyDialogProps {
  gatewayKey: MCPGatewayKey
  onClose: () => void
  onCloseAutoFocus: (event: Event) => void
}

function RevokeKeyDialog({
  gatewayKey,
  onClose,
  onCloseAutoFocus,
}: RevokeKeyDialogProps) {
  const revoke = useRevokeMCPGatewayKey()
  return (
    <ConfirmDialog
      open
      onOpenChange={(open) => !open && !revoke.isPending && onClose()}
      onCloseAutoFocus={onCloseAutoFocus}
      className='wrap-anywhere'
      title={`Revoke ${gatewayKey.name}?`}
      desc='Clients that use this key lose access at once. This cannot be undone.'
      confirmText={revoke.isPending ? 'Revoking…' : 'Revoke key'}
      destructive
      isLoading={revoke.isPending}
      handleConfirm={() =>
        revoke.mutate(gatewayKey.id, {
          onSuccess: () => {
            toast.success('Key revoked')
            onClose()
          },
        })
      }
    />
  )
}
