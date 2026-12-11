import { createFileRoute } from '@tanstack/react-router'
import { ModelGroupList } from '@/features/model-groups/list'

export const Route = createFileRoute('/_authenticated/model-groups/')({
  component: ModelGroupList,
})
