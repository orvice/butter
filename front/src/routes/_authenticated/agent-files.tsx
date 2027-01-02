import { z } from 'zod'
import { createFileRoute } from '@tanstack/react-router'
import { AgentFilesPage } from '@/features/agent-files/list'

export const Route = createFileRoute('/_authenticated/agent-files')({
  // The ID of the file space to open.
  validateSearch: z.object({ space: z.string().optional() }),
  component: AgentFilesPage,
})
