import { createFileRoute } from '@tanstack/react-router'
import { BarkDestinationList } from '@/features/bark-destinations/list'

export const Route = createFileRoute('/_authenticated/bark-destinations/')({
  component: BarkDestinationList,
})
