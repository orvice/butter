import { useNavigate } from '@tanstack/react-router'
import type { ModelGroup } from '@/types/api'
import { toast } from 'sonner'
import { connectErrorMessage, useCreateModelGroup } from '@/api/model-groups'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { ModelGroupForm } from './form'

export function ModelGroupCreate() {
  const navigate = useNavigate()
  const createMutation = useCreateModelGroup()

  function onSubmit(group: ModelGroup) {
    createMutation.mutate(group, {
      onSuccess: () => {
        toast.success('Model group created')
        navigate({ to: '/model-groups' })
      },
      onError: (err) => toast.error(connectErrorMessage(err)),
    })
  }

  return (
    <Page>
      <PageHeader
        className='max-w-3xl'
        title='Create Model Group'
        subtitle='Define an ordered rotation across provider models in this workspace.'
      />
      <PageScroll className='max-w-3xl'>
        <ModelGroupForm
          mode='create'
          submitLabel='Create'
          loading={createMutation.isPending}
          onCancel={() => navigate({ to: '/model-groups' })}
          onSubmit={onSubmit}
        />
      </PageScroll>
    </Page>
  )
}
