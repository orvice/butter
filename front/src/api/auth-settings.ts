import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AuthAdminService,
  type AuthSettings,
  type AuthSettingsSchema,
  type LoginProvider,
  type LoginProviderSchema,
} from '@/gen/agents/v1/auth_settings_pb'
import type { MessageInitShape } from '@bufbuild/protobuf'
import { makeClient } from './transport'

const client = makeClient(AuthAdminService)

const SETTINGS_KEY = ['auth-settings'] as const
const PROVIDERS_KEY = ['login-providers'] as const

/** What is set in the dashboard, and what applies where it has nothing. */
export type SignInSettings = { settings: AuthSettings; defaults: AuthSettings }

function complete(res: {
  settings?: AuthSettings
  defaults?: AuthSettings
}): SignInSettings {
  if (!res.settings || !res.defaults) throw new Error('settings unavailable')
  return { settings: res.settings, defaults: res.defaults }
}

export function useAuthSettings(enabled = true) {
  return useQuery({
    queryKey: SETTINGS_KEY,
    enabled,
    queryFn: async () => complete(await client.getAuthSettings({})),
  })
}

/** A field that is left out goes back to the configuration file. */
export function useUpdateAuthSettings() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (settings: MessageInitShape<typeof AuthSettingsSchema>) =>
      complete(await client.updateAuthSettings({ settings })),
    onSuccess: (saved) => qc.setQueryData(SETTINGS_KEY, saved),
  })
}

export function useLoginProviders(enabled = true) {
  return useQuery({
    queryKey: PROVIDERS_KEY,
    enabled,
    queryFn: async () => (await client.listLoginProviders({})).providers,
  })
}

function useProviderMutation<T>(
  mutate: (input: T) => Promise<{ provider?: LoginProvider }>
) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (input: T) => {
      const { provider } = await mutate(input)
      if (!provider) throw new Error('the server returned no provider')
      return provider
    },
    onSuccess: (saved) =>
      qc.setQueryData<LoginProvider[]>(PROVIDERS_KEY, (providers) =>
        providers?.map((p) => (p.name === saved.name ? saved : p))
      ),
  })
}

/** Without a clientSecret, the one in use stays. */
export function usePutLoginProvider() {
  return useProviderMutation(
    (input: {
      provider: MessageInitShape<typeof LoginProviderSchema>
      clientSecret?: string
    }) => client.putLoginProvider(input)
  )
}

/** Goes back to the configuration file, and returns what that has. */
export function useDeleteLoginProvider() {
  return useProviderMutation((name: string) =>
    client.deleteLoginProvider({ name })
  )
}
