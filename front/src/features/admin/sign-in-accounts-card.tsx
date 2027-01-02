import { useId, type ReactNode } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { UserPlus } from 'lucide-react'
import { toast } from 'sonner'
import { useUpdateAuthSettings, type SignInSettings } from '@/api/auth-settings'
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
import { Label } from '@/components/ui/label'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import {
  accountsSchema,
  ALL,
  describeSignup,
  formatDuration,
  fromAccountsValues,
  toAccountsValues,
  UNITS,
  type AccountsValues,
} from './sign-in-values'

function Choice({
  value,
  title,
  children,
}: {
  value: string
  title: string
  children?: ReactNode
}) {
  return (
    <Label className='items-start gap-3 leading-normal font-normal'>
      <RadioGroupItem value={value} className='mt-0.5' />
      <span className='min-w-0 space-y-0.5'>
        <span className='block'>{title}</span>
        {children && (
          <span className='block text-xs break-words text-muted-foreground'>
            {children}
          </span>
        )}
      </span>
    </Label>
  )
}

/** Who may create an account through an OAuth provider, and how long a sign-in lasts. */
export function SignInAccountsCard({ settings, defaults }: SignInSettings) {
  const update = useUpdateAuthSettings()
  const id = useId()
  const form = useForm<AccountsValues>({
    resolver: zodResolver(accountsSchema),
    mode: 'onTouched',
    values: toAccountsValues(settings, defaults),
    // A refetch must not take away what somebody is entering.
    resetOptions: { keepDirtyValues: true },
  })
  const [signup, duration] = useWatch({
    control: form.control,
    name: ['signup', 'duration'],
  })

  function save(values: AccountsValues) {
    update.mutate(fromAccountsValues(values), {
      onSuccess: (saved) => {
        form.reset(toAccountsValues(saved.settings, saved.defaults), ALL)
        toast.success('Sign-in settings updated')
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
          <UserPlus className='h-4 w-4' />
          Accounts and sessions
        </CardTitle>
        <CardDescription>
          Accounts that exist are not affected. Disable those under Users.
        </CardDescription>
      </CardHeader>
      <CardContent>
        <Form {...form}>
          <form
            aria-labelledby={`${id}-title`}
            noValidate
            onSubmit={form.handleSubmit(save)}
            className='space-y-6'
          >
            <FormField
              control={form.control}
              name='signup'
              render={({ field }) => (
                <FormItem className='gap-3'>
                  <FormLabel id={`${id}-signup`}>
                    Who may create an account by signing in through a provider
                  </FormLabel>
                  <FormControl>
                    <RadioGroup
                      aria-labelledby={`${id}-signup`}
                      value={field.value}
                      onValueChange={field.onChange}
                    >
                      <Choice value='file' title='As in the configuration file'>
                        That is:{' '}
                        {describeSignup(defaults.oauthSignup?.emails ?? [])}
                      </Choice>
                      <Choice value='nobody' title='Nobody new' />
                      <Choice
                        value='listed'
                        title='Only these addresses and domains'
                      />
                      <Choice value='anyone' title='Anyone'>
                        Everybody with an account at the provider can use this
                        deployment.
                      </Choice>
                    </RadioGroup>
                  </FormControl>
                </FormItem>
              )}
            />
            {signup === 'listed' && (
              <FormField
                control={form.control}
                name='entries'
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>Addresses and domains</FormLabel>
                    <FormDescription className='text-xs'>
                      One per line: ann@example.com, or @example.com for
                      everyone there. Only addresses that the provider has
                      verified count.
                    </FormDescription>
                    <FormControl>
                      <Textarea
                        className='font-mono'
                        autoCapitalize='none'
                        autoCorrect='off'
                        spellCheck={false}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )}

            <FormField
              control={form.control}
              name='duration'
              render={({ field }) => (
                <FormItem className='gap-3'>
                  <FormLabel id={`${id}-duration`}>
                    How long a sign-in lasts
                  </FormLabel>
                  <FormControl>
                    <RadioGroup
                      aria-labelledby={`${id}-duration`}
                      value={field.value}
                      onValueChange={field.onChange}
                    >
                      <Choice value='file' title='As in the configuration file'>
                        That is:{' '}
                        {formatDuration(defaults.sessionTtlSeconds ?? 0)}
                      </Choice>
                      <Choice value='custom' title='Another time' />
                    </RadioGroup>
                  </FormControl>
                </FormItem>
              )}
            />
            {duration === 'custom' && (
              <div className='flex items-start gap-2'>
                <FormField
                  control={form.control}
                  name='amount'
                  render={({ field }) => (
                    <FormItem className='min-w-0 flex-1'>
                      <FormLabel>Time</FormLabel>
                      <FormControl>
                        <Input type='number' min={1} step={1} {...field} />
                      </FormControl>
                      <FormDescription className='text-xs'>
                        Who is signed in already keeps the time they were given.
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='unit'
                  render={({ field }) => (
                    <FormItem className='w-32'>
                      <FormLabel>Unit</FormLabel>
                      <Select
                        value={field.value}
                        onValueChange={(unit) => {
                          field.onChange(unit)
                          if (form.formState.errors.amount)
                            void form.trigger('amount')
                        }}
                      >
                        <FormControl>
                          <SelectTrigger className='w-full'>
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {UNITS.map((unit) => (
                            <SelectItem key={unit} value={unit}>
                              {unit}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </FormItem>
                  )}
                />
              </div>
            )}
            <div className='flex justify-end'>
              <Button type='submit' disabled={update.isPending}>
                Save accounts and sessions
              </Button>
            </div>
          </form>
        </Form>
      </CardContent>
    </Card>
  )
}
