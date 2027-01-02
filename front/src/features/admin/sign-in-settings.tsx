import { Navigate } from '@tanstack/react-router'
import { useAuthSettings, useLoginProviders } from '@/api/auth-settings'
import { useAuth } from '@/hooks/use-auth'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { LoginProviderCard } from './login-provider-card'
import { SignInAccountsCard } from './sign-in-accounts-card'

/**
 * How people sign in to this deployment. What is set here comes before the
 * `auth` section of the configuration file (ADR-0024).
 */
export function AdminSignInPage() {
  const { isAdmin, isLoading: isAuthLoading } = useAuth()
  const settings = useAuthSettings(isAdmin)
  const providers = useLoginProviders(isAdmin)

  if (!isAuthLoading && !isAdmin) return <Navigate to='/403' />

  const error = settings.error ?? providers.error
  return (
    <Page>
      <PageHeader
        title='Sign-in'
        subtitle='How people sign in to this deployment. A change applies from the next sign-in on, without a restart.'
      />
      <PageScroll>
        <div className='grid max-w-2xl gap-4'>
          {error ? (
            <Alert variant='destructive'>
              <AlertTitle>Could not load the sign-in settings</AlertTitle>
              <AlertDescription>
                <p>{error.message}</p>
                <Button
                  variant='outline'
                  size='sm'
                  onClick={() => {
                    void settings.refetch()
                    void providers.refetch()
                  }}
                >
                  Try again
                </Button>
              </AlertDescription>
            </Alert>
          ) : settings.data && providers.data ? (
            <>
              <SignInAccountsCard {...settings.data} />
              {providers.data.map((provider) => (
                <LoginProviderCard key={provider.name} provider={provider} />
              ))}
            </>
          ) : (
            <>
              <Skeleton className='h-80' />
              <Skeleton className='h-96' />
            </>
          )}
        </div>
      </PageScroll>
    </Page>
  )
}
