import { createFileRoute } from '@tanstack/react-router'
import { WorkStationConnectionCreatePage } from '@/features/work-station/connection-create'

export const Route = createFileRoute(
  '/_authenticated/work-station/connections/create'
)({ component: WorkStationConnectionCreatePage })
