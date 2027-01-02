import 'dart:async';

import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/config_resource_controller.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/agent.pb.dart';
import '../../gen/agents/v1/bark.pb.dart';
import '../../gen/agents/v1/telegram.pb.dart';
import 'notify_group_controller.dart';
import 'notify_group_draft.dart';

Future<void> openNotifyGroups(
  BuildContext context,
  ClientContext client,
) async {
  final ng = client.notifyGroups;
  if (ng == null) return;
  unawaited(ng.load());
  await openManagementPage(
    context,
    client,
    NotifyGroupListPage(client: client),
  );
}

class NotifyGroupListPage extends StatelessWidget {
  const NotifyGroupListPage({super.key, required this.client});
  final ClientContext client;

  @override
  Widget build(BuildContext context) {
    final ng = client.notifyGroups;
    if (ng == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: ng,
      builder: (context, _) => ConfigScaffold(
        controller: ng,
        title: 'Notify Groups',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            onPressed: ng.listState == ConfigLoad.loading ? null : ng.load,
            icon: const Icon(Icons.refresh),
          ),
        ],
        child: RefreshIndicator(
          onRefresh: ng.load,
          child: PageList(
            children: [
              CellGroup(
                children: [
                  Cell(
                    key: const Key('add-notify-group'),
                    icon: Icons.add,
                    title: 'Add Notify Group',
                    onTap: ng.writing || ng.unconfirmed
                        ? null
                        : () => openManagementPage(
                            context,
                            client,
                            NotifyGroupFormPage(
                              client: client,
                              draft: NotifyGroupDraft.create(),
                            ),
                          ),
                  ),
                ],
              ),
              if (ng.listState == ConfigLoad.loading) const LoadingLine(),
              if (ng.listError != null) ErrorLine(ng.listError!),
              if (ng.listState == ConfigLoad.ready && ng.items.isEmpty)
                const EmptyNote('No Notify Groups in this Workspace.'),
              CellGroup(
                title: 'Groups',
                children: [
                  for (final g in ng.items)
                    Cell(
                      tone: g.enabled ? Tone.success : Tone.off,
                      title: g.name,
                      subtitle:
                          '${g.enabled ? 'Enabled' : 'Disabled'} · ${g.targets.length} target(s)',
                      onTap: () => openManagementPage(
                        context,
                        client,
                        NotifyGroupDetailPage(client: client, name: g.name),
                      ),
                    ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class NotifyGroupDetailPage extends StatefulWidget {
  const NotifyGroupDetailPage({
    super.key,
    required this.client,
    required this.name,
  });
  final ClientContext client;
  final String name;

  @override
  State<NotifyGroupDetailPage> createState() => _NotifyGroupDetailPageState();
}

class _NotifyGroupDetailPageState extends State<NotifyGroupDetailPage> {
  @override
  void initState() {
    super.initState();
    unawaited(widget.client.notifyGroups?.loadItem(widget.name));
  }

  Future<void> _delete(BuildContext context, NotifyGroupController ng) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Delete Notify Group?'),
        content: Text('Remove "${widget.name}"? This cannot be undone.'),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (ok != true || !context.mounted) return;
    if (await ng.delete(widget.name) && context.mounted) {
      Navigator.pop(context);
    }
  }

  @override
  Widget build(BuildContext context) {
    final ng = widget.client.notifyGroups;
    if (ng == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: ng,
      builder: (context, _) {
        final group = ng.item?.name == widget.name ? ng.item : null;
        final loading = ng.itemState == ConfigLoad.loading;
        return ConfigScaffold(
          controller: ng,
          title: 'Notify Group',
          child: group == null
              ? PageList(
                  children: [
                    if (loading) const LoadingLine(),
                    if (ng.itemError != null) ErrorLine(ng.itemError!),
                    TextButton(
                      onPressed: loading
                          ? null
                          : () => ng.loadItem(widget.name),
                      child: const Text('Load Notify Group'),
                    ),
                  ],
                )
              : _detail(context, ng, group),
        );
      },
    );
  }

  Widget _detail(
    BuildContext context,
    NotifyGroupController ng,
    NotifyGroup group,
  ) {
    final blocked = ng.writing || ng.unconfirmed;
    return PageList(
      children: [
        DetailHeader(
          title: group.name,
          status: group.enabled ? 'Enabled' : 'Disabled',
          tone: group.enabled ? Tone.success : Tone.off,
        ),
        const SizedBox(height: 8),
        FilledButton.icon(
          onPressed: blocked
              ? null
              : () => openManagementPage(
                  context,
                  widget.client,
                  NotifyGroupFormPage(
                    client: widget.client,
                    draft: NotifyGroupDraft.edit(group),
                  ),
                ),
          icon: const Icon(Icons.edit),
          label: const Text('Edit'),
        ),
        CellGroup(
          children: [
            SwitchListTile(
              title: const Text('Enabled'),
              value: group.enabled,
              onChanged: blocked ? null : (v) => ng.toggleEnabled(group, v),
            ),
          ],
        ),
        if (group.targets.isEmpty) const Note('This group has no targets.'),
        CellGroup(
          title: 'Targets',
          children: [
            for (final t in group.targets)
              Cell(
                tone: t.enabled ? Tone.success : Tone.off,
                title: t.name.isEmpty ? notifyTargetTypeLabel(t.type) : t.name,
                subtitle:
                    '${notifyTargetTypeLabel(t.type)} · ${t.enabled ? 'enabled' : 'disabled'}',
              ),
          ],
        ),
        CellGroup(
          children: [
            Cell(
              icon: Icons.delete_outline,
              title: 'Delete Notify Group',
              danger: true,
              onTap: blocked ? null : () => _delete(context, ng),
            ),
          ],
        ),
      ],
    );
  }
}

class NotifyGroupFormPage extends StatefulWidget {
  const NotifyGroupFormPage({
    super.key,
    required this.client,
    required this.draft,
  });
  final ClientContext client;
  final NotifyGroupDraft draft;

  @override
  State<NotifyGroupFormPage> createState() => _NotifyGroupFormPageState();
}

class _NotifyGroupFormPageState extends State<NotifyGroupFormPage> {
  late final NotifyGroupDraft _draft = widget.draft;

  @override
  void initState() {
    super.initState();
    unawaited(widget.client.notifyGroups?.loadReferences());
  }

  Future<void> _save() async {
    final err = _draft.validate();
    if (err != null) {
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(err)));
      return;
    }
    final ng = widget.client.notifyGroups;
    if (ng == null) return;
    final ok = _draft.isCreate
        ? await ng.create(_draft.build())
        : await ng.update(_draft.build());
    if (ok && mounted) Navigator.pop(context);
  }

  @override
  Widget build(BuildContext context) {
    final ng = widget.client.notifyGroups;
    if (ng == null) return const SizedBox.shrink();
    // The reference lists arrive after the first frame; rebuild when they do
    // so the Destination dropdowns fill in.
    return ListenableBuilder(
      listenable: ng,
      builder: (context, _) => ConfigScaffold(
        controller: ng,
        title: _draft.isCreate ? 'Add Notify Group' : 'Edit Notify Group',
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              FieldGroup(
                children: [
                  TextField(
                    decoration: const InputDecoration(labelText: 'Name'),
                    enabled: _draft.isCreate,
                    controller: TextEditingController(text: _draft.name)
                      ..selection = TextSelection.collapsed(
                        offset: _draft.name.length,
                      ),
                    onChanged: (v) => setState(() => _draft.name = v),
                  ),
                ],
              ),
              CellGroup(
                children: [
                  SwitchListTile(
                    title: const Text('Enabled'),
                    value: _draft.enabled,
                    onChanged: (v) => setState(() => _draft.enabled = v),
                  ),
                ],
              ),
              const SectionTitle('Targets'),
              if (ng.referenceError != null) ErrorLine(ng.referenceError!),
              for (final target in _draft.targets)
                Padding(
                  key: ObjectKey(target),
                  padding: const EdgeInsets.only(bottom: 12),
                  child: _TargetEditor(
                    draft: target,
                    destinations: ng.telegramDestinations,
                    barkDestinations: ng.barkDestinations,
                    onChanged: () => setState(() {}),
                    onRemove: () =>
                        setState(() => _draft.targets.remove(target)),
                  ),
                ),
              Align(
                alignment: Alignment.centerLeft,
                child: TextButton.icon(
                  onPressed: () =>
                      setState(() => _draft.targets.add(NotifyTargetDraft())),
                  icon: const Icon(Icons.add),
                  label: const Text('Add target'),
                ),
              ),
              const SizedBox(height: 24),
              FilledButton(
                onPressed: ng.writing ? null : _save,
                child: const Text('Save'),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _TargetEditor extends StatelessWidget {
  const _TargetEditor({
    required this.draft,
    required this.destinations,
    required this.barkDestinations,
    required this.onChanged,
    required this.onRemove,
  });
  final NotifyTargetDraft draft;
  final List<TelegramDestination> destinations;
  final List<BarkDestination> barkDestinations;
  final VoidCallback onChanged;
  final VoidCallback onRemove;

  @override
  Widget build(BuildContext context) {
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            for (final (i, field) in _fields().indexed) ...[
              if (i > 0) const SizedBox(height: 12),
              field,
            ],
          ],
        ),
      ),
    );
  }

  List<Widget> _fields() => [
    Row(
      children: [
        Expanded(
          child: DropdownButtonFormField<NotifyTargetType>(
            isExpanded: true,
            decoration: const InputDecoration(labelText: 'Type'),
            initialValue: draft.type,
            items: [
              for (final t in NotifyTargetType.values)
                if (t != NotifyTargetType.NOTIFY_TARGET_TYPE_UNSPECIFIED)
                  DropdownMenuItem(
                    value: t,
                    child: Text(notifyTargetTypeLabel(t)),
                  ),
            ],
            onChanged: (v) {
              if (v != null) {
                draft.type = v;
                onChanged();
              }
            },
          ),
        ),
        IconButton(
          tooltip: 'Remove target',
          onPressed: onRemove,
          icon: const Icon(Icons.delete_outline),
        ),
      ],
    ),
    TextField(
      decoration: const InputDecoration(labelText: 'Target name (optional)'),
      controller: TextEditingController(text: draft.name)
        ..selection = TextSelection.collapsed(offset: draft.name.length),
      onChanged: (v) {
        draft.name = v;
        onChanged();
      },
    ),
    if (draft.type == NotifyTargetType.NOTIFY_TARGET_TYPE_TELEGRAM)
      DropdownButtonFormField<String>(
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Telegram Destination'),
        initialValue: draft.telegramDestinationId.isEmpty
            ? null
            : draft.telegramDestinationId,
        items: [
          for (final d in destinations)
            DropdownMenuItem(
              value: d.id,
              child: Text(d.name.isEmpty ? d.key : d.name),
            ),
        ],
        onChanged: (v) {
          draft.telegramDestinationId = v ?? '';
          onChanged();
        },
      ),
    if (draft.type == NotifyTargetType.NOTIFY_TARGET_TYPE_LARK_WEBHOOK)
      TextField(
        key: const ValueKey('lark-url'),
        decoration: const InputDecoration(labelText: 'Lark webhook URL'),
        onChanged: (v) {
          draft.larkWebhookUrl = v;
          onChanged();
        },
      ),
    if (draft.type == NotifyTargetType.NOTIFY_TARGET_TYPE_DISCORD_WEBHOOK)
      TextField(
        key: const ValueKey('discord-url'),
        decoration: const InputDecoration(labelText: 'Discord webhook URL'),
        onChanged: (v) {
          draft.discordWebhookUrl = v;
          onChanged();
        },
      ),
    if (draft.type == NotifyTargetType.NOTIFY_TARGET_TYPE_BARK)
      ..._barkFields(),
  ];

  List<Widget> _barkFields() {
    Widget field(String label, String value, void Function(String) set) =>
        TextField(
          decoration: InputDecoration(labelText: label),
          controller: TextEditingController(text: value)
            ..selection = TextSelection.collapsed(offset: value.length),
          onChanged: (v) {
            set(v);
            onChanged();
          },
        );
    // A saved target may point at a Destination the list does not hold (still
    // loading, or deleted since). Keep it selectable so the dropdown never
    // asserts and the user sees what is bound.
    final known = {for (final d in barkDestinations) d.id};
    final bound = draft.barkDestinationId;
    return [
      DropdownButtonFormField<String>(
        isExpanded: true,
        key: ValueKey('bark-destination-${barkDestinations.length}-$bound'),
        decoration: const InputDecoration(labelText: 'Bark Destination'),
        initialValue: bound.isEmpty ? null : bound,
        items: [
          for (final d in barkDestinations)
            DropdownMenuItem(
              value: d.id,
              child: Text(
                '${d.name.isEmpty ? d.key : d.name}'
                '${d.outboundEnabled ? '' : ' (disabled)'}',
              ),
            ),
          if (bound.isNotEmpty && !known.contains(bound))
            DropdownMenuItem(value: bound, child: Text('Unknown ($bound)')),
        ],
        onChanged: (v) {
          draft.barkDestinationId = v ?? '';
          onChanged();
        },
      ),
      field('Group (optional)', draft.barkGroup, (v) => draft.barkGroup = v),
      DropdownButtonFormField<String>(
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Level'),
        initialValue: draft.barkLevel,
        items: [
          const DropdownMenuItem(value: '', child: Text('Default')),
          for (final l in barkLevels)
            DropdownMenuItem(value: l, child: Text(l)),
        ],
        onChanged: (v) {
          draft.barkLevel = v ?? '';
          onChanged();
        },
      ),
      field('Sound (optional)', draft.barkSound, (v) => draft.barkSound = v),
      field('Icon URL (optional)', draft.barkIcon, (v) => draft.barkIcon = v),
      field('Click URL (optional)', draft.barkUrl, (v) => draft.barkUrl = v),
    ];
  }
}
