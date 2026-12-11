import { useNavigate, useParams } from '@tanstack/react-router'
import type { ModelGroup } from '@/types/api'
import { toast } from 'sonner'
import {
  connectErrorMessage,
  useModelGroup,
  useUpdateModelGroup,
} from '@/api/model-groups'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { ModelGroupForm } from './form'

export function ModelGroupEdit() {
  const { groupId } = useParams({
    from: '/_authenticated/model-groups/$groupId/edit',
  })
  const navigate = useNavigate()
  const { data, isLoading } = useModelGroup(groupId ?? '')
  const updateMutation = useUpdateModelGroup()

  function onSubmit(group: ModelGroup) {
    updateMutation.mutate(group, {
      onSuccess: () => {
        toast.success('Model group updated')
        navigate({ to: '/model-groups' })
      },
      onError: (err) => toast.error(connectErrorMessage(err)),
    })
  }

  if (isLoading) {
    return (
      <div className='p-6'>
        <Skeleton className='h-96 w-full' />
      </div>
    )
  }

  return (
    <Page>
      <PageHeader
        className='max-w-3xl'
        title='Edit Model Group'
        subtitle={data?.model_group.name ?? groupId}
      />
      <PageScroll className='max-w-3xl'>
        <ModelGroupForm
          mode='edit'
          initialValue={data?.model_group}
          submitLabel='Save'
          loading={updateMutation.isPending}
          onCancel={() => navigate({ to: '/model-groups' })}
          onSubmit={onSubmit}
        />
      </PageScroll>
    </Page>
  )
}
