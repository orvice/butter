import { createFileRoute } from '@tanstack/react-router'
import { BarkDestinationCreate } from '@/features/bark-destinations/create'

export const Route = createFileRoute(
  '/_authenticated/bark-destinations/create'
)({
  component: BarkDestinationCreate,
})
