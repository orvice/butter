import { useState } from 'react'
import { z } from 'zod'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { hidesCredentials, type KeptCredentials } from '@/api/mcp-servers'
import type { MCPServer, MCPServerAuthType, MCPServerTransport } from '@/types/api'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Form, FormControl, FormDescription, FormField, FormItem, FormLabel, FormMessage } from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { PageActions } from '@/components/butter/page-parts'
import {
  HIDDEN_PLACEHOLDER,
  HeadersEditor,
  entriesToRecord,
  isKept,
  recordToEntries,
  type HeaderEntry,
} from './headers-editor'

const schema = z.object({
  id: z.string().min(1, 'ID is required'),
  name: z.string().min(1, 'Name is required'),
  transport: z.string(),
  url: z.string().optional(),
  timeout_seconds: z.string().regex(/^\d*$/, 'Timeout must be a non-negative integer').optional(),
  eager_tools: z.string().optional(),
  auth_type: z.string().optional(),
  oauth_registration_mode: z.string().optional(),
  oauth_client_id: z.string().optional(),
  oauth_client_secret: z.string().optional(),
  oauth_scopes: z.string().optional(),
  oauth_authorization_url: z.string().optional(),
  oauth_token_url: z.string().optional(),
  oauth_resource_metadata_url: z.string().optional(),
  oauth_authorization_server_url: z.string().optional(),
  oauth_resource: z.string().optional(),
})

type FormValues = z.infer<typeof schema>

type MCPServerFormProps = {
  mode: 'create' | 'edit'
  initialValue?: MCPServer
  loading?: boolean
  submitLabel: string
  onCancel: () => void
  onSubmit: (server: MCPServer, kept: KeptCredentials) => void
}

function isRemoteTransport(t: string): boolean {
  return (
    t === 'MCP_SERVER_TRANSPORT_STREAMABLE_HTTP' ||
    t === 'MCP_SERVER_TRANSPORT_SSE'
  )
}

export function MCPServerForm({
  mode,
  initialValue,
  loading,
  submitLabel,
  onCancel,
  onSubmit,
}: MCPServerFormProps) {
  const isEdit = mode === 'edit'
  // The server as it was when the form was opened. What arrives later belongs to
  // values that the form does not show.
  const [stored] = useState(initialValue)
  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: formValuesFromServer(stored),
  })

  const authType = useWatch({ control: form.control, name: 'auth_type' }) ?? 'MCP_SERVER_AUTH_TYPE_NONE'
  const registrationMode = useWatch({ control: form.control, name: 'oauth_registration_mode' }) ?? 'preconfigured'
  const hidden = hidesCredentials(stored)
  const [headers, setHeaders] = useState<HeaderEntry[]>(() => recordToEntries(stored?.headers, hidden))
  const [removesSecret, setRemovesSecret] = useState(false)
  // A secret belongs to its client, and only a client with an ID can have one.
  const storedClientID = stored?.auth?.oauth2?.client_id
  const clientID = useWatch({ control: form.control, name: 'oauth_client_id' })
  const hidesSecret = hidden && !!storedClientID && clientID?.trim() === storedClientID

  function handleSubmit(values: FormValues) {
    const remote = isRemoteTransport(values.transport)
    const timeoutSeconds = Number(values.timeout_seconds || 0)
    const auth = remote ? buildAuth(values) : undefined
    onSubmit(
      {
        ...stored,
        id: values.id,
        name: values.name,
        transport: values.transport as MCPServerTransport,
        url: values.url,
        headers: entriesToRecord(headers.filter((h) => !isKept(h))),
        timeout_seconds: timeoutSeconds > 0 ? timeoutSeconds : undefined,
        eager_tools: splitToolNames(values.eager_tools),
        auth,
      },
      {
        header_keys: headers.filter(isKept).map((h) => h.key),
        client_secret:
          hidesSecret && !removesSecret && !!auth?.oauth2?.client_id && !auth.oauth2.client_secret,
      }
    )
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(handleSubmit)} className='space-y-6'>
        <Card>
          <CardHeader>
            <CardTitle>Basic Info</CardTitle>
            <CardDescription>
              {isEdit
                ? 'The ID is fixed; update the display name or transport as needed.'
                : 'Use a stable ID for references and a readable name for operators.'}
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <FormField control={form.control} name='id' render={({ field }) => (
              <FormItem><FormLabel>ID</FormLabel><FormControl><Input placeholder='my-mcp-server' {...field} disabled={isEdit} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name='name' render={({ field }) => (
              <FormItem><FormLabel>Name</FormLabel><FormControl><Input placeholder='My MCP Server' {...field} /></FormControl><FormMessage /></FormItem>
            )} />
            <FormField control={form.control} name='transport' render={({ field }) => (
              <FormItem>
                <FormLabel>Transport</FormLabel>
                <Select onValueChange={field.onChange} value={field.value}>
                  <FormControl><SelectTrigger><SelectValue /></SelectTrigger></FormControl>
                  <SelectContent>
                    <SelectItem value='MCP_SERVER_TRANSPORT_STREAMABLE_HTTP'>HTTP</SelectItem>
                    <SelectItem value='MCP_SERVER_TRANSPORT_SSE'>SSE</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )} />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Connection</CardTitle>
            <CardDescription>
              {isEdit
                ? 'Endpoint, auth, headers, and timeout used for tool discovery and execution.'
                : 'Provide the endpoint, auth details, and timeout used when agents call tools.'}
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <FormField control={form.control} name='url' render={({ field }) => (
              <FormItem><FormLabel>URL</FormLabel><FormControl><Input placeholder='https://...' {...field} /></FormControl></FormItem>
            )} />
            <FormField control={form.control} name='auth_type' render={({ field }) => (
              <FormItem>
                <FormLabel>Authentication</FormLabel>
                <Select onValueChange={field.onChange} value={field.value}>
                  <FormControl><SelectTrigger><SelectValue /></SelectTrigger></FormControl>
                  <SelectContent>
                    <SelectItem value='MCP_SERVER_AUTH_TYPE_NONE'>None</SelectItem>
                    <SelectItem value='MCP_SERVER_AUTH_TYPE_STATIC_HEADERS'>Static headers</SelectItem>
                    <SelectItem value='MCP_SERVER_AUTH_TYPE_OAUTH2'>OAuth 2.0</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )} />
            {authType === 'MCP_SERVER_AUTH_TYPE_OAUTH2' && (
              <div className='grid gap-4 md:grid-cols-2'>
                <FormField control={form.control} name='oauth_registration_mode' render={({ field }) => (
                  <FormItem>
                    <FormLabel>Client Registration</FormLabel>
                    <Select onValueChange={field.onChange} value={field.value}>
                      <FormControl><SelectTrigger><SelectValue /></SelectTrigger></FormControl>
                      <SelectContent>
                        <SelectItem value='preconfigured'>Preconfigured client</SelectItem>
                        <SelectItem value='dynamic'>Dynamic registration</SelectItem>
                      </SelectContent>
                    </Select>
                    <FormDescription>Dynamic registration is used when the authorization server advertises it.</FormDescription>
                  </FormItem>
                )} />
                {registrationMode === 'preconfigured' && (
                  <>
                    <FormField control={form.control} name='oauth_client_id' render={({ field }) => (
                      <FormItem><FormLabel>Client ID</FormLabel><FormControl><Input {...field} /></FormControl></FormItem>
                    )} />
                    <FormField control={form.control} name='oauth_client_secret' render={({ field }) => (
                      <FormItem><FormLabel>Client Secret</FormLabel><FormControl><Input type='password' autoComplete='new-password' placeholder={hidesSecret && !removesSecret ? HIDDEN_PLACEHOLDER : undefined} {...field} /></FormControl>
                        {hidesSecret && (
                          <label className='flex items-center gap-2 text-sm text-muted-foreground'>
                            <Checkbox checked={removesSecret} onCheckedChange={(checked) => setRemovesSecret(checked === true)} />
                            Remove the stored secret
                          </label>
                        )}
                      </FormItem>
                    )} />
                  </>
                )}
                <FormField control={form.control} name='oauth_scopes' render={({ field }) => (
                  <FormItem><FormLabel>Scopes</FormLabel><FormControl><Input placeholder='read:tools offline_access' {...field} /></FormControl></FormItem>
                )} />
                <FormField control={form.control} name='oauth_resource' render={({ field }) => (
                  <FormItem><FormLabel>Resource</FormLabel><FormControl><Input placeholder='Defaults to the MCP URL' {...field} /></FormControl></FormItem>
                )} />
                <FormField control={form.control} name='oauth_authorization_server_url' render={({ field }) => (
                  <FormItem><FormLabel>Authorization Server</FormLabel><FormControl><Input placeholder='https://issuer.example.com' {...field} /></FormControl></FormItem>
                )} />
                <FormField control={form.control} name='oauth_resource_metadata_url' render={({ field }) => (
                  <FormItem><FormLabel>Resource Metadata</FormLabel><FormControl><Input placeholder='https://mcp.example.com/.well-known/oauth-protected-resource' {...field} /></FormControl></FormItem>
                )} />
                <FormField control={form.control} name='oauth_authorization_url' render={({ field }) => (
                  <FormItem><FormLabel>Authorization URL</FormLabel><FormControl><Input placeholder='https://issuer.example.com/authorize' {...field} /></FormControl></FormItem>
                )} />
                <FormField control={form.control} name='oauth_token_url' render={({ field }) => (
                  <FormItem><FormLabel>Token URL</FormLabel><FormControl><Input placeholder='https://issuer.example.com/token' {...field} /></FormControl></FormItem>
                )} />
              </div>
            )}
            <div className='space-y-2'>
              <FormLabel>Headers</FormLabel>
              <HeadersEditor value={headers} onChange={setHeaders} />
              <p className='text-sm text-muted-foreground'>Sent with every request, whatever the authentication.</p>
            </div>
            <FormField control={form.control} name='timeout_seconds' render={({ field }) => (
              <FormItem>
                <FormLabel>Timeout Seconds</FormLabel>
                <FormControl><Input type='number' min={0} placeholder='5' {...field} /></FormControl>
                <FormMessage />
              </FormItem>
            )} />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Tool Search</CardTitle>
            <CardDescription>
              Used by agents that have Tool Search turned on. These tools are offered to the model on the first turn; every other tool of this server is found with search_tools.
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <FormField control={form.control} name='eager_tools' render={({ field }) => (
              <FormItem>
                <FormLabel>Eager tools</FormLabel>
                <FormControl>
                  <Textarea rows={4} placeholder={'search\nread_page'} {...field} />
                </FormControl>
                <FormDescription>
                  One tool name per line, as the server reports it (not the renamed name used when two servers share a tool name). Leave empty to load every tool on demand. Names the server does not list, or that its tool filter excludes, are ignored. Has no effect for agents without Tool Search.
                </FormDescription>
              </FormItem>
            )} />
          </CardContent>
        </Card>

        <PageActions>
          <Button type='button' variant='outline' onClick={onCancel}>Cancel</Button>
          <Button type='submit' disabled={loading}>{loading ? 'Saving...' : submitLabel}</Button>
        </PageActions>
      </form>
    </Form>
  )
}

function formValuesFromServer(server?: MCPServer): FormValues {
  return {
    id: server?.id ?? '',
    name: server?.name ?? '',
    transport: server?.transport ?? 'MCP_SERVER_TRANSPORT_STREAMABLE_HTTP',
    url: server?.url ?? '',
    timeout_seconds: server?.timeout_seconds ? String(server.timeout_seconds) : '',
    eager_tools: server?.eager_tools?.join('\n') ?? '',
    auth_type: server ? authTypeFromServer(server) : 'MCP_SERVER_AUTH_TYPE_NONE',
    oauth_registration_mode: server
      ? server.auth?.oauth2?.client_id
        ? 'preconfigured'
        : 'dynamic'
      : 'preconfigured',
    oauth_client_id: server?.auth?.oauth2?.client_id ?? '',
    oauth_client_secret: server?.auth?.oauth2?.client_secret ?? '',
    oauth_scopes: server?.auth?.oauth2?.scopes?.join(' ') ?? '',
    oauth_authorization_url: server?.auth?.oauth2?.authorization_url ?? '',
    oauth_token_url: server?.auth?.oauth2?.token_url ?? '',
    oauth_resource_metadata_url: server?.auth?.oauth2?.resource_metadata_url ?? '',
    oauth_authorization_server_url: server?.auth?.oauth2?.authorization_server_url ?? '',
    oauth_resource: server?.auth?.oauth2?.resource ?? '',
  }
}

function authTypeFromServer(server: MCPServer): MCPServerAuthType {
  if (server.auth?.type && server.auth.type !== 'MCP_SERVER_AUTH_TYPE_UNSPECIFIED') {
    return server.auth.type
  }
  return server.headers && Object.keys(server.headers).length > 0
    ? 'MCP_SERVER_AUTH_TYPE_STATIC_HEADERS'
    : 'MCP_SERVER_AUTH_TYPE_NONE'
}

function buildAuth(values: FormValues) {
  const type = (values.auth_type || 'MCP_SERVER_AUTH_TYPE_NONE') as MCPServerAuthType
  if (type !== 'MCP_SERVER_AUTH_TYPE_OAUTH2') {
    return { type }
  }
  return {
    type,
    oauth2: {
      client_id: values.oauth_registration_mode === 'dynamic' ? undefined : clean(values.oauth_client_id),
      client_secret: values.oauth_registration_mode === 'dynamic' ? undefined : clean(values.oauth_client_secret),
      scopes: splitScopes(values.oauth_scopes),
      authorization_url: clean(values.oauth_authorization_url),
      token_url: clean(values.oauth_token_url),
      resource_metadata_url: clean(values.oauth_resource_metadata_url),
      authorization_server_url: clean(values.oauth_authorization_server_url),
      resource: clean(values.oauth_resource),
    },
  }
}

function splitToolNames(value?: string): string[] | undefined {
  const names = Array.from(new Set((value ?? '').split(/[\r\n]+/).map((s) => s.trim()).filter(Boolean)))
  return names.length > 0 ? names : undefined
}

function splitScopes(value?: string): string[] {
  return (value ?? '').split(/[,\s]+/).map((s) => s.trim()).filter(Boolean)
}

function clean(value?: string): string | undefined {
  const next = value?.trim()
  return next || undefined
}
