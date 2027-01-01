import type { MCPServer } from '@/types/api'
import { describe, expect, it } from 'vitest'
import {
  formValuesToServer,
  secretReentry,
  serverFormSchema,
  serverToFormValues,
  staysAt,
  type ServerFormValues,
} from './form-state'

const stored: MCPServer = {
  id: 'Old.ID',
  name: 'Finance',
  transport: 'MCP_SERVER_TRANSPORT_STREAMABLE_HTTP',
  url: 'https://mcp.example.com/mcp',
  headers: { 'X-Team': '***', Authorization: '***' },
  tool_filter: ['search'],
  auth: {
    type: 'MCP_SERVER_AUTH_TYPE_OAUTH2',
    oauth2: {
      client_id: 'client',
      client_secret: '***',
      token_url: 'https://a.example/token',
    },
  },
}

const edited = (changes: Partial<ServerFormValues> = {}) => ({
  ...serverToFormValues(stored),
  ...changes,
})

function problems(values: ServerFormValues, server?: MCPServer) {
  const issues = serverFormSchema(server).safeParse(values).error?.issues ?? []
  return issues.map((issue) => `${issue.path.join('.')}: ${issue.message}`)
}

describe('staysAt', () => {
  // The cases of TestCovers in internal/netguard/address_test.go.
  it.each([
    ['https://a.example/mcp', 'https://a.example/other?x=1', true],
    ['https://a.example', 'https://A.example:443', true],
    ['http://a.example:8080', 'http://a.example:8080', true],
    ['http://a.example', 'https://a.example', true],
    ['http://a.example:8080', 'https://a.example:8080', true],
    ['https://a.example', 'http://a.example', false],
    ['https://a.example:8443', 'http://a.example:8443', false],
    ['http://a.example', 'https://a.example:8443', false],
    ['http://a.example:8080', 'https://a.example', false],
    ['https://a.example', 'https://a.example:8443', false],
    ['https://a.example', 'https://b.example', false],
    ['https://a.example', 'https://www.a.example', false],
    ['https://a.example', 'https://a.example.', false],
    ['https://a.example', '', false],
    ['', 'https://a.example', false],
    ['', '', false],
  ])('%s to %s: %s', (from, to, want) => {
    expect(staysAt(from, to)).toBe(want)
  })
})

describe('saving', () => {
  it('keeps every credential of a server that is left alone', () => {
    expect(problems(edited(), stored)).toEqual([])
    const { server, kept } = formValuesToServer(edited(), stored)
    expect(kept).toEqual({
      header_keys: ['Authorization', 'X-Team'],
      client_secret: true,
    })
    expect(server).toMatchObject({
      id: 'Old.ID',
      headers: {},
      tool_filter: ['search'],
    })
    expect(JSON.stringify(server)).not.toContain('***')
  })

  it('keeps no secret of a client the server no longer uses', () => {
    for (const changes of [
      { auth_type: 'MCP_SERVER_AUTH_TYPE_NONE' },
      { oauth_registration_mode: 'dynamic' },
    ]) {
      const { server, kept } = formValuesToServer(edited(changes), stored)
      expect(kept.client_secret).toBe(false)
      expect(JSON.stringify(server)).not.toContain('***')
    }
  })

  it('sends the retention only when it changed', () => {
    const days = (value: string, was?: number) => {
      const server = { ...stored, gateway_log_retention_days: was }
      return formValuesToServer(
        { ...serverToFormValues(server), gateway_log_retention_days: value },
        server
      ).server.gateway_log_retention_days
    }
    expect(
      serverToFormValues({ ...stored, gateway_log_retention_days: 0 })
        .gateway_log_retention_days
    ).toBe('')
    expect(days('')).toBeUndefined()
    expect(days('', 0)).toBeUndefined()
    expect(days('7', 7)).toBeUndefined()
    expect(days(' 90 ', 7)).toBe(90)
    expect(days('', 7)).toBe(0)
  })
})

describe('the rules', () => {
  it('checks the ID of a new server only', () => {
    const named = (id: string) =>
      problems(edited({ id, headers: [], auth_type: '' }))
    expect(named('my-server-2')).toEqual([])
    for (const id of ['', 'My-server', 'my.server', 'a/b', 'a'.repeat(65)]) {
      expect(named(id), id).toHaveLength(1)
    }
    expect(problems(edited(), stored)).toEqual([])
  })

  it('wants credentials again for another address', () => {
    expect(
      problems(edited({ url: 'https://other.example/mcp' }), stored)
    ).toEqual([
      'headers.0.value: Enter a value.',
      'headers.1.value: Enter a value.',
      'oauth_client_secret: Enter a value.',
    ])
    // An address that is not one yet is the only problem.
    expect(problems(edited({ url: 'https:/' }), stored)).toHaveLength(1)
  })

  it('wants the secret again when it would go somewhere else', () => {
    expect(secretReentry(edited(), stored)).toBe('')
    expect(
      secretReentry(
        edited({
          oauth_scopes: 'read',
          oauth_resource: 'https://x.example',
        }),
        stored
      )
    ).toBe('')
    for (const field of [
      'oauth_client_id',
      'oauth_authorization_url',
      'oauth_token_url',
      'oauth_resource_metadata_url',
      'oauth_authorization_server_url',
    ] as const) {
      const values = edited({ [field]: 'https://other.example' })
      expect(problems(values, stored), field).toEqual([
        'oauth_client_secret: Enter a value.',
      ])
      expect(formValuesToServer(values, stored).kept.client_secret).toBe(false)
    }
  })

  it('refuses the mask as a value', () => {
    const values = edited({
      headers: [
        { name: 'X-Team', value: ' *** ', edit: 'replace' },
        { name: 'X-New', value: '***' },
      ],
      oauth_client_secret: '***',
      oauth_client_secret_edit: 'replace',
    })
    expect(problems(values, stored).map((p) => p.split(':')[0])).toEqual([
      'headers.0.value',
      'headers.1.value',
      'oauth_client_secret',
    ])
  })

  it('ignores what was typed for a credential that is kept after all', () => {
    const values = edited({ oauth_client_secret: '***' })
    values.headers[0].value = '***'
    expect(problems(values, stored)).toEqual([])
    const { server } = formValuesToServer(values, stored)
    expect(JSON.stringify(server)).not.toContain('***')
  })

  it('checks the names of new headers', () => {
    const named = (...names: string[]) =>
      problems(
        edited({
          headers: [
            { name: 'X-Team', value: '', edit: 'keep' },
            { name: 'X-Old', value: '', edit: 'remove' },
            ...names.map((name) => ({ name, value: 'v' })),
          ],
        }),
        stored
      )
    expect(named('X-Old', 'X-New')).toEqual([])
    expect(named('x-team')).toHaveLength(1)
    expect(named('X-New', 'x-new')).toHaveLength(2)
    expect(named('')).toHaveLength(1)
    expect(named('Authorization:')).toHaveLength(1)
  })

  it('bounds the retention', () => {
    for (const [value, count] of [
      ['', 0],
      ['1', 0],
      ['365', 0],
      ['0', 1],
      ['366', 1],
      ['1.5', 1],
      ['ten', 1],
    ] as const) {
      expect(
        problems(edited({ gateway_log_retention_days: value }), stored),
        value
      ).toHaveLength(count)
    }
  })
})
