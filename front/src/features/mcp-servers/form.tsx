import { useMemo, useState } from 'react'
import { useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import type { MCPServer } from '@/types/api'
import type { KeptCredentials } from '@/api/mcp-servers'
import { useWorkspace } from '@/hooks/use-workspace'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Textarea } from '@/components/ui/textarea'
import { PageActions } from '@/components/butter/page-parts'
import { CopyField } from '@/components/copy-field'
import { unservableReason } from '@/features/mcp-gateway/grants'
import { gatewayURL } from '@/features/mcp-gateway/links'
import {
  formValuesToServer,
  secretReentry,
  serverFormSchema,
  serverToFormValues,
  usesClient,
  type ServerFormValues,
} from './form-state'
import { HeadersEditor } from './headers-editor'
import { StoredCredential } from './stored-credential'

type MCPServerFormProps = {
  mode: 'create' | 'edit'
  initialValue?: MCPServer
  loading?: boolean
  submitLabel: string
  onCancel: () => void
  onSubmit: (server: MCPServer, kept: KeptCredentials) => void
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
  const schema = useMemo(() => serverFormSchema(stored), [stored])
  const form = useForm<ServerFormValues>({
    resolver: zodResolver(schema),
    defaultValues: serverToFormValues(stored),
  })
  const { selectedWorkspaceId } = useWorkspace()
  const { canManage, isLoading: isLoadingRole } = useCanManageWorkspace()

  const values = { ...form.getValues(), ...useWatch({ control: form.control }) }
  const hasStoredSecret = !!stored?.auth?.oauth2?.client_secret
  const noAddress = stored && unservableReason(stored)

  function handleSubmit(values: ServerFormValues) {
    const { server, kept } = formValuesToServer(values, stored)
    onSubmit(server, kept)
  }

  return (
    <Form {...form}>
      <form onSubmit={form.handleSubmit(handleSubmit)} className='space-y-6'>
        {stored && !stored.url && (
          <Alert variant='destructive'>
            <AlertTitle>
              The address and credentials cannot be read any more
            </AlertTitle>
            <AlertDescription>
              Enter the URL, the headers and the client secret again.
            </AlertDescription>
          </Alert>
        )}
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
            <FormField
              control={form.control}
              name='id'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>ID</FormLabel>
                  <FormControl>
                    <Input
                      placeholder='my-mcp-server'
                      {...field}
                      disabled={isEdit}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='name'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Name</FormLabel>
                  <FormControl>
                    <Input placeholder='My MCP Server' {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='transport'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Transport</FormLabel>
                  <Select onValueChange={field.onChange} value={field.value}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value='MCP_SERVER_TRANSPORT_STREAMABLE_HTTP'>
                        HTTP
                      </SelectItem>
                      <SelectItem value='MCP_SERVER_TRANSPORT_SSE'>
                        SSE
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </FormItem>
              )}
            />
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
            <FormField
              control={form.control}
              name='url'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>URL</FormLabel>
                  <FormControl>
                    <Input placeholder='https://...' {...field} />
                  </FormControl>
                  <FormDescription>
                    Everybody in the workspace can see it, so do not put a key
                    in it. Use a header instead.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name='auth_type'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Authentication</FormLabel>
                  <Select onValueChange={field.onChange} value={field.value}>
                    <FormControl>
                      <SelectTrigger>
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value='MCP_SERVER_AUTH_TYPE_NONE'>
                        None
                      </SelectItem>
                      <SelectItem value='MCP_SERVER_AUTH_TYPE_STATIC_HEADERS'>
                        Static headers
                      </SelectItem>
                      <SelectItem value='MCP_SERVER_AUTH_TYPE_OAUTH2'>
                        OAuth 2.0
                      </SelectItem>
                    </SelectContent>
                  </Select>
                  {hasStoredSecret && !usesClient(values) && (
                    <FormDescription className='text-warning-foreground'>
                      Saving this deletes the stored client secret.
                    </FormDescription>
                  )}
                </FormItem>
              )}
            />
            {values.auth_type === 'MCP_SERVER_AUTH_TYPE_OAUTH2' && (
              <div className='grid items-start gap-4 md:grid-cols-2'>
                <FormField
                  control={form.control}
                  name='oauth_registration_mode'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Client Registration</FormLabel>
                      <Select
                        onValueChange={field.onChange}
                        value={field.value}
                      >
                        <FormControl>
                          <SelectTrigger>
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value='preconfigured'>
                            Preconfigured client
                          </SelectItem>
                          <SelectItem value='dynamic'>
                            Dynamic registration
                          </SelectItem>
                        </SelectContent>
                      </Select>
                      <FormDescription>
                        Dynamic registration is used when the authorization
                        server advertises it.
                      </FormDescription>
                    </FormItem>
                  )}
                />
                {usesClient(values) && (
                  <>
                    <FormField
                      control={form.control}
                      name='oauth_client_id'
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>Client ID</FormLabel>
                          <FormControl>
                            <Input {...field} />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    {hasStoredSecret ? (
                      <StoredCredential
                        label='Client Secret'
                        editName='oauth_client_secret_edit'
                        valueName='oauth_client_secret'
                        reentry={secretReentry(values, stored)}
                        removeLabel='Clear'
                      />
                    ) : (
                      <FormField
                        control={form.control}
                        name='oauth_client_secret'
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>Client Secret</FormLabel>
                            <FormControl>
                              <Input
                                type='password'
                                autoComplete='new-password'
                                {...field}
                              />
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                    )}
                  </>
                )}
                <FormField
                  control={form.control}
                  name='oauth_scopes'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Scopes</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='read:tools offline_access'
                          {...field}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='oauth_resource'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Resource</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='Defaults to the MCP URL'
                          {...field}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='oauth_authorization_server_url'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Authorization Server</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='https://issuer.example.com'
                          {...field}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='oauth_resource_metadata_url'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Resource Metadata</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='https://mcp.example.com/.well-known/oauth-protected-resource'
                          {...field}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='oauth_authorization_url'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Authorization URL</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='https://issuer.example.com/authorize'
                          {...field}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name='oauth_token_url'
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>Token URL</FormLabel>
                      <FormControl>
                        <Input
                          placeholder='https://issuer.example.com/token'
                          {...field}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
              </div>
            )}
            <HeadersEditor stored={stored} />
            <FormField
              control={form.control}
              name='timeout_seconds'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Timeout Seconds</FormLabel>
                  <FormControl>
                    <Input type='number' min={0} {...field} />
                  </FormControl>
                  <FormDescription>
                    A tool call that takes longer is cut off, also when it comes
                    through the MCP Gateway. Empty sets no such limit; only
                    checking the server and listing its tools then get 5
                    seconds.
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>MCP Gateway</CardTitle>
            <CardDescription>
              MCP clients use this server through Butter with a key of their
              own, and every tool call is logged.
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            {stored && !noAddress && (
              <CopyField
                id='mcp-gateway-address'
                label='Gateway address'
                value={gatewayURL(selectedWorkspaceId, stored.id ?? '')}
              />
            )}
            {noAddress && (
              <p className='text-sm text-muted-foreground'>
                No gateway address. {noAddress}
              </p>
            )}
            <FormField
              control={form.control}
              name='gateway_log_retention_days'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Log retention in days</FormLabel>
                  <FormControl>
                    <Input
                      inputMode='numeric'
                      placeholder='30'
                      {...field}
                      disabled={!canManage}
                    />
                  </FormControl>
                  <FormDescription>
                    From 1 to 365, or empty for 30. A change applies to later
                    calls only.
                    {!canManage &&
                      !isLoadingRole &&
                      ' Only owners and admins of the workspace can change it.'}
                  </FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />
          </CardContent>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Tool Search</CardTitle>
            <CardDescription>
              Used by agents that have Tool Search turned on. These tools are
              offered to the model on the first turn; every other tool of this
              server is found with search_tools.
            </CardDescription>
          </CardHeader>
          <CardContent className='space-y-4'>
            <FormField
              control={form.control}
              name='eager_tools'
              render={({ field }) => (
                <FormItem>
                  <FormLabel>Eager tools</FormLabel>
                  <FormControl>
                    <Textarea
                      rows={4}
                      placeholder={'search\nread_page'}
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>
                    One tool name per line, as the server reports it (not the
                    renamed name used when two servers share a tool name). Leave
                    empty to load every tool on demand. Names the server does
                    not list, or that its tool filter excludes, are ignored. Has
                    no effect for agents without Tool Search.
                  </FormDescription>
                </FormItem>
              )}
            />
          </CardContent>
        </Card>

        <PageActions>
          <Button type='button' variant='outline' onClick={onCancel}>
            Cancel
          </Button>
          <Button type='submit' disabled={loading}>
            {loading ? 'Saving...' : submitLabel}
          </Button>
        </PageActions>
      </form>
    </Form>
  )
}
