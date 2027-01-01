import { useId } from 'react'
import { useFormContext } from 'react-hook-form'
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { PasswordInput } from '@/components/password-input'
import {
  effectiveEdit,
  type CredentialEdit,
  type ServerFormValues,
} from './form-state'

interface StoredCredentialProps {
  label: string
  editName: `headers.${number}.edit` | 'oauth_client_secret_edit'
  valueName: `headers.${number}.value` | 'oauth_client_secret'
  /** Why the stored value cannot be kept, or '' if it can. */
  reentry: string
  removeLabel: string
}

/** Keeps, replaces or removes a credential that is stored and never shown. */
export function StoredCredential({
  label,
  editName,
  valueName,
  reentry,
  removeLabel,
}: StoredCredentialProps) {
  const { control } = useFormContext<ServerFormValues>()
  const group = useId()
  const choices: { edit: CredentialEdit; label: string }[] = [
    { edit: 'keep', label: 'Keep' },
    { edit: 'replace', label: 'Replace' },
    { edit: 'remove', label: removeLabel },
  ]

  return (
    <fieldset className='min-w-0 rounded-md border px-3 pb-3'>
      <legend className='px-1 text-sm font-medium wrap-anywhere'>
        {label}
      </legend>
      <FormField
        control={control}
        name={editName}
        render={({ field }) => {
          const edit = effectiveEdit(field.value ?? 'keep', reentry)
          return (
            <div className='space-y-3'>
              <div className='flex flex-wrap gap-x-5'>
                {choices.map((choice) => (
                  <label
                    key={choice.edit}
                    className='flex items-center gap-2 py-1 text-sm has-disabled:opacity-50'
                  >
                    <input
                      type='radio'
                      name={group}
                      className='size-4 accent-primary'
                      checked={edit === choice.edit}
                      disabled={choice.edit === 'keep' && !!reentry}
                      onChange={() => field.onChange(choice.edit)}
                    />
                    {choice.label}
                  </label>
                ))}
              </div>
              {edit === 'replace' && (
                <CredentialValue
                  name={valueName}
                  reentry={reentry}
                  // What was typed stays when the stored value could be kept again.
                  onType={() => field.onChange('replace')}
                />
              )}
              {edit === 'remove' && (
                <p className='text-sm text-muted-foreground'>
                  Deleted when you save.
                </p>
              )}
            </div>
          )
        }}
      />
    </fieldset>
  )
}

function CredentialValue({
  name,
  reentry,
  onType,
}: {
  name: StoredCredentialProps['valueName']
  reentry: string
  onType: () => void
}) {
  const { control } = useFormContext<ServerFormValues>()
  return (
    <FormField
      control={control}
      name={name}
      render={({ field }) => (
        <FormItem>
          <FormLabel>New value</FormLabel>
          <FormControl>
            <PasswordInput
              autoComplete='new-password'
              {...field}
              onChange={(event) => {
                field.onChange(event)
                onType()
              }}
            />
          </FormControl>
          {reentry && (
            <FormDescription className='text-warning-foreground'>
              {reentry}
            </FormDescription>
          )}
          <FormMessage />
        </FormItem>
      )}
    />
  )
}
