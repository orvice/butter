import { useState, type FormEvent } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { GitHostKind, type GitHost } from '@/gen/agents/v1/githost_pb'
import { toast } from 'sonner'
import { useGitHosts } from '@/api/git-hosts'
import { useIsAdmin } from '@/stores/auth-store'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Page, PageHeader, PageScroll } from '@/components/butter/page-parts'
import { Crumbs, FormError, KeyHelp, OwnersOnly } from './connection-parts'
import { providerName, scopeNoun } from './labels'
import { useStation } from './use-station'

const PROVIDERS = ['github', 'gitlab', 'linear', 'plane']

export function WorkStationConnectionCreatePage() {
  return (
    <Page>
      <OwnersOnly>
        <PageHeader
          className='max-w-2xl'
          breadcrumb={<Crumbs connections />}
          title='Add connection'
          subtitle='Nothing is shared yet after this step. You choose what to share next.'
        />
        <PageScroll className='max-w-2xl'>
          <CreateForm />
        </PageScroll>
      </OwnersOnly>
    </Page>
  )
}

/** Work Station reads GitHub.com only, and any approved GitLab. */
function usableGitHost(host: GitHost, provider: string) {
  if (provider === 'gitlab') return host.kind === GitHostKind.GITLAB
  return (
    host.kind === GitHostKind.GITHUB &&
    host.apiBaseUrl.replace(/\/+$/, '') === 'https://api.github.com' &&
    host.webBaseUrl.replace(/\/+$/, '') === 'https://github.com'
  )
}

function CreateForm() {
  const { client, hostClient, prefix } = useStation()
  const navigate = useNavigate()
  const isAdmin = useIsAdmin()
  const [provider, setProvider] = useState('github')
  const [name, setName] = useState('')
  const [chosenHost, setChosenHost] = useState('')
  const [slug, setSlug] = useState('')
  const [key, setKey] = useState('')
  const [hostMissing, setHostMissing] = useState(false)

  const gitHosts = useGitHosts()
  const planeHosts = useQuery({
    queryKey: [...prefix, 'plane-hosts'],
    queryFn: ({ signal }) => hostClient.listHosts({}, { signal }),
    enabled: provider === 'plane',
  })
  const isGit = provider === 'github' || provider === 'gitlab'
  const source = isGit ? gitHosts : planeHosts
  const hosts = isGit
    ? (gitHosts.data?.hosts ?? []).filter((h) => usableGitHost(h, provider))
    : (planeHosts.data?.hosts ?? [])
  const needsHost = provider !== 'linear'
  // With one approved host there is nothing to choose.
  const hostId = !needsHost
    ? ''
    : chosenHost || (hosts.length === 1 ? hosts[0].id : '')
  const hostLabel = isGit ? 'Git host' : 'Plane host'

  const create = useMutation({
    mutationFn: () =>
      client.createConnection({
        name,
        hostId,
        provider,
        externalWorkspaceSlug: provider === 'plane' ? slug : '',
        apiKey: key,
      }),
    onSuccess: async ({ connection }) => {
      setKey('')
      toast.success(`${connection?.name ?? name} is connected`)
      await navigate(
        connection
          ? {
              to: '/work-station/connections/$id',
              params: { id: connection.id },
              replace: true,
            }
          : { to: '/work-station/connections', replace: true }
      )
    },
    onError: () => undefined, // the form reports it
  })

  function submit(event: FormEvent) {
    event.preventDefault()
    setHostMissing(needsHost && !hostId)
    if (needsHost && !hostId) return
    create.mutate()
  }

  return (
    <form className='space-y-5' onSubmit={submit}>
      <div className='space-y-2'>
        <Label htmlFor='station-provider'>Platform</Label>
        <Select
          value={provider}
          onValueChange={(next) => {
            setProvider(next)
            setChosenHost('')
            setSlug('')
            setKey('')
            setHostMissing(false)
            create.reset()
          }}
        >
          <SelectTrigger id='station-provider' className='w-full'>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {PROVIDERS.map((known) => (
              <SelectItem key={known} value={known}>
                {providerName(known)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <div className='space-y-2'>
        <Label htmlFor='station-name'>Connection name</Label>
        <Input
          id='station-name'
          value={name}
          maxLength={128}
          required
          placeholder='Engineering'
          onChange={(event) => setName(event.target.value)}
        />
      </div>
      {needsHost && (
        <div className='space-y-2'>
          <Label htmlFor='station-host'>{hostLabel}</Label>
          <Select
            value={hostId}
            onValueChange={(next) => {
              setChosenHost(next)
              setHostMissing(false)
            }}
          >
            <SelectTrigger
              id='station-host'
              className='w-full'
              aria-invalid={hostMissing}
              aria-describedby='station-host-help'
            >
              <SelectValue
                placeholder={`Choose an approved ${providerName(provider)} host`}
              />
            </SelectTrigger>
            <SelectContent>
              {hosts.map((host) => (
                <SelectItem key={host.id} value={host.id}>
                  {host.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <p
            id='station-host-help'
            className={
              hostMissing || source.error
                ? 'text-sm text-destructive'
                : 'text-sm text-muted-foreground'
            }
          >
            {source.error
              ? 'Unable to load the approved hosts. '
              : hostMissing
                ? 'Choose a host. '
                : source.data && !hosts.length
                  ? `No ${providerName(provider)} host is approved yet. `
                  : ''}
            {isAdmin ? (
              <>
                You approve hosts in{' '}
                <Link
                  to='/admin/git-hosts'
                  className='underline underline-offset-4'
                >
                  Admin → Git hosts
                </Link>
                .
              </>
            ) : (
              'A global administrator approves hosts.'
            )}
          </p>
        </div>
      )}
      {provider === 'plane' && (
        <div className='space-y-2'>
          <Label htmlFor='station-slug'>Plane workspace slug</Label>
          <Input
            id='station-slug'
            required
            value={slug}
            maxLength={128}
            placeholder='engineering'
            aria-describedby='station-slug-help'
            onChange={(event) => setSlug(event.target.value)}
          />
          <p id='station-slug-help' className='text-sm text-muted-foreground'>
            The part of the address after the host, as in
            app.plane.so/engineering.
          </p>
        </div>
      )}
      <div className='space-y-2'>
        <Label htmlFor='station-key'>API key</Label>
        <Input
          id='station-key'
          type='password'
          autoComplete='new-password'
          required
          value={key}
          maxLength={16384}
          aria-describedby='station-key-help'
          onChange={(event) => setKey(event.target.value)}
        />
        <p id='station-key-help' className='text-sm text-muted-foreground'>
          <KeyHelp provider={provider} />
        </p>
      </div>
      <FormError error={create.error} />
      <div className='flex flex-wrap items-center gap-2'>
        <Button type='submit' disabled={create.isPending}>
          {create.isPending ? 'Checking the key…' : 'Create connection'}
        </Button>
        <Button variant='ghost' asChild>
          <Link to='/work-station/connections'>Cancel</Link>
        </Button>
        <span className='text-sm text-muted-foreground'>
          Next: choose the {scopeNoun(provider, 2)} to share
        </span>
      </div>
    </form>
  )
}
