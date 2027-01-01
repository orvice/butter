import { createFileRoute } from '@tanstack/react-router'
import { WorkStationConnectionsPage } from '@/features/work-station/connections'

export const Route = createFileRoute(
  '/_authenticated/work-station/connections/'
)({ component: WorkStationConnectionsPage })
