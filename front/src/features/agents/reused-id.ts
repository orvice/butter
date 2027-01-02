import { toast } from 'sonner'

// toastReusedId tells that a new agent has the ID of one that was deleted for good,
// and so continues what is stored under it.
export function toastReusedId(agentId: string) {
  toast.warning('Agent created with the ID of a deleted agent', {
    description: `It continues the run history and memories of the earlier "${agentId}", and its content in Git if there is any.`,
    duration: 15_000,
  })
}
