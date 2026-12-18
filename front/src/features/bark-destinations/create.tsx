import { useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { useCreateBarkDestination } from '@/api/bark-destinations'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { BarkDestinationForm, type BarkDestinationFormValues } from './form'
import { formValuesToInput } from './values'

export function BarkDestinationCreate() {
  const navigate = useNavigate()
  const createMutation = useCreateBarkDestination()

  function onSubmit(values: BarkDestinationFormValues) {
    createMutation.mutate(
      {
        ...formValuesToInput(values),
        deviceKey: values.deviceKey?.trim() ?? '',
      },
      {
        onSuccess: () => {
          toast.success('Bark Destination created')
          navigate({ to: '/bark-destinations' })
        },
        onError: (err) => toast.error(err.message),
      }
    )
  }

  return (
    <Page>
      <PageHeader
        className='max-w-3xl'
        title='Create Bark Destination'
        subtitle='A Bark device Notify Groups can bind to. The device key is stored encrypted and never shown again.'
      />
      <PageScroll className='max-w-3xl'>
        <BarkDestinationForm
          mode='create'
          submitLabel='Create'
          loading={createMutation.isPending}
          onCancel={() => navigate({ to: '/bark-destinations' })}
          onSubmit={onSubmit}
        />
      </PageScroll>
    </Page>
  )
}
