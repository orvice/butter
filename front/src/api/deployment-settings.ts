import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  DeploymentAdminService,
  type DeploymentSettings,
  type PublicAddress,
} from '@/gen/agents/v1/deployment_settings_pb'
import { makeClient } from './transport'

const client = makeClient(DeploymentAdminService)

export const DEPLOYMENT_SETTINGS_KEY = ['deployment-settings'] as const

/** What is set for the whole deployment, and the address in use per purpose. */
export type DeploymentAddresses = {
  settings: DeploymentSettings
  addresses: PublicAddress[]
}

function complete(res: {
  settings?: DeploymentSettings
  addresses: PublicAddress[]
}): DeploymentAddresses {
  if (!res.settings) throw new Error('settings unavailable')
  return { settings: res.settings, addresses: res.addresses }
}

export function useDeploymentAddresses(enabled = true) {
  return useQuery({
    queryKey: DEPLOYMENT_SETTINGS_KEY,
    enabled,
    queryFn: async () => complete(await client.getDeploymentSettings({})),
  })
}

export function useUpdateDeploymentSettings() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (settings: {
      publicBaseUrl: string
      dashboardBaseUrl: string
    }) => complete(await client.updateDeploymentSettings({ settings })),
    onSuccess: (saved) => {
      qc.setQueryData(DEPLOYMENT_SETTINGS_KEY, saved)
      // The callback and webhook URLs of every App and bot derive from these.
      void qc.invalidateQueries({
        predicate: (query) => query.queryKey[0] !== DEPLOYMENT_SETTINGS_KEY[0],
      })
    },
  })
}
