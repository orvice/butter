import { createFileRoute, redirect } from '@tanstack/react-router'

// Every preference is on one page, at /settings.
export const Route = createFileRoute('/_authenticated/settings/appearance')({
  beforeLoad: () => {
    throw redirect({ to: '/settings', replace: true })
  },
})
