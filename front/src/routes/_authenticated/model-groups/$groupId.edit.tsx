import { createFileRoute } from '@tanstack/react-router'
import { ModelGroupEdit } from '@/features/model-groups/edit'

export const Route = createFileRoute(
  '/_authenticated/model-groups/$groupId/edit'
)({
  component: ModelGroupEdit,
})
