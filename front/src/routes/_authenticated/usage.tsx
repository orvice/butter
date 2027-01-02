import { createFileRoute } from '@tanstack/react-router'
import { UsagePage } from '@/features/quotas/usage'

export const Route = createFileRoute('/_authenticated/usage')({
  component: UsagePage,
})
