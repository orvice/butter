import { useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import type { MCPServer } from '@/types/api'
import { ChevronRight } from 'lucide-react'
import type { ServerGrant } from '@/api/mcp-gateway'
import { useMCPServers } from '@/api/mcp-servers'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Skeleton } from '@/components/ui/skeleton'
import { LoadError } from '@/components/load-error'
import { addTyped, unservableReason } from './grants'
import { ServerTools } from './server-tools'

interface GrantsEditorProps {
  grants: ServerGrant[]
  onChange: (grants: ServerGrant[]) => void
}

/** Chooses what a key may use, one server at a time. */
export function GrantsEditor({ grants, onChange }: GrantsEditorProps) {
  const { data, isLoading, error, refetch } = useMCPServers()
  const [openId, setOpenId] = useState<string>()
  // The names typed for the open server that are not among its tools yet.
  const [typed, setTyped] = useState('')
  const servers = data?.mcp_servers ?? []
  const gone = data
    ? grants.filter((g) => !servers.some((server) => server.id === g.serverId))
    : []

  function put(grant: ServerGrant) {
    onChange(
      grants.some((g) => g.serverId === grant.serverId)
        ? grants.map((g) => (g.serverId === grant.serverId ? grant : g))
        : [...grants, grant]
    )
  }
  const remove = (serverId: string) =>
    onChange(grants.filter((grant) => grant.serverId !== serverId))
  const grantOf = (serverId: string) =>
    grants.find((grant) => grant.serverId === serverId)

  function open(serverId: string | undefined) {
    // The field goes with its server, but what was typed there must not.
    if (openId && typed) {
      const grant = grantOf(openId) ?? noTools(openId)
      put({ ...grant, tools: addTyped(grant.tools, typed) })
    }
    setTyped('')
    setOpenId(serverId)
  }

  return (
    <section aria-labelledby='gateway-key-access' className='space-y-2'>
      <div>
        <h3 id='gateway-key-access' className='text-sm font-medium'>
          What the key may use
        </h3>
        <p className='text-xs text-muted-foreground'>
          Open a server to choose its tools. The server’s own tool filter still
          applies.
        </p>
      </div>
      {isLoading && <Skeleton className='h-24' />}
      {error && (
        <LoadError
          title='The MCP servers could not be loaded'
          error={error}
          onRetry={() => void refetch()}
        />
      )}
      {data && servers.length === 0 && (
        <p className='text-sm text-muted-foreground'>
          This workspace has no MCP servers yet.{' '}
          <Link to='/mcp-servers/create' className='underline'>
            Add one
          </Link>{' '}
          first.
        </p>
      )}
      <ul role='list' className='space-y-2'>
        {servers.map((server) => {
          const id = server.id ?? ''
          return (
            <ServerRow
              key={id}
              server={server}
              reason={unservableReason(server)}
              grant={grantOf(id)}
              open={openId === id}
              onOpenChange={(isOpen) => open(isOpen ? id : undefined)}
              onRemove={() => remove(id)}
            >
              <ServerTools
                server={server}
                grant={grantOf(id) ?? noTools(id)}
                onChange={put}
                typed={typed}
                onTypedChange={setTyped}
              />
            </ServerRow>
          )
        })}
        {gone.map((grant) => (
          <ServerRow
            key={grant.serverId}
            server={{ id: grant.serverId, name: grant.serverId }}
            reason='This server no longer exists.'
            grant={grant}
            open={false}
            onRemove={() => remove(grant.serverId)}
          />
        ))}
      </ul>
    </section>
  )
}

const noTools = (serverId: string): ServerGrant => ({
  serverId,
  allTools: false,
  tools: [],
})

function accessSummary(grant: ServerGrant | undefined): string {
  if (grant?.allTools) return 'All tools'
  const count = grant?.tools.length ?? 0
  if (count === 0) return 'No access'
  return count === 1 ? '1 tool' : `${count} tools`
}

interface ServerRowProps {
  server: MCPServer
  /** Why the server cannot be chosen, or '' if it can. */
  reason: string
  grant: ServerGrant | undefined
  open: boolean
  onOpenChange?: (open: boolean) => void
  onRemove: () => void
  /** What the row opens to. */
  children?: ReactNode
}

function ServerRow({
  server,
  reason,
  grant,
  open,
  onOpenChange,
  onRemove,
  children,
}: ServerRowProps) {
  const id = server.id ?? ''
  return (
    <li className='rounded-md border'>
      <Collapsible open={open && !reason} onOpenChange={onOpenChange}>
        <CollapsibleTrigger
          type='button'
          disabled={!!reason}
          className='flex w-full items-center gap-3 rounded-md p-3 text-start outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 disabled:opacity-60'
        >
          <ChevronRight
            aria-hidden
            className={cn(
              'size-4 shrink-0 text-muted-foreground transition-transform',
              open && 'rotate-90'
            )}
          />
          <span className='min-w-0 flex-1 wrap-anywhere'>
            <span className='block text-sm font-medium'>{server.name}</span>
            {id !== server.name && (
              <span className='block font-mono text-xs text-muted-foreground'>
                {id}
              </span>
            )}
          </span>
          <span className='shrink-0 text-xs text-muted-foreground'>
            {reason && !grant ? 'Not available' : accessSummary(grant)}
          </span>
        </CollapsibleTrigger>
        {reason && (
          <div className='space-y-2 px-3 ps-10 pb-3 text-xs text-muted-foreground'>
            <p>{reason}</p>
            {grant && (
              <Button
                type='button'
                variant='outline'
                size='sm'
                aria-label={`Remove access to ${server.name}`}
                onClick={onRemove}
              >
                Remove access
              </Button>
            )}
          </div>
        )}
        <CollapsibleContent className='border-t p-3'>
          {children}
        </CollapsibleContent>
      </Collapsible>
    </li>
  )
}
