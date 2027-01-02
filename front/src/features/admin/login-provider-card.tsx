import { useId, useState } from 'react'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import {
  LoginProviderSource,
  type LoginProvider,
} from '@/gen/agents/v1/auth_settings_pb'
import { toast } from 'sonner'
import {
  useDeleteLoginProvider,
  usePutLoginProvider,
} from '@/api/auth-settings'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { OAuthProviderIcon } from '@/components/oauth-provider-icon'
import { PasswordInput } from '@/components/password-input'
import { ALL } from './sign-in-values'

/** What the providers are called, and where one gets a client. */
const PROVIDERS: Record<string, { label: string; where: string }> = {
  github: {
    label: 'GitHub',
    where: 'GitHub → Settings → Developer settings → OAuth Apps',
  },
  google: {
    label: 'Google',
    where: 'Google Cloud console → APIs & Services → Credentials',
  },
}

const SOURCES: Record<LoginProviderSource, string> = {
  [LoginProviderSource.UNSPECIFIED]: 'Not set up',
  [LoginProviderSource.CONFIGURATION]: 'From the configuration file',
  [LoginProviderSource.ADMIN]: 'Set here',
}

/** For fields that hold no words. */
const identifier = {
  className: 'font-mono',
  autoCapitalize: 'none',
  autoCorrect: 'off',
  spellCheck: false,
}

/** As the server has it: https, or http for this machine. */
function isRedirectUrl(value: string): boolean {
  if (!URL.canParse(value)) return false
  const { protocol, hostname } = new URL(value)
  return (
    protocol === 'https:' ||
    (protocol === 'http:' && /^(localhost|127\..*|\[::1\])$/.test(hostname))
  )
}

// What is not enabled need not be complete.
function schemaFor(provider: LoginProvider) {
  return z
    .object({
      enabled: z.boolean(),
      clientId: z.string().trim(),
      clientSecret: z.string().trim(),
      redirectUrl: z.string().trim(),
      displayName: z.string().trim(),
      scopes: z.string().trim(),
    })
    .superRefine((v, ctx) => {
      const issue = (path: keyof typeof v, message: string) =>
        ctx.addIssue({ code: 'custom', path: [path], message })
      if (v.enabled && !v.clientId) issue('clientId', 'Enter the client ID.')
      if (v.enabled && !v.clientSecret) {
        if (!provider.clientSecretSet)
          issue('clientSecret', 'Enter the client secret.')
        else if (v.clientId !== provider.clientId)
          issue('clientSecret', 'Enter the secret of the new client ID.')
      }
      if ((v.enabled || v.redirectUrl) && !isRedirectUrl(v.redirectUrl))
        issue(
          'redirectUrl',
          'Enter an https URL. Plain http works only for localhost.'
        )
    })
}

type Values = z.infer<ReturnType<typeof schemaFor>>

function toValues(provider: LoginProvider): Values {
  return {
    enabled: provider.enabled,
    clientId: provider.clientId,
    clientSecret: '',
    redirectUrl:
      provider.redirectUrl ||
      `${window.location.origin}/auth/oauth/callback/${provider.name}`,
    displayName: provider.displayName,
    scopes: provider.scopes.join(' '),
  }
}

/** Sets up one OAuth provider for signing in. Its secret is never read back. */
export function LoginProviderCard({ provider }: { provider: LoginProvider }) {
  const put = usePutLoginProvider()
  const remove = useDeleteLoginProvider()
  const [confirmOpen, setConfirmOpen] = useState(false)
  const id = useId()
  const form = useForm<Values>({
    resolver: zodResolver(schemaFor(provider)),
    mode: 'onTouched',
    values: toValues(provider),
    // A refetch must not take away what somebody is entering.
    resetOptions: { keepDirtyValues: true },
  })
  const { label, where } = PROVIDERS[provider.name] ?? {
    label: provider.name,
    where: provider.name,
  }

  function save({ clientSecret, scopes, ...rest }: Values) {
    put.mutate(
      {
        provider: {
          ...rest,
          name: provider.name,
          scopes: scopes.split(/[\s,]+/).filter(Boolean),
        },
        clientSecret: clientSecret || undefined,
      },
      {
        onSuccess: (saved) => {
          form.reset(toValues(saved), ALL)
          toast.success(`${label} sign-in updated`)
        },
      }
    )
  }

  function reset() {
    remove.mutate(provider.name, {
      onSuccess: (configured) => {
        form.reset(toValues(configured), ALL)
        setConfirmOpen(false)
        toast.success(`${label} sign-in reset`)
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle
          id={`${id}-title`}
          className='flex flex-wrap items-center gap-2 text-base'
        >
          <OAuthProviderIcon provider={provider.name} />
          {label}
          <Badge variant='outline'>{SOURCES[provider.source]}</Badge>
        </CardTitle>
        <CardDescription>Create a client at {where}.</CardDescription>
      </CardHeader>
      <CardContent>
        <Form {...form}>
          <form
            aria-labelledby={`${id}-title`}
            noValidate
            onSubmit={form.handleSubmit(save)}
            className='space-y-4'
          >
            <FormField
              control={form.control}
              name='enabled'
              render={({ field }) => (
                <FormItem className='flex items-center justify-between rounded-md border p-3'>
                  <div className='space-y-0.5'>
                    <FormLabel>Sign in with {label}</FormLabel>
                    <FormDescription className='text-xs'>
                      While this is off, people who only sign in this way
                      cannot. Who is signed in stays signed in.
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch
                      checked={field.value}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='redirectUrl'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Redirect URL</FormLabel>
                  <FormControl>
                    <Input type='url' {...identifier} {...field} />
                  </FormControl>
                  <FormDescription className='text-xs'>
                    Register exactly this address with the client at {label}.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='clientId'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Client ID</FormLabel>
                  <FormControl>
                    <Input autoComplete='off' {...identifier} {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='clientSecret'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Client secret</FormLabel>
                  <FormControl>
                    <PasswordInput autoComplete='new-password' {...field} />
                  </FormControl>
                  <FormDescription className='text-xs'>
                    {provider.clientSecretSet
                      ? 'There is one. Leave this empty to keep it.'
                      : 'Stored encrypted and never shown again.'}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <div className='grid gap-4 md:grid-cols-2'>
              <FormField
                control={form.control}
                name='displayName'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Name on the button (optional)</FormLabel>
                    <FormControl>
                      <Input placeholder={label} {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name='scopes'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Scopes (optional)</FormLabel>
                    <FormControl>
                      <Input
                        placeholder='Those Butter needs'
                        {...identifier}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>
            <div className='flex flex-wrap justify-end gap-2'>
              {provider.source === LoginProviderSource.ADMIN && (
                <Button
                  type='button'
                  variant='outline'
                  disabled={put.isPending}
                  onClick={() => setConfirmOpen(true)}
                >
                  Reset {label}
                </Button>
              )}
              <Button type='submit' disabled={put.isPending}>
                Save {label}
              </Button>
            </div>
          </form>
        </Form>
      </CardContent>
      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={`Reset ${label}?`}
        desc={`This deletes what is set here, with the client secret. The configuration file applies again. If it has no entry for ${label}, nobody can sign in this way.`}
        confirmText={`Reset ${label}`}
        destructive
        isLoading={remove.isPending}
        handleConfirm={reset}
      />
    </Card>
  )
}
