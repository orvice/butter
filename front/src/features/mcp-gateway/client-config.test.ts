import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  claudeCodeCommands,
  clientServerNames,
  cursorConfig,
  shellQuote,
} from './client-config'

beforeEach(() => {
  vi.stubGlobal('window', { location: { origin: 'https://butter.example' } })
})

describe('clientServerNames', () => {
  it('keeps to the characters Claude Code accepts', () => {
    expect(
      clientServerNames(['notion', 'My Server.v2', '飞书', '-x_y-'])
    ).toEqual(['butter-notion', 'butter-My-Server-v2', 'butter', 'butter-x_y'])
  })

  it('keeps the names distinct', () => {
    const names = clientServerNames(['a.b', 'a-b', 'a b', 'a-b-2', '飞', '书'])
    expect(names).toEqual([
      'butter-a-b',
      'butter-a-b-2',
      'butter-a-b-3',
      'butter-a-b-2-2',
      'butter',
      'butter-2',
    ])
  })
})

describe('shellQuote', () => {
  it('uses double quotes where they are safe', () => {
    expect(shellQuote("it's (a) *")).toBe(`"it's (a) *"`)
  })

  it('leaves nothing for a shell to expand', () => {
    expect(shellQuote('$(id)')).toBe(`'$(id)'`)
    expect(shellQuote("a!'b")).toBe(`'a!'\\''b'`)
  })
})

const input = {
  workspaceId: 'team 1',
  serverIds: ['notion', "odd!'id"],
  secret: 'sk-1',
}

describe('claudeCodeCommands', () => {
  it('has one command for each server', () => {
    expect(claudeCodeCommands(input).split('\n')).toEqual([
      'claude mcp add --transport http butter-notion "https://butter.example/api/workspaces/team%201/mcp-gateway/notion" --header "Authorization: Bearer sk-1"',
      `claude mcp add --transport http butter-odd-id 'https://butter.example/api/workspaces/team%201/mcp-gateway/odd!'\\''id' --header "Authorization: Bearer sk-1"`,
    ])
  })
})

describe('cursorConfig', () => {
  it('is an mcp.json with every server', () => {
    expect(JSON.parse(cursorConfig(input))).toEqual({
      mcpServers: {
        'butter-notion': {
          url: 'https://butter.example/api/workspaces/team%201/mcp-gateway/notion',
          headers: { Authorization: 'Bearer sk-1' },
        },
        'butter-odd-id': {
          url: "https://butter.example/api/workspaces/team%201/mcp-gateway/odd!'id",
          headers: { Authorization: 'Bearer sk-1' },
        },
      },
    })
  })
})
