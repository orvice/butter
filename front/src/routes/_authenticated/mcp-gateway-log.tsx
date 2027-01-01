import { createFileRoute } from '@tanstack/react-router'
import { GatewayLogPage } from '@/features/mcp-gateway/log'
import { parseLogSearch } from '@/features/mcp-gateway/log-search'

export const Route = createFileRoute('/_authenticated/mcp-gateway-log')({
  validateSearch: parseLogSearch,
  component: GatewayLogPage,
})
