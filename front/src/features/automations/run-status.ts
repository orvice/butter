import type { RunStatus } from '@/components/butter/primitives'
import { AutomationRunStatus, AutomationStepRunStatus } from '@/gen/agents/v1/automation_pb'

export function automationRunStatus(status: AutomationRunStatus): RunStatus {
  switch (status) {
    case AutomationRunStatus.RUNNING:
      return 'running'
    case AutomationRunStatus.SUCCEEDED:
      return 'success'
    case AutomationRunStatus.FAILED:
    case AutomationRunStatus.CANCELLED:
      return 'failed'
    case AutomationRunStatus.WAITING_INPUT:
      return 'waiting'
    default:
      return 'never'
  }
}

export function stepRunStatus(status: AutomationStepRunStatus): RunStatus {
  switch (status) {
    case AutomationStepRunStatus.RUNNING:
      return 'running'
    case AutomationStepRunStatus.SUCCEEDED:
      return 'success'
    case AutomationStepRunStatus.FAILED:
    case AutomationStepRunStatus.CANCELLED:
      return 'failed'
    default:
      return 'never'
  }
}

export function isRunSettled(status: AutomationRunStatus): boolean {
  return status !== AutomationRunStatus.RUNNING && status !== AutomationRunStatus.UNSPECIFIED
}
