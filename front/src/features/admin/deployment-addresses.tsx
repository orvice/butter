import { useId } from 'react'
import { z } from 'zod'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import {
  PublicAddressSource,
  PublicAddressUse,
  type PublicAddress,
} from '@/gen/agents/v1/deployment_settings_pb'
import { Globe, Info, Route } from 'lucide-react'
import { toast } from 'sonner'
import {
  useUpdateDeploymentSettings,
  type DeploymentAddresses,
} from '@/api/deployment-settings'
import { isPublicOrigin } from '@/lib/public-url'
import { Alert, AlertDescription } from '@/components/ui/alert'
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

const address = z
  .string()
  .trim()
  .refine((value) => !value || isPublicOrigin(value), {
    message:
      'Enter an https address without a path, like https://butter.example.com. Plain http works only for localhost.',
  })

const schema = z.object({ publicBaseUrl: address, dashboardBaseUrl: address })

type Values = z.infer<typeof schema>

/** The addresses that count for everything without one of its own. */
export function DeploymentAddressesCard({ settings }: DeploymentAddresses) {
  const update = useUpdateDeploymentSettings()
  const id = useId()
  const form = useForm<Values>({
    // Checked when it is saved, not on blur: the message would move the button away
    // from under the click.
    resolver: zodResolver(schema),
    values: {
      publicBaseUrl: settings.publicBaseUrl,
      dashboardBaseUrl: settings.dashboardBaseUrl,
    },
    // A refetch must not take away what somebody is entering.
    resetOptions: { keepDirtyValues: true },
  })

  function save(values: Values) {
    update.mutate(values, {
      onSuccess: (saved) => {
        form.reset(
          {
            publicBaseUrl: saved.settings.publicBaseUrl,
            dashboardBaseUrl: saved.settings.dashboardBaseUrl,
          },
          { keepDirtyValues: false }
        )
        toast.success('Addresses updated')
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle
          id={`${id}-title`}
          className='flex items-center gap-2 text-base'
        >
          <Globe className='h-4 w-4' />
          This deployment
        </CardTitle>
        <CardDescription>
          Used for everything that has no address of its own.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <Form {...form}>
          <form
            aria-labelledby={`${id}-title`}
            noValidate
            onSubmit={form.handleSubmit(save)}
            className='space-y-4'
          >
            <AddressField
              form={form}
              name='publicBaseUrl'
              label='Public base URL'
              placeholder='https://butter.example.com'
            >
              Where Telegram, Linear, Plane, Git hosts and the authorization
              servers of MCP servers reach Butter.
            </AddressField>
            <AddressField
              form={form}
              name='dashboardBaseUrl'
              label='Dashboard base URL'
              placeholder={window.location.origin}
            >
              Where people open this dashboard. Links to it, and the way back
              after an App or an MCP server was authorized, lead here.
            </AddressField>
            <Alert>
              <Info />
              <AlertDescription>
                Addresses that are registered elsewhere do not change by
                themselves. Update them in your Linear and Plane apps, at your
                Git hosts, and in the OAuth clients of MCP servers. Butter tells
                only Telegram itself.
              </AlertDescription>
            </Alert>
            <div className='flex justify-end'>
              <Button type='submit' disabled={update.isPending}>
                Save addresses
              </Button>
            </div>
          </form>
        </Form>
      </CardContent>
    </Card>
  )
}

function AddressField({
  form,
  name,
  label,
  placeholder,
  children,
}: {
  form: ReturnType<typeof useForm<Values>>
  name: keyof Values
  label: string
  placeholder: string
  children: React.ReactNode
}) {
  return (
    <FormField
      control={form.control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>{label}</FormLabel>
          <FormControl>
            <Input
              type='url'
              autoCapitalize='none'
              autoCorrect='off'
              spellCheck={false}
              placeholder={placeholder}
              className='font-mono'
              {...field}
            />
          </FormControl>
          <FormDescription className='text-xs'>{children}</FormDescription>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}

const USES: Partial<Record<PublicAddressUse, string>> = {
  [PublicAddressUse.TELEGRAM]: 'Telegram webhooks',
  [PublicAddressUse.LINEAR]: 'Linear webhooks and sign-in',
  [PublicAddressUse.PLANE]: 'Plane webhooks and sign-in',
  [PublicAddressUse.MCP_OAUTH]: 'Sign-in to MCP servers',
  [PublicAddressUse.GIT_WEBHOOKS]: 'Git host webhooks',
  [PublicAddressUse.DASHBOARD]: 'Links to the dashboard',
}

const SOURCES: Record<PublicAddressSource, string> = {
  [PublicAddressSource.UNSPECIFIED]: 'Not set',
  [PublicAddressSource.PLATFORM]: 'Its own',
  [PublicAddressSource.DEPLOYMENT]: 'This deployment',
  [PublicAddressSource.CONFIGURATION]: 'Configuration file',
}

/** Which address is in use for what, and where it comes from. */
export function AddressesInUseCard({ addresses }: DeploymentAddresses) {
  return (
    <Card>
      <CardHeader>
        <CardTitle className='flex items-center gap-2 text-base'>
          <Route className='h-4 w-4' />
          In use now
        </CardTitle>
      </CardHeader>
      <CardContent>
        <dl className='divide-y rounded-md border text-sm'>
          {addresses.map((a) => (
            <div
              key={a.use}
              className='grid gap-x-4 gap-y-1 p-3 sm:grid-cols-[12rem_minmax(0,1fr)_auto]'
            >
              <dt className='font-medium'>{USES[a.use] ?? 'Something else'}</dt>
              <dd className='min-w-0 space-y-1'>
                {a.baseUrl && (
                  <span className='block font-mono text-xs leading-5 break-all'>
                    {a.baseUrl}
                  </span>
                )}
                <Unused address={a} />
              </dd>
              <dd>
                <Badge variant='outline'>{SOURCES[a.source]}</Badge>
              </dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  )
}

function Unused({ address: a }: { address: PublicAddress }) {
  if (!a.configurationBaseUrl || a.configurationBaseUrl === a.baseUrl)
    return null
  return (
    <span className='block text-xs break-words text-muted-foreground'>
      Instead of {a.configurationBaseUrl} in the configuration file.
    </span>
  )
}
