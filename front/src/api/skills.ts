import { useMutation, useQueryClient } from '@tanstack/react-query'
import { SkillService } from '@/gen/agents/v1/skill_pb'
import { makeClient } from './transport'

const client = makeClient(SkillService)

/** Deletes a Skill with its files. */
export function useDeleteSkill() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (name: string) => {
      await client.deleteSkill({ name })
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['quotas'] }),
  })
}
