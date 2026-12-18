import { createFileRoute } from '@tanstack/react-router'
import { BarkDestinationEdit } from '@/features/bark-destinations/edit'

export const Route = createFileRoute('/_authenticated/bark-destinations/$id')({
  component: BarkDestinationEdit,
})
