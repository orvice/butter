import { gatewayURL } from './links'

interface ClientConfigInput {
  workspaceId: string
  serverIds: string[]
  secret: string
}

/**
 * Names the servers for a client's configuration. Claude Code accepts only
 * letters, digits, hyphens and underscores. The prefix keeps the names apart
 * from servers the client reaches directly, and from names it reserves.
 */
export function clientServerNames(serverIds: string[]): string[] {
  const names: string[] = []
  for (const id of serverIds) {
    const base = ['butter', ...(id.match(/\w+/g) ?? [])].join('-')
    let name = base
    for (let n = 2; names.includes(name); n++) name = `${base}-${n}`
    names.push(name)
  }
  return names
}

/** Quotes an argument for a shell. */
export function shellQuote(value: string): string {
  // cmd.exe knows only double quotes, but inside them other shells still
  // expand these characters.
  return /["$`\\!]/.test(value)
    ? `'${value.replace(/'/g, `'\\''`)}'`
    : `"${value}"`
}

/** The commands that add the servers to Claude Code, one per line. */
export function claudeCodeCommands(input: ClientConfigInput): string {
  const { workspaceId, serverIds, secret } = input
  const names = clientServerNames(serverIds)
  // --header takes every argument after it, so it comes last. With any header
  // but Authorization, Claude Code answers an expired key by offering a login,
  // which the gateway does not have.
  return serverIds
    .map((id, i) =>
      [
        'claude mcp add --transport http',
        names[i],
        shellQuote(gatewayURL(workspaceId, id)),
        '--header',
        shellQuote(`Authorization: Bearer ${secret}`),
      ].join(' ')
    )
    .join('\n')
}

/** The content of Cursor's mcp.json. */
export function cursorConfig(input: ClientConfigInput): string {
  const { workspaceId, serverIds, secret } = input
  const names = clientServerNames(serverIds)
  const mcpServers = Object.fromEntries(
    serverIds.map((id, i) => [
      names[i],
      {
        url: gatewayURL(workspaceId, id),
        headers: { Authorization: `Bearer ${secret}` },
      },
    ])
  )
  return JSON.stringify({ mcpServers }, null, 2)
}
