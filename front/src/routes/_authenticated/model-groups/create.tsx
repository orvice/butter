import { createFileRoute } from '@tanstack/react-router'
import { ModelGroupCreate } from '@/features/model-groups/create'

export const Route = createFileRoute('/_authenticated/model-groups/create')({
  component: ModelGroupCreate,
})
