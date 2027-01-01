import { linkOptions } from '@tanstack/react-router'
import { BASE_URL } from '@/api/transport'
import type { LogSearch } from './log-search'

/** The address at which MCP clients reach a server through Butter. */
export function gatewayURL(workspaceId: string, serverId: string): string {
  const origin = BASE_URL.replace(/\/+$/, '') || window.location.origin
  return `${origin}/api/workspaces/${encodeURIComponent(workspaceId)}/mcp-gateway/${encodeURIComponent(serverId)}`
}

/** What a Link needs to open the gateway log with these filters set. */
export function gatewayLogLink(filters: LogSearch) {
  return linkOptions({ to: '/mcp-gateway-log', search: filters })
}
