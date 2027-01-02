import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/agent.pb.dart';
import '../../gen/agents/v1/agent_service.pb.dart';
import '../chat/agent_avatar.dart';
import 'agent_draft.dart';
import 'agent_form.dart';
import 'agent_lifecycle_pages.dart';
import 'leaf_draft.dart';
import 'workflow_graph_view.dart';
export 'agent_form.dart' show AgentFormPage;

Future<void> openAgentDetail(
  BuildContext context,
  ClientContext client,
  String id,
) async {
  final scope = client.scope;
  await client.loadAgent(id);
  if (context.mounted && client.scope == scope && client.user != null) {
    await openManagementPage(
      context,
      client,
      AgentDetailPage(client: client, id: id),
    );
  }
}

Future<void> openAgentEditor(
  BuildContext context,
  ClientContext client, {
  String? id,
}) async {
  final scope = client.scope;
  if (id != null) {
    await client.loadAgent(id);
    if (client.scope != scope || client.error != null) return;
  }
  await client.prepareAgentEditor();
  if (!context.mounted || client.scope != scope || client.user == null) return;
  await openManagementPage(
    context,
    client,
    AgentFormPage(
      client: client,
      base: id == null ? null : client.managedAgent,
    ),
  );
}

String agentStatusLabel(Agent agent) => unknownEnum(agent, 26) == null
    ? agent.lifecycleStatus.name.replaceFirst('AGENT_LIFECYCLE_STATUS_', '')
    : 'Unknown lifecycle (${unknownEnum(agent, 26)})';

/// An enum's words, such as `Migration required` for `MIGRATION_REQUIRED`.
String _words(String name) => name.isEmpty
    ? name
    : name[0] + name.substring(1).toLowerCase().replaceAll('_', ' ');

/// The lifecycle and the runtime state of an Agent in one line.
String agentStateSummary(Agent agent, AgentRuntimeStatus? status) => [
  unknownEnum(agent, 26) == null
      ? _words(agentStatusLabel(agent))
      : agentStatusLabel(agent),
  if (status == null)
    'Runtime status unavailable'
  else ...[
    'Runtime ${status.state.name.replaceFirst('AGENT_RUNTIME_STATE_', '').toLowerCase()}',
    '${status.inFlight} in flight',
  ],
].join(' · ');

Tone agentStateTone(Agent agent, AgentRuntimeStatus? status) {
  if (unknownEnum(agent, 26) != null) return Tone.off;
  return switch (agent.lifecycleStatus) {
    AgentLifecycleStatus.AGENT_LIFECYCLE_STATUS_MIGRATION_REQUIRED =>
      Tone.attention,
    AgentLifecycleStatus.AGENT_LIFECYCLE_STATUS_DELETING => Tone.running,
    AgentLifecycleStatus.AGENT_LIFECYCLE_STATUS_DELETED => Tone.off,
    _ => switch (status?.state) {
      AgentRuntimeState.AGENT_RUNTIME_STATE_RUNNING => Tone.running,
      AgentRuntimeState.AGENT_RUNTIME_STATE_FAILED => Tone.danger,
      AgentRuntimeState.AGENT_RUNTIME_STATE_IDLE => Tone.success,
      _ => Tone.off,
    },
  };
}

class AgentDetailPage extends StatelessWidget {
  const AgentDetailPage({super.key, required this.client, required this.id});
  final ClientContext client;
  final String id;
  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: client,
    builder: (context, _) {
      final agent = client.managedAgent?.agentId == id
          ? client.managedAgent
          : null;
      return ManagementPage(
        client: client,
        title: 'Agent details',
        actions: [
          if (agent != null)
            IconButton(
              tooltip: 'Refresh',
              onPressed: client.busy ? null : () => client.loadAgent(id),
              icon: const Icon(Icons.refresh),
            ),
        ],
        child: agent == null
            ? PageList(
                children: [
                  TextButton(
                    onPressed: client.busy ? null : () => client.loadAgent(id),
                    child: const Text('Load Agent'),
                  ),
                ],
              )
            : _detail(context, agent),
      );
    },
  );

  Future<void> _tombstone(BuildContext context, String label) async {
    final ok = await confirmDeleteAgent(
      context,
      client.agentLifecycle!,
      id,
      label,
    );
    if (ok && context.mounted) Navigator.pop(context);
  }

  Future<void> _restore(BuildContext context, String label) async {
    final ok = await confirmRestoreAgent(
      context,
      client.agentLifecycle!,
      id,
      label,
    );
    if (ok && context.mounted) await client.loadAgent(id);
  }

  Widget _detail(BuildContext context, Agent agent) {
    final status = client.agentStatus;
    final name = agent.displayName.isEmpty ? agent.name : agent.displayName;
    return PageList(
      children: [
        DetailHeader(
          leading: AgentAvatar(
            name: name,
            icon: agentIconUri(agent),
            radius: 24,
          ),
          title: name,
          subtitle: agent.description,
          status: agentStateSummary(agent, status),
          tone: agentStateTone(agent, status),
        ),
        const SizedBox(height: 8),
        if (canEditAgent(agent))
          FilledButton.icon(
            onPressed: client.busy
                ? null
                : () => openAgentEditor(context, client, id: id),
            icon: const Icon(Icons.edit),
            label: const Text('Edit Agent'),
          )
        else
          const Note(
            'Editing this Agent type is not supported here. Use the Web dashboard; no configuration will be overwritten.',
          ),
        CellGroup(
          children: [
            FactCell('Agent ID', agent.agentId, mono: true),
            if (status?.hasLastRunAt() == true)
              FactCell(
                'Last run',
                '${status!.lastRunAt.toDateTime().toLocal()}',
              ),
          ],
        ),
        CellGroup(
          title: 'Behavior',
          children: [
            FactCell('Type', agentTypeLabel(agent)),
            if (isLLM(agent)) ...[
              _fact('Model', agent.config.model, mono: true),
              _fact('Instruction', agent.config.instruction),
              _fact('Global instruction', agent.config.globalInstruction),
              _fact('Output key', agent.config.outputKey, mono: true),
            ],
          ],
        ),
        if (agent.type == AgentType.AGENT_TYPE_WORKFLOW)
          ..._workflowDetail(agent.config.workflow),
        if (agent.type == AgentType.AGENT_TYPE_PI) _piDetail(agent.config.pi),
        if (agent.type == AgentType.AGENT_TYPE_CURSOR)
          _cursorDetail(agent.config.cursor),
        CellGroup(
          title: 'Child Agents',
          children: [
            for (final child in agent.childAgentIds)
              Cell(
                icon: Icons.smart_toy_outlined,
                title: child,
                onTap: client.busy
                    ? null
                    : () => openAgentDetail(context, client, child),
              ),
          ],
        ),
        CellGroup(
          title: 'Reached through',
          children: [
            for (final (interface, on) in [
              ('A2A', agent.enableA2a),
              ('OpenAI-compatible API', agent.enableOpenaiApi),
              ('AG-UI', agent.enableAgui),
            ])
              Cell(title: interface, value: on ? 'On' : 'Off'),
          ],
        ),
        CellGroup(
          title: 'Labels',
          children: [
            for (final entry in agent.labels.entries)
              _fact(entry.key, entry.value),
          ],
        ),
        CellGroup(
          title: 'Metadata',
          children: [
            // Metadata is editable in the form, but never dumped in status/errors.
            if (agent.metadata.isNotEmpty)
              FactCell('Keys', agent.metadata.keys.join('\n'), mono: true),
          ],
        ),
        CellGroup(
          children: [
            Cell(
              icon: Icons.history_toggle_off,
              title: 'Lifecycle operations',
              onTap: client.busy
                  ? null
                  : () => openAgentOperations(context, client),
            ),
          ],
        ),
        if (agent.lifecycleStatus !=
            AgentLifecycleStatus.AGENT_LIFECYCLE_STATUS_DELETED)
          CellGroup(
            children: [
              Cell(
                icon: Icons.delete_outline,
                title: 'Tombstone Agent',
                danger: true,
                onTap: client.busy || client.agentLifecycle == null
                    ? null
                    : () => _tombstone(context, name),
              ),
            ],
          )
        else if (client.canManageWorkspaceResources)
          CellGroup(
            children: [
              Cell(
                icon: Icons.restore,
                title: 'Restore Agent',
                chevron: false,
                onTap: client.busy || client.agentLifecycle == null
                    ? null
                    : () => _restore(context, name),
              ),
            ],
          ),
      ],
    );
  }
}

/// A value of the configuration, or that there is none.
Widget _fact(
  String label,
  String value, {
  bool mono = false,
  String none = 'Not set',
}) =>
    value.isEmpty ? FactCell(label, none) : FactCell(label, value, mono: mono);

/// The stored graph, drawn from the same model the editor changes, followed
/// by the same facts as text.
List<Widget> _workflowDetail(WorkflowConfig workflow) => [
  const SectionTitle('Workflow graph'),
  WorkflowGraphView(config: workflow),
  CellGroup(
    title: 'Nodes',
    children: [
      for (final node in workflow.nodes)
        ListTile(
          leading: Icon(workflowKindIcon(node)),
          title: SelectableText(node.name.isEmpty ? '(unnamed)' : node.name),
          subtitle: Text(
            [
              workflowKindLabel(node),
              if (node.agentId.isNotEmpty) 'Agent ${node.agentId}',
              if (node.parallelWorker) 'parallel worker',
              if (node.hasForm() && node.form.fields.isNotEmpty)
                'form with ${node.form.fields.length} field${node.form.fields.length == 1 ? '' : 's'}',
              if (node.timeoutSeconds > 0) 'timeout ${node.timeoutSeconds}s',
              if (node.hasRetry() && node.retry.maxAttempts > 1)
                'up to ${node.retry.maxAttempts} attempts',
            ].join(' · '),
          ),
        ),
    ],
  ),
  CellGroup(
    title: 'Edges',
    children: [
      for (final (i, edge) in workflow.edges.indexed)
        FactCell('Edge ${i + 1}', describeWorkflowEdge(edge)),
    ],
  ),
];

String _runLimitText(RunLimitMode mode, int seconds) => switch (mode) {
  RunLimitMode.serverDefault => 'Server default (1800 seconds)',
  RunLimitMode.unlimited => 'Unlimited',
  RunLimitMode.seconds => '$seconds seconds',
};

/// A Pi leaf's binding. Its instructions and tools live on the box.
Widget _piDetail(PiAgentConfig pi) => CellGroup(
  title: 'Pi',
  footer:
      'Instructions and tools are configured on the box (AGENTS.md and .pi).',
  children: [
    _fact('ButterBox ID', pi.butterboxId, mono: true),
    _fact('Working directory', pi.workingDir, mono: true, none: 'Box default'),
    _fact('Provider', pi.provider, none: 'pi default'),
    _fact('Model', pi.model, mono: true, none: 'pi default'),
    _fact('Thinking level', pi.thinkingLevel, none: 'Default'),
    FactCell(
      'Maximum run time',
      _runLimitText(piRunLimit(pi), pi.maxRunSeconds),
    ),
  ],
);

/// A Cursor leaf's binding. Its rules and tools live on the box.
Widget _cursorDetail(CursorAgentConfig cursor) => CellGroup(
  title: 'Cursor',
  footer:
      'Rules and tools are configured on the box (.cursor/rules and mcp.json).',
  children: [
    _fact('ButterBox ID', cursor.butterboxId, mono: true),
    _fact(
      'Working directory',
      cursor.workingDir,
      mono: true,
      none: 'Box default',
    ),
    _fact('Model', cursor.model, mono: true, none: 'Cursor default'),
    _fact('Mode', cursor.mode, none: 'Default (agent)'),
    FactCell(
      'Maximum run time',
      _runLimitText(cursorRunLimit(cursor), cursor.maxRunSeconds),
    ),
  ],
);
