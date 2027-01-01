import type { MCPGatewayKey } from '@/gen/agents/v1/mcp_gateway_pb'
import type { MCPServer } from '@/types/api'
import { timestampMs } from '@bufbuild/protobuf/wkt'
import type { ServerGrant } from '@/api/mcp-gateway'

/** Why the gateway cannot serve an MCP server, or '' if it can. */
export function unservableReason(
  server: Pick<MCPServer, 'id' | 'transport'>
): string {
  if (server.transport !== 'MCP_SERVER_TRANSPORT_STREAMABLE_HTTP') {
    return 'The gateway only serves servers that use the HTTP transport.'
  }
  if (!server.id || server.id.includes('/')) {
    return 'Its ID is empty or contains a slash, so it has no gateway address.'
  }
  return ''
}

/** Leaves out the servers of which nothing is chosen. */
export function effectiveGrants(grants: readonly ServerGrant[]): ServerGrant[] {
  return grants
    .filter((grant) => grant.allTools || grant.tools.length > 0)
    .map(({ serverId, allTools, tools }) => ({
      serverId,
      allTools,
      tools: allTools ? [] : tools,
    }))
}

/** Adds the tools that were typed as names separated by commas. */
export function addTyped(tools: readonly string[], typed: string): string[] {
  const names = typed.split(',').map((name) => name.trim())
  return [...new Set([...tools, ...names.filter(Boolean)])]
}

export type KeyStatus = 'active' | 'expired' | 'revoked'

export function keyStatus(key: MCPGatewayKey, now = Date.now()): KeyStatus {
  if (key.revoked) return 'revoked'
  return key.expiresAt && timestampMs(key.expiresAt) <= now
    ? 'expired'
    : 'active'
}
