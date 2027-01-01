import { createFileRoute } from '@tanstack/react-router'
import { WorkStationConnectionPage } from '@/features/work-station/connection'

export const Route = createFileRoute(
  '/_authenticated/work-station/connections/$id'
)({ component: WorkStationConnectionPage })
