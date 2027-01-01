import { useFieldArray, useFormContext, useWatch } from 'react-hook-form'
import type { MCPServer } from '@/types/api'
import { Plus, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { PasswordInput } from '@/components/password-input'
import { headersReentry, type ServerFormValues } from './form-state'
import { StoredCredential } from './stored-credential'

export function HeadersEditor({ stored }: { stored?: MCPServer }) {
  const { control } = useFormContext<ServerFormValues>()
  const { fields, append, remove } = useFieldArray({ control, name: 'headers' })
  const url = useWatch({ control, name: 'url' })
  const reentry = headersReentry({ url }, stored)

  return (
    <div role='group' aria-labelledby='mcp-headers' className='space-y-2'>
      <div id='mcp-headers' className='text-sm font-medium'>
        Headers
      </div>
      <p className='text-sm text-muted-foreground'>
        Sent with every request, whatever the authentication. Stored values are
        never shown.
      </p>
      {fields.map((header, i) =>
        header.edit ? (
          <StoredCredential
            key={header.id}
            label={header.name}
            editName={`headers.${i}.edit`}
            valueName={`headers.${i}.value`}
            reentry={reentry}
            removeLabel='Remove'
          />
        ) : (
          <div key={header.id} className='flex items-start gap-2'>
            <FormField
              control={control}
              name={`headers.${i}.name`}
              render={({ field }) => (
                <FormItem className='flex-1'>
                  <FormLabel className='sr-only'>Header name</FormLabel>
                  <FormControl>
                    <Input
                      placeholder='Header name (e.g. Authorization)'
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
            <FormField
              control={control}
              name={`headers.${i}.value`}
              render={({ field }) => (
                <FormItem className='flex-1'>
                  <FormLabel className='sr-only'>Header value</FormLabel>
                  <FormControl>
                    <PasswordInput
                      placeholder='Value'
                      autoComplete='new-password'
                      {...field}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <Button
              type='button'
              variant='ghost'
              size='icon'
              aria-label='Remove header'
              onClick={() => remove(i)}
            >
              <Trash2 />
            </Button>
          </div>
        )
      )}
      <Button
        type='button'
        variant='outline'
        size='sm'
        onClick={() => append({ name: '', value: '' })}
      >
        <Plus /> Add header
      </Button>
    </div>
  )
}
