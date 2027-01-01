import { z } from 'zod'
import type {
  MCPServer,
  MCPServerAuthType,
  MCPServerTransport,
} from '@/types/api'
import type { KeptCredentials } from '@/api/mcp-servers'

export const NEW_SERVER_ID = /^[a-z0-9-]{1,64}$/
export const NEW_SERVER_ID_MESSAGE =
  'Use 1 to 64 lower-case letters, digits and hyphens.'

// What the server shows in place of a stored credential.
const MASK = '***'
const MASK_MESSAGE = '*** stands for a hidden value. Enter the value itself.'

const HEADER_NAME = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/

/** What a save does with a stored credential, which nobody can read back. */
export type CredentialEdit = 'keep' | 'replace' | 'remove'

const credentialEdit = z.enum(['keep', 'replace', 'remove'])

function isRetention(value: string): boolean {
  const days = value.trim()
  return (
    !days || (/^\d+$/.test(days) && Number(days) >= 1 && Number(days) <= 365)
  )
}

/** The form's rules. `stored` is the server being edited, if there is one. */
export function serverFormSchema(stored?: MCPServer) {
  return z
    .object({
      id: stored
        ? z.string()
        : z.string().regex(NEW_SERVER_ID, NEW_SERVER_ID_MESSAGE),
      name: z.string().min(1, 'Name is required'),
      transport: z.string(),
      url: z
        .string()
        .refine(
          (url) => parseURL(url),
          'Enter an address that starts with https:// or http://.'
        ),
      timeout_seconds: z
        .string()
        .regex(/^\d*$/, 'Timeout must be a non-negative integer'),
      gateway_log_retention_days: z
        .string()
        .refine(
          isRetention,
          'Enter a whole number from 1 to 365, or leave it empty.'
        ),
      eager_tools: z.string(),
      auth_type: z.string(),
      headers: z.array(
        z.object({
          name: z.string(),
          value: z.string(),
          /** Absent for a header that is not stored yet. */
          edit: credentialEdit.optional(),
        })
      ),
      oauth_registration_mode: z.string(),
      oauth_client_id: z.string(),
      oauth_client_secret: z.string(),
      /** Matters only while a secret is stored. */
      oauth_client_secret_edit: credentialEdit,
      oauth_scopes: z.string(),
      oauth_authorization_url: z.string(),
      oauth_token_url: z.string(),
      oauth_resource_metadata_url: z.string(),
      oauth_authorization_server_url: z.string(),
      oauth_resource: z.string(),
    })
    .superRefine((values, ctx) => {
      const fail = (message: string, ...path: (string | number)[]) =>
        ctx.addIssue({ code: 'custom', message, path })
      const checkValue = (value: string, ...path: (string | number)[]) => {
        if (!value.trim()) fail('Enter a value.', ...path)
        if (value.trim() === MASK) fail(MASK_MESSAGE, ...path)
      }

      const names = values.headers
        .filter((header) => header.edit !== 'remove')
        .map((header) => header.name.trim().toLowerCase())
      const reentry = headersReentry(values, stored)
      values.headers.forEach((header, i) => {
        const name = header.name.trim()
        if (header.edit) {
          if (effectiveEdit(header.edit, reentry) === 'replace') {
            checkValue(header.value, 'headers', i, 'value')
          }
          return
        }
        if (!name && !header.value) return // left out
        if (!HEADER_NAME.test(name)) {
          fail('Enter a valid header name.', 'headers', i, 'name')
        } else if (
          names.filter((other) => other === name.toLowerCase()).length > 1
        ) {
          fail('This header is listed twice.', 'headers', i, 'name')
        }
        checkValue(header.value, 'headers', i, 'value')
      })

      if (!usesClient(values)) return
      const edit = secretEdit(values, stored)
      if (edit === 'replace' || (!edit && values.oauth_client_secret)) {
        checkValue(values.oauth_client_secret, 'oauth_client_secret')
      }
      const hasSecret = edit
        ? edit !== 'remove'
        : !!values.oauth_client_secret.trim()
      if (hasSecret && !values.oauth_client_id.trim()) {
        fail('Enter the client ID the secret belongs to.', 'oauth_client_id')
      }
    })
}

export type ServerFormValues = z.infer<ReturnType<typeof serverFormSchema>>

export function serverToFormValues(server?: MCPServer): ServerFormValues {
  const oauth = server?.auth?.oauth2
  return {
    id: server?.id ?? '',
    name: server?.name ?? '',
    transport: server?.transport ?? 'MCP_SERVER_TRANSPORT_STREAMABLE_HTTP',
    url: server?.url ?? '',
    timeout_seconds: server?.timeout_seconds
      ? String(server.timeout_seconds)
      : '',
    gateway_log_retention_days: retentionText(server),
    eager_tools: server?.eager_tools?.join('\n') ?? '',
    auth_type: server
      ? authTypeFromServer(server)
      : 'MCP_SERVER_AUTH_TYPE_NONE',
    headers: Object.keys(server?.headers ?? {})
      .sort()
      .map((name) => ({ name, value: '', edit: 'keep' })),
    oauth_registration_mode:
      server && !oauth?.client_id ? 'dynamic' : 'preconfigured',
    oauth_client_id: oauth?.client_id ?? '',
    oauth_client_secret: '',
    oauth_client_secret_edit: 'keep',
    oauth_scopes: oauth?.scopes?.join(' ') ?? '',
    oauth_authorization_url: oauth?.authorization_url ?? '',
    oauth_token_url: oauth?.token_url ?? '',
    oauth_resource_metadata_url: oauth?.resource_metadata_url ?? '',
    oauth_authorization_server_url: oauth?.authorization_server_url ?? '',
    oauth_resource: oauth?.resource ?? '',
  }
}

/** What to save: the whole server, and the credentials that stay as stored. */
export function formValuesToServer(
  values: ServerFormValues,
  stored?: MCPServer
): { server: MCPServer; kept: KeptCredentials } {
  const headers: Record<string, string> = {}
  const keptHeaders: string[] = []
  const reentry = headersReentry(values, stored)
  for (const header of values.headers) {
    const edit = header.edit && effectiveEdit(header.edit, reentry)
    if (edit === 'keep') {
      keptHeaders.push(header.name)
    } else if (edit !== 'remove' && header.name.trim()) {
      headers[header.name.trim()] = header.value
    }
  }

  const timeout = Number(values.timeout_seconds || 0)
  const retention = values.gateway_log_retention_days.trim()
  return {
    server: {
      ...stored,
      id: values.id,
      name: values.name,
      transport: values.transport as MCPServerTransport,
      url: values.url.trim(),
      headers,
      timeout_seconds: timeout > 0 ? timeout : undefined,
      // Without the field the server keeps what it has.
      gateway_log_retention_days:
        retention === retentionText(stored) ? undefined : Number(retention),
      eager_tools: splitToolNames(values.eager_tools),
      auth: buildAuth(values, stored),
    },
    kept: {
      header_keys: keptHeaders,
      client_secret:
        usesClient(values) && secretEdit(values, stored) === 'keep',
    },
  }
}

/** Whether the server signs in as the OAuth client that the form names. */
export function usesClient(
  values: Pick<ServerFormValues, 'auth_type' | 'oauth_registration_mode'>
): boolean {
  return (
    values.auth_type === 'MCP_SERVER_AUTH_TYPE_OAUTH2' &&
    values.oauth_registration_mode === 'preconfigured'
  )
}

/**
 * What happens to a credential. One that cannot be kept has to be entered
 * again, unless it is removed.
 */
export function effectiveEdit(
  edit: CredentialEdit,
  reentry: string
): CredentialEdit {
  return edit === 'keep' && reentry ? 'replace' : edit
}

/** Why the stored headers have to be entered again, or '' if they can be kept. */
export function headersReentry(
  values: Pick<ServerFormValues, 'url'>,
  stored?: MCPServer
): string {
  return !moves(values.url, stored)
    ? ''
    : 'The stored value is only for the previous address. Enter it again, or remove it.'
}

type SecretScope = Pick<
  ServerFormValues,
  | 'url'
  | 'oauth_client_id'
  | 'oauth_authorization_url'
  | 'oauth_token_url'
  | 'oauth_resource_metadata_url'
  | 'oauth_authorization_server_url'
>

/** As headersReentry, for the client secret. */
export function secretReentry(values: SecretScope, stored?: MCPServer): string {
  const oauth = stored?.auth?.oauth2
  const same = (stored: string | undefined, value: string) =>
    (stored ?? '') === value.trim()
  if (!same(oauth?.client_id, values.oauth_client_id)) {
    return 'The stored secret belongs to the previous client ID. Enter the new one, or clear it.'
  }
  return !moves(values.url, stored) &&
    same(oauth?.authorization_url, values.oauth_authorization_url) &&
    same(oauth?.token_url, values.oauth_token_url) &&
    same(oauth?.resource_metadata_url, values.oauth_resource_metadata_url) &&
    same(oauth?.authorization_server_url, values.oauth_authorization_server_url)
    ? ''
    : 'The stored secret is only for the previous address and OAuth URLs. Enter it again, or clear it.'
}

// An address that is not one yet has an error of its own.
function moves(url: string, stored?: MCPServer): boolean {
  return !!parseURL(url) && !staysAt(stored?.url, url)
}

/** What happens to the stored client secret; undefined if there is none. */
function secretEdit(
  values: ServerFormValues,
  stored?: MCPServer
): CredentialEdit | undefined {
  if (!stored?.auth?.oauth2?.client_secret) return undefined
  return effectiveEdit(
    values.oauth_client_secret_edit,
    secretReentry(values, stored)
  )
}

function parseURL(value: string): URL | undefined {
  return /^https?:\/\//i.test(value.trim()) && URL.canParse(value.trim())
    ? new URL(value.trim())
    : undefined
}

/**
 * Whether credentials for one URL may be kept for the other, as the server
 * decides it: for the same host and port, and from http also to https.
 */
export function staysAt(from = '', to = ''): boolean {
  const a = parseURL(from)
  const b = parseURL(to)
  if (!a || !b || a.hostname !== b.hostname) return false
  const port = (url: URL) =>
    url.port || (url.protocol === 'https:' ? '443' : '80')
  if (a.protocol === b.protocol) return port(a) === port(b)
  return (
    a.protocol === 'http:' &&
    (port(a) === port(b) || (port(a) === '80' && port(b) === '443'))
  )
}

function retentionText(server?: MCPServer): string {
  return String(server?.gateway_log_retention_days || '')
}

function authTypeFromServer(server: MCPServer): MCPServerAuthType {
  if (
    server.auth?.type &&
    server.auth.type !== 'MCP_SERVER_AUTH_TYPE_UNSPECIFIED'
  ) {
    return server.auth.type
  }
  return server.headers && Object.keys(server.headers).length > 0
    ? 'MCP_SERVER_AUTH_TYPE_STATIC_HEADERS'
    : 'MCP_SERVER_AUTH_TYPE_NONE'
}

function buildAuth(
  values: ServerFormValues,
  stored?: MCPServer
): MCPServer['auth'] {
  const type = values.auth_type as MCPServerAuthType
  if (type !== 'MCP_SERVER_AUTH_TYPE_OAUTH2') return { type }
  const client = usesClient(values)
  const edit = secretEdit(values, stored)
  return {
    type,
    oauth2: {
      client_id: client ? clean(values.oauth_client_id) : undefined,
      client_secret:
        client && (!edit || edit === 'replace')
          ? clean(values.oauth_client_secret)
          : undefined,
      scopes: splitScopes(values.oauth_scopes),
      authorization_url: clean(values.oauth_authorization_url),
      token_url: clean(values.oauth_token_url),
      resource_metadata_url: clean(values.oauth_resource_metadata_url),
      authorization_server_url: clean(values.oauth_authorization_server_url),
      resource: clean(values.oauth_resource),
    },
  }
}

function splitToolNames(value: string): string[] | undefined {
  const names = [
    ...new Set(
      value
        .split(/[\r\n]+/)
        .map((name) => name.trim())
        .filter(Boolean)
    ),
  ]
  return names.length > 0 ? names : undefined
}

function splitScopes(value: string): string[] {
  return value.split(/[,\s]+/).filter(Boolean)
}

function clean(value: string): string | undefined {
  return value.trim() || undefined
}
