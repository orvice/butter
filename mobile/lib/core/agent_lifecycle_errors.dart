import 'package:connectrpc/connect.dart';

import '../gen/agents/v1/agent_operation.pbenum.dart';
import 'quota_errors.dart';

/// Safe explanations for Agent lifecycle RPC failures.
String? describeAgentLifecycleFailure(Object failure) {
  final quota = describeQuotaFailure(failure);
  if (quota != null) return quota;
  if (failure is! ConnectException) return null;
  if (failure.code == Code.aborted) {
    return 'This Agent changed since it was read. Reload and compare before saving; nothing is automatically retried.';
  }
  if (failure.code == Code.failedPrecondition) {
    final message = failure.message;
    if (message.contains('agent is deleted')) {
      return 'This Agent is tombstoned. Restore it before changing its configuration.';
    }
    if (message.contains('agent is not deleted')) {
      return 'This Agent is not tombstoned; restore does not apply.';
    }
    if (message.contains('referenced by') ||
        message.contains('telegram destinations') ||
        message.contains('linear apps')) {
      return 'This Agent is still referenced elsewhere and cannot be removed yet. Update those references first.';
    }
    if (message.contains('orphan')) {
      return 'Other Agents still reference this one. Remove or reassign those references before deleting.';
    }
  }
  if (failure.code == Code.permissionDenied) {
    return 'You do not have permission for this Agent lifecycle action.';
  }
  return null;
}

String operationTypeLabel(AgentOperationType type) => switch (type) {
  AgentOperationType.AGENT_OPERATION_TYPE_DELETE => 'Delete (tombstone)',
  AgentOperationType.AGENT_OPERATION_TYPE_RESTORE => 'Restore',
  _ => 'Unknown operation',
};

String operationStatusLabel(AgentOperationStatus status) => switch (status) {
  AgentOperationStatus.AGENT_OPERATION_STATUS_PENDING => 'Pending',
  AgentOperationStatus.AGENT_OPERATION_STATUS_RUNNING => 'Running',
  AgentOperationStatus.AGENT_OPERATION_STATUS_SUCCEEDED => 'Succeeded',
  AgentOperationStatus.AGENT_OPERATION_STATUS_FAILED => 'Failed',
  _ => 'Unknown',
};

String operationStepStatusLabel(AgentOperationStepStatus status) =>
    switch (status) {
      AgentOperationStepStatus.AGENT_OPERATION_STEP_STATUS_PENDING => 'Pending',
      AgentOperationStepStatus.AGENT_OPERATION_STEP_STATUS_SUCCEEDED =>
        'Succeeded',
      AgentOperationStepStatus.AGENT_OPERATION_STEP_STATUS_FAILED => 'Failed',
      AgentOperationStepStatus.AGENT_OPERATION_STEP_STATUS_SKIPPED => 'Skipped',
      _ => 'Unknown',
    };

String operationStepLabel(AgentOperationStepKind kind) => switch (kind) {
  AgentOperationStepKind.AGENT_OPERATION_STEP_KIND_TOMBSTONE =>
    'Tombstone agent',
  AgentOperationStepKind.AGENT_OPERATION_STEP_KIND_RESTORE_DB =>
    'Restore database record',
  _ => 'Unknown step',
};
