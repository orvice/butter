import { useMutation, useQuery, useQueryClient, type QueryMeta } from '@tanstack/react-query'
import { Code, ConnectError } from '@connectrpc/connect'
import { create } from '@bufbuild/protobuf'
import { FieldMaskSchema } from '@bufbuild/protobuf/wkt'
import {
  type Automation,
  AutomationRunStatus,
  AutomationService,
  type AutomationRun,
  type AutomationStepRun,
} from '@/gen/agents/v1/automation_pb'
import { openQuestions } from '@/features/automations/open-questions'
import { isRunSettled } from '@/features/automations/run-status'
import { getSession, replySession } from './sessions'
import { makeClient } from './transport'

const client = makeClient(AutomationService)

const AUTOMATIONS_KEY = ['automations'] as const
const RUNS_KEY = ['automation-runs'] as const

/** True when an update lost a race with another writer (stale expected_version). */
export function isVersionConflict(err: unknown): boolean {
  return err instanceof ConnectError && err.code === Code.Aborted
}

export function useAutomations(options: { enabled?: boolean; meta?: QueryMeta } = {}) {
  return useQuery({
    ...options,
    queryKey: AUTOMATIONS_KEY,
    queryFn: async (): Promise<Automation[]> => (await client.listAutomations({})).automations,
  })
}

export function useAutomation(name: string) {
  return useQuery({
    queryKey: [...AUTOMATIONS_KEY, name],
    enabled: !!name,
    queryFn: async (): Promise<Automation> => {
      const res = await client.getAutomation({ name })
      if (!res.automation) throw new Error('automation not found')
      return res.automation
    },
  })
}

export function useCreateAutomation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (automation: Automation): Promise<Automation> => {
      const res = await client.createAutomation({ automation })
      if (!res.automation) throw new Error('create returned nothing')
      return res.automation
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: AUTOMATIONS_KEY }),
  })
}

export type UpdateAutomationInput = {
  /** Only the fields named in `paths` are applied; everything else is kept. */
  automation: Automation
  paths: readonly string[]
  /** The version the edit was based on; a changed version fails with ABORTED. */
  expectedVersion: string
}

export function useUpdateAutomation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ automation, paths, expectedVersion }: UpdateAutomationInput): Promise<Automation> => {
      const res = await client.updateAutomation({
        automation,
        expectedVersion,
        updateMask: create(FieldMaskSchema, { paths: [...paths] }),
      })
      if (!res.automation) throw new Error('update returned nothing')
      return res.automation
    },
    // Success and conflict both leave the cache stale: refetch so the next
    // edit starts from the version another writer saved.
    onSettled: (_data, _err, input) => {
      qc.invalidateQueries({ queryKey: AUTOMATIONS_KEY })
      qc.invalidateQueries({ queryKey: [...AUTOMATIONS_KEY, input.automation.name] })
    },
    onError: () => undefined, // the pages report it: a conflict needs words of their own
  })
}

export function useDeleteAutomation() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (name: string) => client.deleteAutomation({ name }),
    onSuccess: () => qc.invalidateQueries({ queryKey: AUTOMATIONS_KEY }),
  })
}

export function useRunAutomationNow() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async (name: string): Promise<AutomationRun> => {
      const res = await client.runAutomationNow({ name })
      if (!res.run) throw new Error('no run returned')
      return res.run
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: RUNS_KEY }),
  })
}

export function useAutomationRuns(
  automationName?: string,
  pageSize = 100,
  options: { enabled?: boolean; refetchInterval?: number; meta?: QueryMeta } = {}
) {
  return useQuery({
    queryKey: [...RUNS_KEY, { automationName: automationName ?? '', pageSize }],
    queryFn: async (): Promise<AutomationRun[]> =>
      (await client.listAutomationRuns({ automationName: automationName ?? '', pageSize, pageToken: '' })).runs,
    // Runs started elsewhere (schedule, MCP, mobile) show up without a reload.
    refetchInterval: 15_000,
    ...options,
  })
}

/** One run by id, polled until it settles. The same id the MCP and mobile show. */
export function useAutomationRun(id?: string) {
  return useQuery({
    queryKey: [...RUNS_KEY, 'one', id ?? ''],
    enabled: !!id,
    queryFn: async (): Promise<AutomationRun> => {
      const res = await client.getAutomationRun({ id: id ?? '' })
      if (!res.run) throw new Error('run not found')
      return res.run
    },
    refetchInterval: (query) => {
      const run = query.state.data
      // A run that waits goes on when somebody answers it, here or elsewhere.
      if (run?.status === AutomationRunStatus.WAITING_INPUT) return 15_000
      return run && isRunSettled(run.status) ? false : 2_000
    },
  })
}

/**
 * Answers the question that a run waits for. The server gives a reply to the
 * oldest open question, and would start a new turn on a session that is gone,
 * so what is open is read again first: questionId has to be the one still.
 */
export function useAnswerRun() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: async ({ run, questionId, answer }: { run: AutomationRun; questionId: string; answer: string }) => {
      const session = {
        app_name: run.sessionAppName,
        user_id: run.sessionUserId,
        session_id: run.sessionId,
      }
      const { session_detail } = await getSession(session)
      if (openQuestions(session_detail.events)[0]?.id !== questionId) {
        throw new Error('Somebody else answered this question in the meantime.')
      }
      await replySession({ ...session, agent_id: run.agentId, message: answer })
    },
    onError: () => undefined, // shown with the answer, which stays
    // A reply that failed can have been taken all the same.
    onSettled: () =>
      Promise.all([
        qc.invalidateQueries({ queryKey: RUNS_KEY }),
        qc.invalidateQueries({ queryKey: ['sessions'] }),
      ]),
  })
}

export function useAutomationStepRuns(runId?: string, live = false) {
  return useQuery({
    queryKey: [...RUNS_KEY, 'steps', runId ?? ''],
    enabled: !!runId,
    queryFn: async (): Promise<AutomationStepRun[]> =>
      (await client.listAutomationStepRuns({ runId: runId ?? '' })).stepRuns,
    refetchInterval: live ? 2_000 : false,
  })
}
