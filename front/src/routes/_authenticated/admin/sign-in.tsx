import { createFileRoute } from '@tanstack/react-router'
import { AdminSignInPage } from '@/features/admin/sign-in-settings'

export const Route = createFileRoute('/_authenticated/admin/sign-in')({
  component: AdminSignInPage,
})
