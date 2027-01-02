import 'dart:async';

import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/agent_lifecycle_errors.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/agent_operation.pbenum.dart';
import 'agent_lifecycle_controller.dart';

Future<void> openAgentOperations(
  BuildContext context,
  ClientContext client,
) async {
  final lifecycle = client.agentLifecycle;
  if (lifecycle == null) return;
  unawaited(lifecycle.loadOperations());
  await openManagementPage(
    context,
    client,
    AgentOperationsPage(client: client),
  );
}

class AgentOperationsPage extends StatelessWidget {
  const AgentOperationsPage({super.key, required this.client});
  final ClientContext client;

  @override
  Widget build(BuildContext context) {
    final lifecycle = client.agentLifecycle;
    if (lifecycle == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: lifecycle,
      builder: (context, _) => Scaffold(
        appBar: AppBar(
          title: const Text('Agent operations'),
          actions: [
            IconButton(
              tooltip: 'Refresh',
              onPressed:
                  lifecycle.writing ||
                      lifecycle.operationsState == LifecycleLoad.loading
                  ? null
                  : lifecycle.loadOperations,
              icon: const Icon(Icons.refresh),
            ),
          ],
        ),
        body: SafeArea(
          bottom: false,
          child: RefreshIndicator(
            onRefresh: lifecycle.loadOperations,
            child: PageList(
              children: [
                const Note(
                  'Durable records of tombstoning and restoring Agents. '
                  'These are not Agent chat runs or Invocations.',
                ),
                if (lifecycle.unconfirmed)
                  Semantics(
                    liveRegion: true,
                    child: Note(
                      lifecycle.writeError ?? lifecycleUnconfirmed,
                      tone: Tone.attention,
                    ),
                  ),
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  children: [
                    for (final filter in <AgentOperationStatus?>[
                      null,
                      AgentOperationStatus.AGENT_OPERATION_STATUS_FAILED,
                      AgentOperationStatus.AGENT_OPERATION_STATUS_RUNNING,
                    ])
                      FilterChip(
                        label: Text(
                          filter == null ? 'All' : operationStatusLabel(filter),
                        ),
                        selected: lifecycle.operationsFilter == filter,
                        onSelected: lifecycle.writing
                            ? null
                            : (_) {
                                lifecycle.operationsFilter = filter;
                                unawaited(lifecycle.loadOperations());
                              },
                      ),
                  ],
                ),
                if (lifecycle.operationsState == LifecycleLoad.loading)
                  const LoadingLine(),
                if (lifecycle.operationsError != null)
                  ErrorLine(lifecycle.operationsError!),
                if (lifecycle.operationsState == LifecycleLoad.ready &&
                    lifecycle.operations.isEmpty)
                  const EmptyNote('No operations to show.'),
                CellGroup(
                  children: [
                    for (final op in lifecycle.operations)
                      Cell(
                        tone: operationTone(op.status),
                        title:
                            '${operationTypeLabel(op.type)} · ${op.agentId.isEmpty ? op.agentName : op.agentId}',
                        subtitle:
                            '${operationStatusLabel(op.status)} · ${op.id}',
                        subtitleLines: 3,
                        onTap: lifecycle.writing
                            ? null
                            : () => openOperationDetail(context, client, op.id),
                      ),
                  ],
                ),
                if (lifecycle.operationsNextPage.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 12),
                    child: OutlinedButton(
                      onPressed: lifecycle.writing
                          ? null
                          : () => lifecycle.loadOperations(more: true),
                      child: const Text('Load more'),
                    ),
                  ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

Tone operationTone(AgentOperationStatus status) => switch (status) {
  AgentOperationStatus.AGENT_OPERATION_STATUS_RUNNING => Tone.running,
  AgentOperationStatus.AGENT_OPERATION_STATUS_SUCCEEDED => Tone.success,
  AgentOperationStatus.AGENT_OPERATION_STATUS_FAILED => Tone.danger,
  _ => Tone.off,
};

Tone _stepTone(AgentOperationStepStatus status) => switch (status) {
  AgentOperationStepStatus.AGENT_OPERATION_STEP_STATUS_SUCCEEDED =>
    Tone.success,
  AgentOperationStepStatus.AGENT_OPERATION_STEP_STATUS_FAILED => Tone.danger,
  _ => Tone.off,
};

Future<void> openOperationDetail(
  BuildContext context,
  ClientContext client,
  String operationId,
) async {
  final lifecycle = client.agentLifecycle;
  if (lifecycle == null) return;
  unawaited(lifecycle.loadOperation(operationId));
  await openManagementPage(
    context,
    client,
    AgentOperationDetailPage(client: client, operationId: operationId),
  );
}

class AgentOperationDetailPage extends StatelessWidget {
  const AgentOperationDetailPage({
    super.key,
    required this.client,
    required this.operationId,
  });
  final ClientContext client;
  final String operationId;

  @override
  Widget build(BuildContext context) {
    final lifecycle = client.agentLifecycle;
    if (lifecycle == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: Listenable.merge([client, lifecycle]),
      builder: (context, _) {
        final op = lifecycle.operationDetail;
        return Scaffold(
          appBar: AppBar(title: const Text('Operation detail')),
          body: SafeArea(
            bottom: false,
            child: PageList(
              children: [
                if (lifecycle.detailState == LifecycleLoad.loading)
                  const LoadingLine(),
                if (lifecycle.detailError != null)
                  ErrorLine(lifecycle.detailError!),
                if (op != null) ...[
                  DetailHeader(
                    title: operationTypeLabel(op.type),
                    status: operationStatusLabel(op.status),
                    tone: operationTone(op.status),
                  ),
                  if (op.status ==
                          AgentOperationStatus.AGENT_OPERATION_STATUS_FAILED &&
                      client.canManageWorkspaceResources)
                    Padding(
                      padding: const EdgeInsets.only(top: 8),
                      child: FilledButton.icon(
                        onPressed: lifecycle.writing
                            ? null
                            : () => _retry(context, lifecycle, op.id),
                        icon: const Icon(Icons.refresh),
                        label: const Text('Retry lifecycle operation'),
                      ),
                    ),
                  CellGroup(
                    title: 'Operation',
                    children: [
                      FactCell(
                        'Agent',
                        op.agentId.isEmpty ? op.agentName : op.agentId,
                        mono: op.agentId.isNotEmpty,
                      ),
                      FactCell('Operation ID', op.id, mono: true),
                      if (op.error.isNotEmpty)
                        FactCell('Last error', op.error, tone: Tone.danger),
                    ],
                  ),
                  CellGroup(
                    title: 'Steps',
                    children: [
                      for (final step in op.steps)
                        Cell(
                          tone: _stepTone(step.status),
                          title: operationStepLabel(step.kind),
                          subtitle: [
                            operationStepStatusLabel(step.status),
                            if (step.error.isNotEmpty) step.error,
                          ].join(' · '),
                          // An error is read here or nowhere.
                          subtitleLines: 100,
                        ),
                    ],
                  ),
                ],
              ],
            ),
          ),
        );
      },
    );
  }

  Future<void> _retry(
    BuildContext context,
    AgentLifecycleController lifecycle,
    String id,
  ) async {
    final ok = await lifecycle.retryOperation(id);
    if (!context.mounted) return;
    if (!ok) {
      await _showFailure(context, 'The operation did not finish', lifecycle);
      return;
    }
    ScaffoldMessenger.of(
      context,
    ).showSnackBar(const SnackBar(content: Text('Operation retry finished.')));
  }
}

Future<bool> confirmDeleteAgent(
  BuildContext context,
  AgentLifecycleController lifecycle,
  String agentId,
  String label,
) async {
  final accepted = await showDialog<bool>(
    context: context,
    builder: (context) => AlertDialog(
      title: const Text('Tombstone Agent?'),
      content: Text(
        'Delete (tombstone) $label ($agentId)? The Agent ID stays reserved, and '
        'an owner or admin can restore the Agent.',
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context, false),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: () => Navigator.pop(context, true),
          child: const Text('Tombstone'),
        ),
      ],
    ),
  );
  if (accepted != true) return false;
  final ok = await lifecycle.deleteAgent(agentId, displayName: label);
  if (!ok && context.mounted) {
    await _showFailure(context, 'The Agent was not tombstoned', lifecycle);
  }
  return ok;
}

/// Says why a change to an Agent did not go through, or that it is unknown. A
/// dialog, because the reason can be long (what still uses the Agent) and has to
/// be read before the next step.
Future<void> _showFailure(
  BuildContext context,
  String title,
  AgentLifecycleController lifecycle,
) async {
  final reason = lifecycle.writeError;
  if (reason == null) return; // the sign-in ended, which says so itself
  await showDialog<void>(
    context: context,
    builder: (context) => AlertDialog(
      scrollable: true,
      title: Text(lifecycle.unconfirmed ? 'The outcome is not known' : title),
      content: SelectableText(reason),
      actions: [
        FilledButton(
          onPressed: () => Navigator.pop(context),
          child: const Text('Close'),
        ),
      ],
    ),
  );
}

Future<bool> confirmRestoreAgent(
  BuildContext context,
  AgentLifecycleController lifecycle,
  String agentId,
  String label,
) async {
  final accepted = await showDialog<bool>(
    context: context,
    builder: (context) => AlertDialog(
      title: const Text('Restore Agent?'),
      content: Text('Restore $label ($agentId) from its tombstone?'),
      actions: [
        TextButton(
          onPressed: () => Navigator.pop(context, false),
          child: const Text('Cancel'),
        ),
        FilledButton(
          onPressed: () => Navigator.pop(context, true),
          child: const Text('Restore'),
        ),
      ],
    ),
  );
  if (accepted != true) return false;
  final ok = await lifecycle.restoreAgent(agentId);
  if (!ok && context.mounted) {
    await _showFailure(context, 'The Agent was not restored', lifecycle);
  }
  return ok;
}
