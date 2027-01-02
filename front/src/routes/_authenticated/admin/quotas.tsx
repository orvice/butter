import { createFileRoute } from '@tanstack/react-router'
import { AdminQuotasPage } from '@/features/quotas/admin'

export const Route = createFileRoute('/_authenticated/admin/quotas')({
  component: AdminQuotasPage,
})
