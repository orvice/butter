import { createFileRoute, redirect } from '@tanstack/react-router'

// Every preference is on one page, at /settings.
export const Route = createFileRoute('/_authenticated/settings/display')({
  beforeLoad: () => {
    throw redirect({ to: '/settings', replace: true })
  },
})
