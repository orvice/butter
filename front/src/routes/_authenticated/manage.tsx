import { createFileRoute, redirect } from '@tanstack/react-router'
import { ManagePage } from '@/features/manage'

// Manage had tabs, which older links name. One of them is a page now.
export const Route = createFileRoute('/_authenticated/manage')({
  validateSearch: (search: Record<string, unknown>): { tab?: string } =>
    typeof search.tab === 'string' ? { tab: search.tab } : {},
  beforeLoad: ({ search }) => {
    if (search.tab === 'preferences') {
      throw redirect({ to: '/settings', replace: true })
    }
  },
  component: ManagePage,
})
