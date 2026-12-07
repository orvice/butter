import { createFileRoute } from '@tanstack/react-router'
import { AutomationDetailPage } from '@/features/automations/detail'

type AutomationDetailSearch = {
  // A run to show: the one Run now just started, or one linked from elsewhere.
  run?: string
}

export const Route = createFileRoute('/_authenticated/automations/$name/')({
  validateSearch: (search: Record<string, unknown>): AutomationDetailSearch => ({
    run: typeof search.run === 'string' && search.run ? search.run : undefined,
  }),
  component: AutomationDetailPage,
})
