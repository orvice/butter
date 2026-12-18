import { useState } from 'react'
import { useNavigate, useParams } from '@tanstack/react-router'
import { BarkCredentialState } from '@/gen/agents/v1/bark_pb'
import { timestampDate } from '@bufbuild/protobuf/wkt'
import { BellRing, KeyRound } from 'lucide-react'
import { toast } from 'sonner'
import {
  useBarkDestination,
  useRotateBarkDestinationCredential,
  useSendBarkTestMessage,
  useUpdateBarkDestination,
} from '@/api/bark-destinations'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { BarkDestinationForm, type BarkDestinationFormValues } from './form'
import { formValuesToInput } from './values'

export function BarkDestinationEdit() {
  const { id } = useParams({ from: '/_authenticated/bark-destinations/$id' })
  const navigate = useNavigate()
  const { data: destination, isLoading } = useBarkDestination(id)
  const updateMutation = useUpdateBarkDestination()
  const rotate = useRotateBarkDestinationCredential()
  const testPush = useSendBarkTestMessage()
  const [deviceKey, setDeviceKey] = useState('')

  function onSubmit(values: BarkDestinationFormValues) {
    updateMutation.mutate(
      { ...formValuesToInput(values), id },
      {
        onSuccess: () => {
          toast.success('Bark Destination updated')
          navigate({ to: '/bark-destinations' })
        },
        onError: (err) => toast.error(err.message),
      }
    )
  }

  function onRotate() {
    rotate.mutate(
      { id, deviceKey: deviceKey.trim() },
      {
        onSuccess: () => {
          toast.success('Device key updated')
          setDeviceKey('')
        },
        onError: (err) => toast.error(err.message),
      }
    )
  }

  function onTest() {
    testPush.mutate(
      { id },
      {
        onSuccess: () => toast.success('Test push sent'),
        onError: (err) => toast.error(err.message),
      }
    )
  }

  if (isLoading) {
    return (
      <div className='p-6'>
        <Skeleton className='h-96 w-full' />
      </div>
    )
  }

  const keySet = destination?.credentialState === BarkCredentialState.SET

  return (
    <Page>
      <PageHeader
        className='max-w-3xl'
        title='Edit Bark Destination'
        subtitle={destination?.name || destination?.key || id}
      />
      <PageScroll className='max-w-3xl'>
        <div className='space-y-6'>
          <BarkDestinationForm
            mode='edit'
            submitLabel='Save'
            loading={updateMutation.isPending}
            initialValue={destination}
            onCancel={() => navigate({ to: '/bark-destinations' })}
            onSubmit={onSubmit}
          />

          <Card>
            <CardHeader className='pb-2'>
              <CardTitle className='flex items-center gap-2 text-base'>
                <KeyRound className='h-4 w-4' />
                Rotate device key
              </CardTitle>
            </CardHeader>
            <CardContent className='space-y-3'>
              <p className='text-sm text-muted-foreground'>
                The device key is write-only: it is encrypted at rest and never
                displayed again.{' '}
                {keySet
                  ? `A device key is currently set${
                      destination?.credentialUpdatedAt
                        ? ` (updated ${timestampDate(destination.credentialUpdatedAt).toLocaleString()})`
                        : ''
                    }.`
                  : 'No device key is currently set.'}
              </p>
              <Input
                type='password'
                autoComplete='new-password'
                aria-label='New device key'
                value={deviceKey}
                onChange={(e) => setDeviceKey(e.target.value)}
              />
              <div className='flex justify-end'>
                <Button
                  variant='outline'
                  onClick={onRotate}
                  disabled={!deviceKey.trim() || rotate.isPending}
                >
                  Rotate
                </Button>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader className='pb-2'>
              <CardTitle className='flex items-center gap-2 text-base'>
                <BellRing className='h-4 w-4' />
                Test push
              </CardTitle>
            </CardHeader>
            <CardContent className='flex items-center justify-between gap-3'>
              <p className='text-sm text-muted-foreground'>
                Send a test notification to this device using the saved
                settings.
              </p>
              <Button
                variant='outline'
                onClick={onTest}
                disabled={testPush.isPending || !keySet}
              >
                {testPush.isPending ? 'Sending...' : 'Send test push'}
              </Button>
            </CardContent>
          </Card>
        </div>
      </PageScroll>
    </Page>
  )
}
