import { createFileRoute } from '@tanstack/react-router'
import { GatewayKeysPage } from '@/features/mcp-gateway/keys'

export const Route = createFileRoute('/_authenticated/mcp-gateway-keys')({
  component: GatewayKeysPage,
})
