import type { Ref } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import type {
  WorkStationAccount,
  WorkStationConnection,
} from '@/gen/agents/v1/workstation_pb'
import { UserRound, UserRoundCog } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { FormError } from './connection-parts'
import { FilterMenu } from './filters'
import { personId, personName, sourceName } from './labels'
import { ProviderIcon } from './parts'
import { useFacet } from './use-facet'
import type { Station } from './use-station'

/** The filter for the user's own work, and next to it who that is. */
export function MineFilter({
  active,
  onToggle,
  onEdit,
  ref,
}: {
  active: boolean
  onToggle: () => void
  onEdit: () => void
  ref: Ref<HTMLButtonElement>
}) {
  return (
    <div className='inline-flex'>
      <Button
        ref={ref}
        variant='outline'
        aria-pressed={active}
        className={cn(
          'px-3 font-normal',
          active && 'rounded-e-none border-e-0 bg-accent font-medium'
        )}
        onClick={onToggle}
      >
        <UserRound aria-hidden className='text-muted-foreground' />
        Assigned to me
      </Button>
      {active && (
        <Button
          variant='outline'
          size='icon'
          className='w-8 rounded-s-none border-s-0 bg-accent'
          aria-label='Your accounts'
          title='Your accounts'
          onClick={onEdit}
        >
          <UserRoundCog aria-hidden className='text-muted-foreground' />
        </Button>
      )}
    </div>
  )
}

/** Where the user says who they are at each source. */
export function AccountsDialog({
  station,
  accounts,
  connections,
  open,
  onOpenChange,
  doneLabel,
  onDone,
  onClosed,
}: {
  station: Station
  accounts: WorkStationAccount[]
  connections: WorkStationConnection[]
  open: boolean
  onOpenChange: (open: boolean) => void
  doneLabel: string
  onDone: () => void
  onClosed: () => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        onCloseAutoFocus={(event) => {
          event.preventDefault()
          onClosed()
        }}
      >
        <DialogHeader>
          <DialogTitle>Your accounts</DialogTitle>
          <DialogDescription>
            Choose who you are at each source. Only you can see this. It decides
            what “Assigned to me” shows, and nothing else.
          </DialogDescription>
        </DialogHeader>
        <ul className='divide-y'>
          {accounts.map((account) => (
            <AccountRow
              key={account.sourceId}
              station={station}
              account={account}
              names={connections
                .filter((c) => account.connectionIds.includes(c.id))
                .map((c) => c.name)}
            />
          ))}
        </ul>
        <DialogFooter>
          <Button onClick={onDone}>{doneLabel}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function AccountRow({
  station,
  account,
  names,
}: {
  station: Station
  account: WorkStationAccount
  names: string[]
}) {
  const queryClient = useQueryClient()
  const { menu } = useFacet(station, 'assignee', {
    kind: 'ALL',
    sourceId: account.sourceId,
  })
  const save = useMutation({
    // An assignee is "ID:name". Empty goes back to the GitHub sign-in, if any.
    mutationFn: (person: string) =>
      station.client.setMyAccount({
        sourceId: account.sourceId,
        externalId: personId(person),
        name: person && personName(person),
      }),
    // The list and its total mean somebody else now.
    onSuccess: () =>
      queryClient.invalidateQueries({ queryKey: station.prefix }),
    onError: () => undefined, // the row reports it
  })
  const source = sourceName(account)
  return (
    <li className='space-y-2 py-3'>
      <div className='flex flex-wrap items-center justify-between gap-x-4 gap-y-2'>
        <div className='min-w-0'>
          <p className='flex items-center gap-2 text-sm font-medium'>
            <ProviderIcon provider={account.provider} />
            {source}
          </p>
          <p className='text-xs text-muted-foreground'>{names.join(', ')}</p>
        </div>
        <FilterMenu
          {...menu}
          modal
          label={account.externalId ? 'You' : 'Choose yourself'}
          noun='people'
          clearLabel={`Forget your account at ${source}`}
          value={`${account.externalId}:${account.name}`}
          valueLabel={
            account.externalId
              ? account.automatic
                ? 'your GitHub sign-in'
                : account.name || account.externalId
              : undefined
          }
          onSelect={(person) => save.mutate(person)}
          onClear={account.automatic ? undefined : () => save.mutate('')}
        />
      </div>
      <FormError error={save.error} />
    </li>
  )
}
