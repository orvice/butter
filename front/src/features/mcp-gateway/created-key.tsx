import type { MCPGatewayKey } from '@/gen/agents/v1/mcp_gateway_pb'
import { useWorkspace } from '@/hooks/use-workspace'
import { Button } from '@/components/ui/button'
import {
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { claudeCodeCommands, cursorConfig } from './client-config'
import { CopyBlock } from './copy-block'

interface CreatedKeyProps {
  created: MCPGatewayKey
  secret: string
  onDone: () => void
}

/** The content of the dialog that shows the secret of a new key, once. */
export function CreatedKey({ created, secret, onDone }: CreatedKeyProps) {
  const { selectedWorkspaceId } = useWorkspace()
  const config = {
    // Another tab can have switched the workspace meanwhile.
    workspaceId: created.workspaceId || selectedWorkspaceId,
    serverIds: created.grants.map((grant) => grant.serverId),
    secret,
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle className='wrap-anywhere'>
          Key created: {created.name}
        </DialogTitle>
        <DialogDescription>
          Copy the key now. It is only shown once.
        </DialogDescription>
      </DialogHeader>
      <div className='-mx-6 min-h-0 space-y-5 overflow-y-auto px-6 py-1'>
        <CopyBlock label='Key' value={secret} />
        {config.serverIds.length > 0 ? (
          <>
            <div className='space-y-2'>
              <CopyBlock
                label='Claude Code'
                value={claudeCodeCommands(config)}
              />
              <p className='text-xs text-muted-foreground'>
                Run this in a terminal, in the project that is to use the
                servers. To use them in every project, add{' '}
                <code className='font-mono whitespace-nowrap'>
                  --scope user
                </code>{' '}
                to each command.
              </p>
              <p className='text-xs text-muted-foreground'>
                Claude Code does not replace a server that it already has, for
                example with an earlier key. Remove that one first:{' '}
                <code className='font-mono whitespace-nowrap'>
                  claude mcp remove &lt;name&gt;
                </code>
                .
              </p>
            </div>
            <div className='space-y-2'>
              <CopyBlock label='Cursor' value={cursorConfig(config)} />
              <p className='text-xs text-muted-foreground'>
                Put this in{' '}
                <code className='font-mono'>~/.cursor/mcp.json</code>. If the
                file already names servers, add these to its{' '}
                <code className='font-mono'>mcpServers</code>.
              </p>
            </div>
            <p className='text-sm text-muted-foreground'>
              Other clients can send the key in either header:{' '}
              <code className='font-mono text-xs whitespace-nowrap'>
                Authorization: Bearer &lt;key&gt;
              </code>{' '}
              or{' '}
              <code className='font-mono text-xs whitespace-nowrap'>
                X-MCP-Key: &lt;key&gt;
              </code>
              .
            </p>
          </>
        ) : (
          <p className='text-sm text-muted-foreground'>
            This key cannot use anything yet. Keep it, and choose its tools with
            “Edit access” in the list of keys.
          </p>
        )}
      </div>
      <DialogFooter>
        <Button type='button' onClick={onDone}>
          Done
        </Button>
      </DialogFooter>
    </>
  )
}
