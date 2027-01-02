import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { Lock } from 'lucide-react'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { EmptyState } from '@/components/empty-state'
import { errorText } from './labels'
import { useStationIdentity } from './use-station'

/**
 * Holds a connection page for those who may manage connections; the server
 * checks it again. Another user or workspace starts the page anew, so that no
 * key, candidate or draft outlives the identity it belongs to.
 */
export function OwnersOnly({ children }: { children: ReactNode }) {
  const identity = useStationIdentity()
  const { canOwn, isLoading } = useCanManageWorkspace()
  if (isLoading) return <Skeleton className='h-64 w-full' />
  if (!canOwn)
    return (
      <EmptyState
        icon={<Lock aria-hidden className='size-6' />}
        title='Only workspace owners manage connections'
        description='You can still browse what this workspace shares.'
        action={
          <Link
            to='/work-station'
            className='text-sm underline underline-offset-4'
          >
            Back to Work Station
          </Link>
        }
      />
    )
  return <div key={identity}>{children}</div>
}

export function Crumbs({ connections }: { connections?: boolean }) {
  return (
    <nav aria-label='Breadcrumb' className='flex gap-1.5'>
      <Link to='/work-station' className='hover:underline'>
        Work Station
      </Link>
      {connections && (
        <>
          <span aria-hidden>/</span>
          <Link to='/work-station/connections' className='hover:underline'>
            Connections
          </Link>
        </>
      )}
    </nav>
  )
}

export function FormError({ error }: { error: unknown }) {
  if (!error) return null
  return (
    <p role='alert' className='text-sm text-destructive'>
      {errorText(error)}
    </p>
  )
}

/** What the key needs to be able to do, per provider. */
export function KeyHelp({ provider }: { provider: string }) {
  return (
    <>
      {provider === 'github'
        ? 'Use a fine-grained token that can read Issues and Pull requests.'
        : provider === 'gitlab'
          ? 'Use a personal, project or group access token with read_api. Deploy and job tokens do not work.'
          : provider === 'linear'
            ? 'Use an API key that can read the teams you want to share.'
            : 'Use an API key that can read the projects you want to share. A Plane key can do all that its owner can, so a separate account with few permissions is safest.'}{' '}
      Butter only reads with it, stores it encrypted, and never shows it again.
    </>
  )
}

export function Section({
  title,
  description,
  children,
}: {
  title: string
  description?: string
  children: ReactNode
}) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>
          <h2>{title}</h2>
        </CardTitle>
        {description && <CardDescription>{description}</CardDescription>}
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  )
}
