import { Navigate } from '@tanstack/react-router'
import { useDeploymentAddresses } from '@/api/deployment-settings'
import { useAuth } from '@/hooks/use-auth'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { LoadError } from '@/components/load-error'
import {
  AddressesInUseCard,
  DeploymentAddressesCard,
} from './deployment-addresses'
import { LinearPublicBaseUrlCard } from './linear-settings'
import { PlaneSettingsCard } from './plane-settings'
import { TelegramWebhookBaseUrlCard } from './telegram-settings'

/**
 * Where this deployment is reached from outside. One address is for everything;
 * Telegram, Linear and Plane can have another, which lives in the settings of
 * their own services (ADR-0025).
 */
export function AdminPublicEndpointsPage() {
  const { isAdmin, isLoading: isAuthLoading } = useAuth()
  const addresses = useDeploymentAddresses(isAdmin)

  if (!isAuthLoading && !isAdmin) return <Navigate to='/403' />

  return (
    <Page>
      <PageHeader
        title='Public endpoints'
        subtitle='Where other services reach this deployment, for every workspace. A change applies without a restart.'
      />
      <PageScroll>
        <div className='grid max-w-2xl gap-4'>
          {addresses.data ? (
            <>
              <DeploymentAddressesCard {...addresses.data} />
              <AddressesInUseCard {...addresses.data} />
            </>
          ) : addresses.error ? (
            <LoadError
              title='Could not load the addresses'
              error={addresses.error}
              isRetrying={addresses.isFetching}
              onRetry={() => void addresses.refetch()}
            />
          ) : (
            <>
              <Skeleton className='h-96' />
              <Skeleton className='h-72' />
            </>
          )}
          <div className='mt-4 space-y-1'>
            <h2 className='text-base font-semibold'>Exceptions</h2>
            <p className='text-sm text-muted-foreground'>
              Only for a platform that reaches Butter at another address than
              the public base URL. Leave the others empty.
            </p>
          </div>
          <TelegramWebhookBaseUrlCard />
          <LinearPublicBaseUrlCard />
          <PlaneSettingsCard />
        </div>
      </PageScroll>
    </Page>
  )
}
