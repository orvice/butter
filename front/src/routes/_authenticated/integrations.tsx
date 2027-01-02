import { createFileRoute, redirect } from '@tanstack/react-router'

// It showed the MCP servers and the remote agents once more. Both have a page
// of their own, and the first is what it was opened for.
export const Route = createFileRoute('/_authenticated/integrations')({
  beforeLoad: () => {
    throw redirect({ to: '/mcp-servers', replace: true })
  },
})
