import { useRef, useState, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import type {
  GetWorkspaceStorageResponse,
  SkillStorage,
} from '@/gen/agents/v1/quota_pb'
import { Trash2 } from 'lucide-react'
import { toast } from 'sonner'
import { useWorkspaceStorage } from '@/api/quotas'
import { useDeleteSkill } from '@/api/skills'
import { formatSize } from '@/lib/format-size'
import { useWorkspace } from '@/hooks/use-workspace'
import { useCanManageWorkspace } from '@/hooks/use-workspace-role'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { LoadError } from '@/components/load-error'

const size = (bytes: bigint | undefined) => formatSize(Number(bytes ?? 0n))

interface DetailsProps {
  summary: string
  children: (storage: GetWorkspaceStorageResponse) => ReactNode
}

/** Opens to what takes the storage, which is only read then. */
function Details({ summary, children }: DetailsProps) {
  const { selectedWorkspaceId } = useWorkspace()
  const [open, setOpen] = useState(false)
  const { data, error, isFetching, refetch } = useWorkspaceStorage(
    selectedWorkspaceId,
    open
  )
  return (
    <details
      className='text-sm'
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary className='w-fit cursor-pointer rounded-sm py-1 text-sm font-medium focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none'>
        {summary}
      </summary>
      <div className='space-y-5 pt-3'>
        {error && (
          <LoadError
            title='The sizes could not be loaded'
            error={error}
            isRetrying={isFetching}
            onRetry={() => void refetch()}
          />
        )}
        {!data && !error && <Skeleton className='h-24' />}
        {data && children(data)}
      </div>
    </details>
  )
}

interface SizeListProps {
  title: string
  empty: string
  children: ReactNode[]
}

function SizeList({ title, empty, children }: SizeListProps) {
  return (
    <section>
      <h3 className='text-xs font-medium text-muted-foreground'>{title}</h3>
      {children.length > 0 ? (
        <ul className='mt-1 divide-y'>{children}</ul>
      ) : (
        <p className='mt-1 text-muted-foreground'>{empty}</p>
      )}
    </section>
  )
}

interface SizeRowProps {
  name: ReactNode
  note?: ReactNode
  bytes: bigint
  action?: ReactNode
}

function SizeRow({ name, note, bytes, action }: SizeRowProps) {
  return (
    <li className='flex min-h-11 items-center gap-3 py-1.5'>
      <div className='min-w-0 flex-1'>
        <div className='wrap-anywhere'>{name}</div>
        {note && (
          <div className='truncate text-xs text-muted-foreground'>{note}</div>
        )}
      </div>
      <span className='shrink-0 text-muted-foreground tabular-nums'>
        {size(bytes)}
      </span>
      {action}
    </li>
  )
}

const PARTS = [
  ['Files', 'agentFiles'],
  ['Older versions', 'agentFileVersions'],
  ['Skills', 'skills'],
  ['Images', 'sessionImages'],
] as const

const LINK =
  'font-medium underline decoration-muted-foreground/40 underline-offset-4 hover:decoration-current'

/** What takes the storage, with links to where it can be deleted. */
export function StorageDetails() {
  const { canManage, isLoading } = useCanManageWorkspace()
  return (
    <Details summary='What takes the space'>
      {({ breakdown, sessions, fileSpaces }) => (
        <>
          <dl className='grid grid-cols-2 gap-3 sm:grid-cols-4'>
            {PARTS.map(([label, part]) => (
              <div key={part}>
                <dt className='text-xs text-muted-foreground'>{label}</dt>
                <dd className='font-medium tabular-nums'>
                  {size(breakdown?.[part])}
                </dd>
              </div>
            ))}
          </dl>
          <SizeList title='Largest file spaces' empty='No files yet.'>
            {fileSpaces.map((space) => (
              <SizeRow
                key={space.spaceId}
                name={
                  <Link
                    to='/agent-files'
                    search={{ space: space.spaceId }}
                    className={LINK}
                  >
                    {space.name || space.spaceId}
                  </Link>
                }
                note={
                  space.versionBytes > 0n &&
                  `${size(space.versionBytes)} of it in older versions`
                }
                bytes={space.bytes}
              />
            ))}
          </SizeList>
          <SizeList
            title={
              canManage || isLoading
                ? 'Sessions with the largest images'
                : 'Your sessions with the largest images'
            }
            empty='No images yet.'
          >
            {sessions.map((session) => (
              <SizeRow
                key={JSON.stringify([
                  session.appName,
                  session.userId,
                  session.sessionId,
                ])}
                name={
                  <Link
                    to='/sessions/detail'
                    search={{
                      app: session.appName,
                      user: session.userId,
                      sid: session.sessionId,
                    }}
                    className={LINK}
                  >
                    {session.title || session.sessionId}
                  </Link>
                }
                note={session.appName}
                bytes={session.bytes}
              />
            ))}
          </SizeList>
        </>
      )}
    </Details>
  )
}

/** The Skills with their sizes. There is no other page that lists them. */
export function SkillDetails() {
  const [deleting, setDeleting] = useState<string>()
  const returnFocusTo = useRef<HTMLElement | null>(null)
  const list = useRef<HTMLDivElement>(null)
  const deleteSkill = useDeleteSkill()

  function open(skill: SkillStorage, trigger: HTMLElement) {
    returnFocusTo.current = trigger
    setDeleting(skill.name)
  }

  return (
    <div ref={list}>
      <Details summary='All Skills'>
        {({ skills }) => (
          <SizeList title='Largest first' empty='No Skills yet.'>
            {skills.map((skill) => (
              <SizeRow
                key={skill.name}
                name={skill.name}
                bytes={skill.bytes}
                action={
                  <Button
                    variant='ghost'
                    size='icon'
                    aria-label={`Delete ${skill.name}`}
                    onClick={(event) => open(skill, event.currentTarget)}
                  >
                    <Trash2 />
                  </Button>
                }
              />
            ))}
          </SizeList>
        )}
      </Details>
      {deleting && (
        <ConfirmDialog
          open
          onOpenChange={(next) =>
            !next && !deleteSkill.isPending && setDeleting(undefined)
          }
          onCloseAutoFocus={(event) => {
            event.preventDefault()
            returnFocusTo.current?.focus()
          }}
          className='wrap-anywhere'
          title={`Delete ${deleting}?`}
          desc='This deletes the Skill with all its files. Agents that use it go on without it. It cannot be undone.'
          confirmText={deleteSkill.isPending ? 'Deleting…' : 'Delete Skill'}
          destructive
          isLoading={deleteSkill.isPending}
          handleConfirm={() =>
            deleteSkill.mutate(deleting, {
              onSuccess: () => {
                toast.success('Skill deleted')
                // Its button goes with it.
                returnFocusTo.current =
                  list.current?.querySelector('summary') ?? null
                setDeleting(undefined)
              },
            })
          }
        />
      )}
    </div>
  )
}
