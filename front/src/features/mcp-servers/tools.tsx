import { useState } from 'react'
import type { MCPTool } from '@/types/api'
import { ChevronDown } from 'lucide-react'
import { useMCPTools } from '@/api/mcp-servers'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { SearchField } from '@/components/butter/list-tools'
import { StatusBadge } from '@/components/butter/primitives'
import { Rows } from '@/components/butter/rows'

// The tools that the servers offer, by server. A server's tool filter keeps
// some of them from agents; those are marked.
export function ServerTools({
  nameOf,
}: {
  /** A server's name by its ID. */
  nameOf: (serverId: string) => string
}) {
  const { data } = useMCPTools()
  const [query, setQuery] = useState('')
  const tools = data?.tools ?? []
  const errors = Object.entries(data?.errors ?? {})
  if (tools.length === 0 && errors.length === 0) return null

  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  const byServer = new Map<string, MCPTool[]>()
  for (const tool of tools) {
    const name = tool.server_name || nameOf(tool.server_id ?? '')
    const text = `${tool.name} ${tool.description ?? ''} ${name}`.toLowerCase()
    if (!words.every((word) => text.includes(word))) continue
    byServer.set(name, [...(byServer.get(name) ?? []), tool])
  }

  return (
    <section className='mt-9'>
      <div className='mb-3 flex flex-wrap items-center justify-between gap-3'>
        <h2 className='text-sm font-semibold'>
          Tools{' '}
          <span className='font-normal text-muted-foreground tabular-nums'>
            {tools.length}
          </span>
        </h2>
        <SearchField
          value={query}
          onValueChange={setQuery}
          placeholder='Search tools'
        />
      </div>
      {words.length > 0 && byServer.size === 0 ? (
        <p className='py-12 text-center text-sm text-muted-foreground'>
          No tools match your search.
        </p>
      ) : (
        <Rows label='Tools by server'>
          {words.length === 0 &&
            errors.map(([id, error]) => (
              <li key={id} className='px-4 py-3'>
                <StatusBadge
                  status='failed'
                  label={`${nameOf(id)} did not list its tools`}
                  className='font-medium'
                />
                <p className='ms-5 mt-0.5 text-[0.8rem] wrap-anywhere text-muted-foreground'>
                  {error}
                </p>
              </li>
            ))}
          {[...byServer].map(([server, offered]) => (
            <li key={server}>
              <ServerToolGroup
                // A search shows what it found.
                key={String(words.length > 0)}
                server={server}
                tools={offered}
                defaultOpen={words.length > 0}
              />
            </li>
          ))}
        </Rows>
      )}
    </section>
  )
}

function ServerToolGroup({
  server,
  tools,
  defaultOpen,
}: {
  server: string
  tools: MCPTool[]
  defaultOpen: boolean
}) {
  const filtered = tools.filter((tool) => !tool.allowed).length
  return (
    <Collapsible defaultOpen={defaultOpen} className='group/tools'>
      <CollapsibleTrigger className='flex w-full items-center gap-3 px-4 py-3 text-start text-sm transition-colors outline-none hover:bg-muted/40 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset'>
        <span className='min-w-0 flex-1 truncate font-medium'>{server}</span>
        <span className='text-[0.8rem] text-muted-foreground tabular-nums'>
          {tools.length} {tools.length === 1 ? 'tool' : 'tools'}
          {filtered > 0 && `, ${filtered} filtered out`}
        </span>
        <ChevronDown className='size-4 shrink-0 text-muted-foreground transition-transform group-data-[state=open]/tools:rotate-180' />
      </CollapsibleTrigger>
      <CollapsibleContent>
        <ul className='pb-2'>
          {tools.map((tool) => (
            <li
              key={tool.name}
              className='flex items-baseline gap-4 px-4 py-1.5 text-[0.8rem]'
            >
              <div className='min-w-0 flex-1 md:flex md:items-baseline md:gap-4'>
                <p className='shrink-0 font-mono text-xs wrap-anywhere md:w-64'>
                  {tool.name}
                </p>
                <p className='truncate text-muted-foreground'>
                  {tool.description}
                </p>
              </div>
              {!tool.allowed && (
                <span className='shrink-0 text-xs text-muted-foreground'>
                  Filtered out
                </span>
              )}
            </li>
          ))}
        </ul>
      </CollapsibleContent>
    </Collapsible>
  )
}
