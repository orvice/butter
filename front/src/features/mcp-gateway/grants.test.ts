import { MCPGatewayKeySchema } from '@/gen/agents/v1/mcp_gateway_pb'
import { create } from '@bufbuild/protobuf'
import { timestampFromMs } from '@bufbuild/protobuf/wkt'
import { describe, expect, it } from 'vitest'
import {
  addTyped,
  effectiveGrants,
  keyStatus,
  unservableReason,
} from './grants'

describe('unservableReason', () => {
  const transport = 'MCP_SERVER_TRANSPORT_STREAMABLE_HTTP' as const

  it('accepts a server over HTTP', () => {
    expect(unservableReason({ id: 'notion', transport })).toBe('')
  })

  it('names what is in the way', () => {
    expect(
      unservableReason({ id: 'old', transport: 'MCP_SERVER_TRANSPORT_SSE' })
    ).toContain('HTTP transport')
    expect(unservableReason({ id: 'a/b', transport })).toContain('slash')
    expect(unservableReason({ id: '', transport })).toContain('empty')
  })
})

describe('effectiveGrants', () => {
  it('leaves out what grants nothing', () => {
    expect(
      effectiveGrants([
        { serverId: 'a', allTools: false, tools: [] },
        { serverId: 'b', allTools: true, tools: ['x'] },
        { serverId: 'c', allTools: false, tools: ['y'] },
      ])
    ).toEqual([
      { serverId: 'b', allTools: true, tools: [] },
      { serverId: 'c', allTools: false, tools: ['y'] },
    ])
  })
})

describe('addTyped', () => {
  it('adds each name once', () => {
    expect(addTyped(['a'], ' b, a,, c ,b')).toEqual(['a', 'b', 'c'])
    expect(addTyped(['a'], ' , ')).toEqual(['a'])
  })
})

describe('keyStatus', () => {
  const key = (init = {}) => create(MCPGatewayKeySchema, init)

  it('tells active, expired and revoked keys apart', () => {
    const expiresAt = timestampFromMs(1000)
    expect(keyStatus(key())).toBe('active')
    expect(keyStatus(key({ expiresAt }), 999)).toBe('active')
    expect(keyStatus(key({ expiresAt }), 1000)).toBe('expired')
    expect(keyStatus(key({ expiresAt, revoked: true }), 1000)).toBe('revoked')
  })
})
