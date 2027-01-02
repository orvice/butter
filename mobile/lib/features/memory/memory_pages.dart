import 'dart:async';

import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/workspace_memory.pb.dart';
import '../../gen/agents/v1/workspace_memory.pbenum.dart';
import 'memory_controller.dart';
import 'memory_draft.dart';
import 'segment_label.dart';

Future<void> openMemorySettings(
  BuildContext context,
  ClientContext client,
) async {
  final mem = client.memory;
  if (mem == null) return;
  await mem.loadConfig();
  if (!context.mounted) return;
  if (mem.configEnabled) {
    await mem.loadMemories();
  }
  if (!context.mounted) return;
  await openManagementPage(context, client, MemorySettingsPage(client: client));
}

class MemorySettingsPage extends StatefulWidget {
  const MemorySettingsPage({super.key, required this.client});
  final ClientContext client;

  @override
  State<MemorySettingsPage> createState() => _MemorySettingsPageState();
}

class _MemorySettingsPageState extends State<MemorySettingsPage> {
  late MemoryConfigDraft _draft;
  final _formKey = GlobalKey<FormState>();
  final _search = TextEditingController();
  WorkspaceMemoryScope _scope =
      WorkspaceMemoryScope.WORKSPACE_MEMORY_SCOPE_WORKSPACE;
  String _agentId = '';

  @override
  void initState() {
    super.initState();
    _draft = MemoryConfigDraft(base: widget.client.memory?.config);
  }

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  void _syncDraft(MemoryController mem) {
    _draft = MemoryConfigDraft(base: mem.config);
  }

  Future<void> _save(MemoryController mem) async {
    if (!_formKey.currentState!.validate()) return;
    if (_draft.keyAction == MemoryApiKeyAction.clear) {
      final ok = await showDialog<bool>(
        context: context,
        builder: (ctx) => AlertDialog(
          title: const Text('Clear stored API key?'),
          content: const Text(
            'The encrypted key is removed from Butter. Saving still updates the URL and enabled flag.',
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(ctx, false),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(ctx, true),
              child: const Text('Clear on save'),
            ),
          ],
        ),
      );
      if (ok != true) return;
    }
    if (await mem.saveConfig(_draft)) {
      _syncDraft(mem);
      if (mem.configEnabled) {
        unawaited(mem.loadMemories(scope: _scope, agentId: _agentId));
      }
    }
  }

  Future<void> _removeConnection(MemoryController mem) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Remove memory connection?'),
        content: const Text(
          'The mem0 URL and API key are removed from this Workspace. Agents with memory enabled keep running, without memory. Memories already stored on the mem0 server are not deleted.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Remove'),
          ),
        ],
      ),
    );
    if (ok == true) await mem.deleteConfig();
  }

  @override
  Widget build(BuildContext context) {
    final mem = widget.client.memory;
    if (mem == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: Listenable.merge([widget.client, mem]),
      builder: (context, _) {
        final canManage = widget.client.canManageWorkspaceResources;
        if (mem.config != null && _draft.baseUrl.isEmpty && !mem.writing) {
          _syncDraft(mem);
        }
        return Scaffold(
          appBar: AppBar(title: const Text('Memory')),
          body: SafeArea(
            bottom: false,
            child: Column(
              children: [
                // Over the list, so that it is seen wherever the button is that
                // did not work.
                if (mem.writeError case final error?)
                  Padding(
                    padding: const EdgeInsets.symmetric(horizontal: 16),
                    child: ErrorLine(error),
                  ),
                Expanded(
                  child: PageList(
                    children: [
                      const Note(
                        'Connect this Workspace to a self-hosted mem0 OSS server. The phone never talks to mem0 directly; Butter holds the API key.',
                      ),
                      if (!canManage)
                        const Note(
                          'Only workspace owners and admins can change these settings.',
                        ),
                      if (mem.configState == MemoryLoad.loading)
                        const LoadingLine(),
                      if (mem.configError != null) ErrorLine(mem.configError!),
                      _connectionForm(mem, canManage),
                      CellGroup(
                        children: [
                          Cell(
                            key: const Key('memory-test'),
                            icon: Icons.network_check,
                            title: mem.testing ? 'Testing…' : 'Test connection',
                            chevron: false,
                            enabled: mem.config != null,
                            onTap: mem.config == null || mem.testing
                                ? null
                                : () => mem.testConnection(),
                          ),
                        ],
                      ),
                      if (mem.testMessage != null)
                        Semantics(
                          liveRegion: true,
                          child: Note(
                            mem.testMessage!,
                            tone: mem.testOk == true
                                ? Tone.success
                                : Tone.danger,
                          ),
                        ),
                      // Before the memories, of which there can be hundreds.
                      CellGroup(
                        children: [
                          if (mem.config != null && canManage)
                            Cell(
                              key: const Key('memory-remove'),
                              icon: Icons.link_off,
                              title: 'Remove connection',
                              danger: true,
                              onTap: mem.writing
                                  ? null
                                  : () => _removeConnection(mem),
                            ),
                        ],
                      ),
                      if (mem.configEnabled)
                        _MemoriesPanel(
                          client: widget.client,
                          mem: mem,
                          scope: _scope,
                          agentId: _agentId,
                          search: _search,
                          onScopeChanged: (s) => setState(() => _scope = s),
                          onAgentChanged: (id) => setState(() => _agentId = id),
                        ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }

  Widget _connectionForm(MemoryController mem, bool canManage) => Form(
    key: _formKey,
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        FieldGroup(
          title: 'Connection',
          children: [
            TextFormField(
              key: const Key('memory-base-url'),
              initialValue: _draft.baseUrl,
              decoration: const InputDecoration(labelText: 'Base URL'),
              enabled: canManage && !mem.writing,
              onChanged: (v) => _draft.baseUrl = v,
              validator: (v) => validateMemoryBaseUrl(v ?? ''),
            ),
          ],
        ),
        CellGroup(
          children: [
            SwitchListTile(
              title: const Text('Enabled'),
              subtitle: const Text(
                'When off, memory-enabled agents run without memory. Saving while enabled checks the server first.',
              ),
              value: _draft.enabled,
              onChanged: canManage && !mem.writing
                  ? (v) => setState(() => _draft.enabled = v)
                  : null,
            ),
            Cell(
              title: _draft.credentialSet
                  ? 'API key: set (never shown)'
                  : 'API key: not set',
              subtitle: 'Write-only: keep, replace, or clear on save.',
              subtitleLines: 4,
            ),
          ],
        ),
        if (canManage) ...[
          const SectionTitle('API key on save'),
          SegmentedButton<MemoryApiKeyAction>(
            segments: const [
              ButtonSegment(
                value: MemoryApiKeyAction.keep,
                label: SegmentLabel('Keep'),
              ),
              ButtonSegment(
                value: MemoryApiKeyAction.replace,
                label: SegmentLabel('Replace'),
              ),
              ButtonSegment(
                value: MemoryApiKeyAction.clear,
                label: SegmentLabel('Clear'),
              ),
            ],
            selected: {_draft.keyAction},
            showSelectedIcon: false,
            onSelectionChanged: mem.writing
                ? null
                : (s) => setState(() => _draft.keyAction = s.first),
          ),
          if (_draft.keyAction == MemoryApiKeyAction.replace)
            Padding(
              padding: const EdgeInsets.only(top: 12),
              child: TextFormField(
                key: const Key('memory-api-key'),
                obscureText: true,
                autocorrect: false,
                decoration: InputDecoration(
                  labelText: _draft.credentialSet ? 'New API key' : 'API key',
                ),
                enabled: !mem.writing,
                onChanged: (v) => _draft.replacementKey = v,
              ),
            ),
        ],
        if (mem.saveWarning != null)
          Semantics(
            liveRegion: true,
            child: Note(mem.saveWarning!, tone: Tone.attention),
          ),
        if (canManage) ...[
          const SizedBox(height: 24),
          FilledButton(
            key: const Key('memory-save'),
            onPressed: mem.writing || mem.unconfirmed ? null : () => _save(mem),
            child: Text(mem.writing ? 'Saving…' : 'Save'),
          ),
        ],
      ],
    ),
  );
}

class _MemoriesPanel extends StatelessWidget {
  const _MemoriesPanel({
    required this.client,
    required this.mem,
    required this.scope,
    required this.agentId,
    required this.search,
    required this.onScopeChanged,
    required this.onAgentChanged,
  });

  final ClientContext client;
  final MemoryController mem;
  final WorkspaceMemoryScope scope;
  final String agentId;
  final TextEditingController search;
  final ValueChanged<WorkspaceMemoryScope> onScopeChanged;
  final ValueChanged<String> onAgentChanged;

  @override
  Widget build(BuildContext context) {
    final canDelete = client.canManageWorkspaceResources;
    final showPrincipal = client.canManageWorkspaceResources;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SectionTitle('Stored memories'),
        const Note(
          'Listed newest first (up to the server cap). Search reaches older entries. Deletes require owner or admin.',
        ),
        const SizedBox(height: 8),
        SegmentedButton<WorkspaceMemoryScope>(
          segments: const [
            ButtonSegment(
              value: WorkspaceMemoryScope.WORKSPACE_MEMORY_SCOPE_WORKSPACE,
              label: SegmentLabel('Workspace'),
            ),
            ButtonSegment(
              value: WorkspaceMemoryScope.WORKSPACE_MEMORY_SCOPE_AGENT,
              label: SegmentLabel('Agent'),
            ),
          ],
          selected: {scope},
          showSelectedIcon: false,
          onSelectionChanged: (s) {
            onScopeChanged(s.first);
            unawaited(mem.loadMemories(scope: s.first, agentId: agentId));
          },
        ),
        FieldGroup(
          children: [
            if (scope == WorkspaceMemoryScope.WORKSPACE_MEMORY_SCOPE_AGENT)
              DropdownMenu<String>(
                label: const Text('Agent ID'),
                expandedInsets: EdgeInsets.zero,
                initialSelection: agentId.isEmpty ? null : agentId,
                dropdownMenuEntries: [
                  for (final a in client.agentChoices)
                    DropdownMenuEntry(value: a.agentId, label: a.name),
                ],
                onSelected: (v) {
                  if (v != null) {
                    onAgentChanged(v);
                    unawaited(mem.loadMemories(scope: scope, agentId: v));
                  }
                },
              ),
            TextField(
              controller: search,
              decoration: InputDecoration(
                labelText: 'Search',
                suffixIcon: IconButton(
                  tooltip: 'Search',
                  onPressed: () => mem.loadMemories(
                    scope: scope,
                    agentId: agentId,
                    query: search.text,
                  ),
                  icon: const Icon(Icons.search),
                ),
              ),
              onSubmitted: (q) =>
                  mem.loadMemories(scope: scope, agentId: agentId, query: q),
            ),
          ],
        ),
        if (mem.memoriesTruncated)
          Note(
            'Showing the newest ${mem.memoriesLimit} memories; more exist on the server. Use search to find others.',
          ),
        if (mem.memoriesState == MemoryLoad.loading)
          const LoadingLine(label: 'Loading memories'),
        if (mem.memoriesError != null) ErrorLine(mem.memoriesError!),
        if (mem.memoriesState == MemoryLoad.ready && mem.memories.isEmpty)
          const EmptyNote('No memories found'),
        CellGroup(
          children: [
            // Not Cells: a memory is shown whole.
            for (final m in mem.memories)
              ListTile(
                title: Text(
                  m.memory,
                  style: Theme.of(context).textTheme.bodyMedium,
                ),
                subtitle: switch ([
                  if (m.agentId.isNotEmpty) 'Agent: ${m.agentId}',
                  if (m.channel.isNotEmpty) 'Channel: ${m.channel}',
                  if (showPrincipal && m.principal.isNotEmpty)
                    'Principal: ${m.principal}',
                  if (m.score > 0) 'Score: ${m.score.toStringAsFixed(2)}',
                ]) {
                  [] => null,
                  final facts => Text(facts.join(' · ')),
                },
                trailing: canDelete
                    ? IconButton(
                        key: Key('delete-memory-${m.id}'),
                        tooltip: 'Delete memory',
                        onPressed: mem.writing
                            ? null
                            : () async {
                                final ok = await showDialog<bool>(
                                  context: context,
                                  builder: (ctx) => AlertDialog(
                                    title: const Text('Delete this memory?'),
                                    content: Text(
                                      'Removes it from the mem0 server for this workspace. This cannot be undone.\n\n${m.memory}',
                                    ),
                                    actions: [
                                      TextButton(
                                        onPressed: () =>
                                            Navigator.pop(ctx, false),
                                        child: const Text('Cancel'),
                                      ),
                                      FilledButton(
                                        onPressed: () =>
                                            Navigator.pop(ctx, true),
                                        child: const Text('Delete'),
                                      ),
                                    ],
                                  ),
                                );
                                if (ok == true) await mem.deleteMemory(m.id);
                              },
                        icon: const Icon(Icons.delete_outline),
                      )
                    : null,
              ),
          ],
        ),
      ],
    );
  }
}
