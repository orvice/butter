import { useId, useState, type KeyboardEvent } from 'react'
import type { MCPServer } from '@/types/api'
import { ConnectError } from '@connectrpc/connect'
import type { ServerGrant } from '@/api/mcp-gateway'
import { useMCPTools } from '@/api/mcp-servers'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { addTyped } from './grants'

interface ServerToolsProps {
  server: MCPServer
  grant: ServerGrant
  onChange: (grant: ServerGrant) => void
  /** Names of tools that were typed but not added yet. */
  typed: string
  onTypedChange: (typed: string) => void
}

/** Chooses tools of one server. Mounting it asks the server for its tools. */
export function ServerTools({
  server,
  grant,
  onChange,
  typed,
  onTypedChange,
}: ServerToolsProps) {
  const id = useId()
  return (
    <fieldset className='min-w-0 space-y-4'>
      <legend className='sr-only'>Tools of {server.name}</legend>
      <div>
        <label className='flex items-center gap-2 text-sm font-medium'>
          <input
            type='checkbox'
            className='size-4 shrink-0 accent-primary'
            aria-describedby={`${id}-all`}
            checked={grant.allTools}
            onChange={(event) =>
              onChange({ ...grant, allTools: event.target.checked })
            }
          />
          All tools
        </label>
        <p id={`${id}-all`} className='ps-6 text-xs text-muted-foreground'>
          Tools that are added to the server later are included.
        </p>
      </div>
      {!grant.allTools && (
        <ToolList
          server={server}
          chosen={grant.tools}
          onChange={(tools) => onChange({ ...grant, tools })}
          typed={typed}
          onTypedChange={onTypedChange}
        />
      )}
    </fieldset>
  )
}

interface ToolListProps {
  server: MCPServer
  chosen: string[]
  onChange: (tools: string[]) => void
  typed: string
  onTypedChange: (typed: string) => void
}

function ToolList({
  server,
  chosen,
  onChange,
  typed,
  onTypedChange,
}: ToolListProps) {
  const id = useId()
  const serverId = server.id ?? ''
  const { data, error, isLoading, isFetching, refetch } = useMCPTools(serverId)
  // A server that cannot be reached is an answer too, not an error.
  const failure = error
    ? ConnectError.from(error).rawMessage
    : data?.errors?.[serverId]

  // Names the server did not list. They stay in view when they are unticked.
  const [named, setNamed] = useState(chosen)
  const tools = new Map(data?.tools?.map((tool) => [tool.name, tool]))
  const names = [...new Set([...tools.keys(), ...named, ...chosen])]

  function toggle(name: string, on: boolean) {
    onChange(on ? [...chosen, name] : chosen.filter((tool) => tool !== name))
  }

  function add() {
    setNamed(addTyped(named, typed))
    onChange(addTyped(chosen, typed))
    onTypedChange('')
  }

  function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.key !== 'Enter') return
    event.preventDefault() // Enter would save the whole key.
    // 229 is the Enter with which an input method confirms its text in Safari.
    if (event.nativeEvent.isComposing || event.keyCode === 229) return
    add()
  }

  return (
    <div className='space-y-3'>
      {isLoading && (
        <div role='status' className='space-y-2'>
          <span className='text-xs text-muted-foreground'>
            Asking the server for its tools…
          </span>
          <Skeleton className='h-5' />
          <Skeleton className='h-5' />
        </div>
      )}
      {failure && (
        <div
          role='alert'
          className='space-y-2 rounded-md bg-warning-muted px-3 py-2 text-xs wrap-anywhere text-warning-foreground'
        >
          <p>
            The server’s tools could not be loaded, but you can type their names
            below. The error was: {failure}
          </p>
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={isFetching}
            onClick={() => void refetch()}
          >
            {isFetching ? 'Trying…' : 'Try again'}
          </Button>
        </div>
      )}
      {data && !failure && tools.size === 0 && (
        <p className='text-xs text-muted-foreground'>
          The server lists no tools.
        </p>
      )}
      {names.length > 0 && (
        <ul role='list' className='space-y-2'>
          {names.map((name) => {
            const tool = tools.get(name)
            return (
              <li key={name}>
                <label className='flex items-start gap-2 text-sm'>
                  <input
                    type='checkbox'
                    className='mt-0.5 size-4 shrink-0 accent-primary'
                    checked={chosen.includes(name)}
                    onChange={(event) => toggle(name, event.target.checked)}
                  />
                  <span className='min-w-0 font-mono wrap-anywhere'>
                    {name}
                  </span>
                </label>
                {tool && !tool.allowed && (
                  <p className='ps-6 text-xs text-warning-foreground'>
                    Turned off by the server’s tool filter.
                  </p>
                )}
                {tool?.description && (
                  <p className='line-clamp-2 ps-6 text-xs text-muted-foreground'>
                    {tool.description}
                  </p>
                )}
              </li>
            )
          })}
        </ul>
      )}
      <div className='space-y-1'>
        <Label htmlFor={`${id}-name`}>Add tools by name</Label>
        <div className='flex gap-2'>
          <Input
            id={`${id}-name`}
            ref={(input) =>
              // Saving must not drop a name that was typed but not added.
              input?.setCustomValidity(
                typed.trim() ? 'Add this tool first, or clear the field.' : ''
              )
            }
            value={typed}
            onChange={(event) => onTypedChange(event.target.value)}
            onKeyDown={handleKeyDown}
            aria-describedby={`${id}-hint`}
            autoComplete='off'
            autoCapitalize='none'
            autoCorrect='off'
            spellCheck={false}
            className='font-mono'
          />
          <Button
            type='button'
            variant='outline'
            disabled={!typed.trim()}
            onClick={add}
          >
            Add
          </Button>
        </div>
        <p id={`${id}-hint`} className='text-xs text-muted-foreground'>
          For tools that are not listed. Use the server’s own names, separated
          by commas.
        </p>
      </div>
    </div>
  )
}
