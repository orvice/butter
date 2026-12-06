import 'dart:async';

import 'package:flutter/material.dart';
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart';

import '../../app/client_context.dart';
import '../../core/automation_errors.dart';
import '../../core/config_resource_controller.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/agent.pb.dart';
import '../../gen/agents/v1/automation.pb.dart';
import '../../gen/agents/v1/telegram.pb.dart';
import 'automation_controller.dart';
import 'automation_draft.dart';

Future<void> openAutomations(BuildContext context, ClientContext client) async {
  final auto = client.automations;
  if (auto == null) return;
  unawaited(auto.load());
  await openManagementPage(context, client, AutomationListPage(client: client));
}

String _formatTime(Timestamp? ts) {
  if (ts == null) return '—';
  return ts.toDateTime().toLocal().toString();
}

bool _isSettled(AutomationRunStatus s) =>
    s != AutomationRunStatus.AUTOMATION_RUN_STATUS_RUNNING &&
    s != AutomationRunStatus.AUTOMATION_RUN_STATUS_UNSPECIFIED;

/// One-line description of when and what an automation does, for list rows.
String automationSummary(Automation a) {
  final trigger = a.hasTrigger() ? a.trigger : AutomationTrigger();
  final when =
      trigger.type == AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_SCHEDULE
      ? 'Schedule ${trigger.schedule.schedule}'
      : automationTriggerLabel(trigger.type);
  final steps = a.steps.length == 1 ? '1 step' : '${a.steps.length} steps';
  return '$when · $steps${a.enabled ? '' : ' · disabled'}';
}

class AutomationListPage extends StatelessWidget {
  const AutomationListPage({super.key, required this.client});
  final ClientContext client;

  @override
  Widget build(BuildContext context) {
    final auto = client.automations;
    if (auto == null) return const SizedBox.shrink();
    return ConfigScaffold(
      controller: auto,
      title: 'Automations',
      child: ListenableBuilder(
        listenable: auto,
        builder: (context, _) => ListView(
          padding: const EdgeInsets.all(16),
          children: [
            Wrap(
              spacing: 12,
              children: [
                FilledButton.icon(
                  key: const Key('add-automation'),
                  onPressed: auto.writing || auto.unconfirmed
                      ? null
                      : () => openManagementPage(
                          context,
                          client,
                          AutomationFormPage(
                            client: client,
                            draft: AutomationDraft.create(),
                          ),
                        ),
                  icon: const Icon(Icons.add),
                  label: const Text('Add automation'),
                ),
                TextButton.icon(
                  onPressed: auto.listState == ConfigLoad.loading
                      ? null
                      : auto.load,
                  icon: const Icon(Icons.refresh),
                  label: const Text('Refresh'),
                ),
              ],
            ),
            if (auto.listState == ConfigLoad.loading)
              const LinearProgressIndicator(semanticsLabel: 'Loading'),
            if (auto.listError != null) Text(auto.listError!),
            if (auto.writeError != null) Text(auto.writeError!),
            for (final a in auto.items)
              ListTile(
                key: Key('automation-${a.name}'),
                title: Text(a.name),
                subtitle: Text(automationSummary(a)),
                trailing: Switch(
                  key: Key('automation-toggle-${a.name}'),
                  value: a.enabled,
                  onChanged: auto.writing || auto.unconfirmed
                      ? null
                      : (v) => auto.setEnabled(a, v),
                ),
                onTap: () => openManagementPage(
                  context,
                  client,
                  AutomationDetailPage(client: client, name: a.name),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class AutomationDetailPage extends StatefulWidget {
  const AutomationDetailPage({
    super.key,
    required this.client,
    required this.name,
  });
  final ClientContext client;
  final String name;

  @override
  State<AutomationDetailPage> createState() => _AutomationDetailPageState();
}

class _AutomationDetailPageState extends State<AutomationDetailPage> {
  @override
  void initState() {
    super.initState();
    final auto = widget.client.automations;
    unawaited(auto?.loadItem(widget.name));
    unawaited(auto?.loadRuns(widget.name));
    unawaited(auto?.loadReferences());
  }

  Future<void> _confirmRun(AutomationController auto) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Run automation now?'),
        content: const Text(
          'Starts one manual run on the server. If the connection drops, the run may still finish; refresh runs to see the outcome. This action is never retried automatically.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Run'),
          ),
        ],
      ),
    );
    if (ok != true) return;
    final started = await auto.runNow(widget.name);
    final run = auto.lastRun;
    if (started && run != null && mounted) {
      // Follow the very run the server started, by its id.
      await openManagementPage(
        context,
        widget.client,
        AutomationRunPage(
          client: widget.client,
          runId: run.id,
          automationName: widget.name,
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final auto = widget.client.automations;
    final item = auto?.item;
    if (auto == null || item == null) {
      return const Scaffold(body: Center(child: CircularProgressIndicator()));
    }
    final simple = AutomationDraft.edit(item).isSimpleEditable;
    return Scaffold(
      appBar: AppBar(title: Text(widget.name)),
      body: ListenableBuilder(
        listenable: auto,
        builder: (context, _) => ListView(
          padding: const EdgeInsets.all(16),
          children: [
            if (auto.runError != null)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Text(auto.runError!),
              ),
            if (auto.writeError != null)
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Text(auto.writeError!),
              ),
            SwitchListTile(
              title: const Text('Enabled'),
              value: item.enabled,
              onChanged: auto.writing || auto.unconfirmed
                  ? null
                  : (v) => auto.setEnabled(item, v),
            ),
            ListTile(
              title: const Text('Trigger'),
              subtitle: Text(automationSummary(item)),
            ),
            if (item.hasDelivery() &&
                item.delivery.type !=
                    AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_UNSPECIFIED)
              ListTile(
                title: const Text('Delivery'),
                subtitle: Text(
                  '${automationDeliveryTypeLabel(item.delivery.type)} · '
                  '${automationNotifyOnLabel(item.notifyOn)}',
                ),
              ),
            for (final step in item.steps)
              ListTile(
                dense: true,
                title: Text(step.name),
                subtitle: Text(automationStepTypeLabel(step.type)),
              ),
            FilledButton.icon(
              onPressed: auto.runBlocked || auto.unconfirmed || !item.enabled
                  ? null
                  : () => _confirmRun(auto),
              icon: auto.runSending
                  ? const SizedBox(
                      width: 16,
                      height: 16,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.play_arrow),
              label: const Text('Run now'),
            ),
            const SizedBox(height: 16),
            Text('Recent runs', style: Theme.of(context).textTheme.titleMedium),
            if (auto.runsLoadError != null) Text(auto.runsLoadError!),
            for (final run in auto.runs)
              ListTile(
                key: Key('run-${run.id}'),
                title: Text(automationRunStatusLabel(run.status)),
                subtitle: Text('${run.id} · ${_formatTime(run.startedAt)}'),
                onTap: () => openManagementPage(
                  context,
                  widget.client,
                  AutomationRunPage(
                    client: widget.client,
                    runId: run.id,
                    automationName: widget.name,
                  ),
                ),
              ),
            TextButton(
              onPressed: auto.writing || auto.unconfirmed
                  ? null
                  : () => openManagementPage(
                      context,
                      widget.client,
                      AutomationFormPage(
                        client: widget.client,
                        draft: AutomationDraft.edit(item),
                      ),
                    ),
              child: const Text('Edit automation'),
            ),
            if (!simple)
              const Padding(
                padding: EdgeInsets.only(top: 4),
                child: Text(
                  'This automation has settings the mobile form does not show '
                  '(such as conditions or a non-schedule trigger). They are '
                  'kept unchanged when you save.',
                ),
              ),
          ],
        ),
      ),
    );
  }
}

class AutomationRunPage extends StatefulWidget {
  const AutomationRunPage({
    super.key,
    required this.client,
    required this.runId,
    required this.automationName,
  });
  final ClientContext client;
  final String runId;
  final String automationName;

  @override
  State<AutomationRunPage> createState() => _AutomationRunPageState();
}

class _AutomationRunPageState extends State<AutomationRunPage> {
  final _replyController = TextEditingController();
  Timer? _poll;

  AutomationController? get _auto => widget.client.automations;

  @override
  void initState() {
    super.initState();
    _auto?.clearSelectedRun();
    unawaited(_refresh());
    _poll = Timer.periodic(const Duration(seconds: 2), (_) => _tick());
  }

  Future<void> _refresh() async {
    final auto = _auto;
    if (auto == null) return;
    await auto.loadRun(widget.runId);
    await auto.loadStepRuns(widget.runId);
  }

  void _tick() {
    final run = _auto?.selectedRun;
    if (run != null && _isSettled(run.status)) {
      _poll?.cancel();
      return;
    }
    unawaited(_refresh());
  }

  @override
  void dispose() {
    _poll?.cancel();
    _replyController.dispose();
    super.dispose();
  }

  Future<void> _reply(AutomationRun run) async {
    final auto = _auto;
    if (auto == null) return;
    final result = await auto.replyToRun(
      run: run,
      message: _replyController.text,
    );
    if (!mounted) return;
    final messenger = ScaffoldMessenger.of(context);
    if (result.error != null) {
      messenger.showSnackBar(SnackBar(content: Text(result.error!)));
    } else if (result.unconfirmed) {
      messenger.showSnackBar(
        const SnackBar(
          content: Text('Reply not confirmed. Refresh before sending again.'),
        ),
      );
    } else {
      _replyController.clear();
      _poll?.cancel();
      _poll = Timer.periodic(const Duration(seconds: 2), (_) => _tick());
      unawaited(_refresh());
    }
  }

  @override
  Widget build(BuildContext context) {
    final auto = _auto;
    return Scaffold(
      appBar: AppBar(title: Text('Run ${widget.runId}')),
      body: auto == null
          ? const Center(child: CircularProgressIndicator())
          : ListenableBuilder(
              listenable: auto,
              builder: (context, _) {
                final run = auto.selectedRun;
                final waiting =
                    run != null &&
                    run.status ==
                        AutomationRunStatus.AUTOMATION_RUN_STATUS_WAITING_INPUT;
                return ListView(
                  padding: const EdgeInsets.all(16),
                  children: [
                    if (auto.selectedRunError != null)
                      Text(auto.selectedRunError!),
                    if (run == null && auto.selectedRunError == null)
                      const LinearProgressIndicator(semanticsLabel: 'Loading'),
                    if (run != null) ...[
                      ListTile(
                        title: const Text('Status'),
                        subtitle: Text(
                          automationRunStatusLabel(run.status),
                          key: const Key('run-status'),
                        ),
                      ),
                      ListTile(
                        title: const Text('Started'),
                        subtitle: Text(_formatTime(run.startedAt)),
                      ),
                      if (run.hasFinishedAt())
                        ListTile(
                          title: const Text('Finished'),
                          subtitle: Text(_formatTime(run.finishedAt)),
                        ),
                      if (run.error.isNotEmpty)
                        ListTile(
                          title: const Text('Error'),
                          subtitle: Text(run.error),
                        ),
                    ],
                    if (auto.stepError != null) Text(auto.stepError!),
                    for (final step in auto.stepRuns)
                      ListTile(
                        title: Text('${step.order}. ${step.stepName}'),
                        subtitle: Text(
                          '${automationStepRunStatusLabel(step.status)}'
                          '${step.attemptCount > 1 ? ' · ${step.attemptCount} attempts' : ''}'
                          '${step.truncated ? ' · output truncated' : ''}',
                        ),
                        isThreeLine:
                            step.error.isNotEmpty || step.outputJson.isNotEmpty,
                        trailing: step.error.isNotEmpty
                            ? const Icon(Icons.error_outline)
                            : null,
                        onTap: () => showDialog<void>(
                          context: context,
                          builder: (ctx) => AlertDialog(
                            title: Text(step.stepName),
                            content: SingleChildScrollView(
                              child: Column(
                                crossAxisAlignment: CrossAxisAlignment.start,
                                children: [
                                  if (step.error.isNotEmpty)
                                    Text('Error: ${step.error}'),
                                  if (step.outputJson.isNotEmpty)
                                    Text('Output: ${step.outputJson}'),
                                ],
                              ),
                            ),
                            actions: [
                              TextButton(
                                onPressed: () => Navigator.pop(ctx),
                                child: const Text('Close'),
                              ),
                            ],
                          ),
                        ),
                      ),
                    if (waiting) ...[
                      const Divider(),
                      Text(
                        'Waiting for human input',
                        style: Theme.of(context).textTheme.titleMedium,
                      ),
                      ListTile(
                        title: const Text('Session'),
                        subtitle: Text(
                          '${run.sessionAppName} / ${run.sessionUserId} / ${run.sessionId}',
                        ),
                      ),
                      TextField(
                        key: const Key('run-reply'),
                        controller: _replyController,
                        decoration: const InputDecoration(
                          labelText: 'Reply',
                          hintText: 'Answer the workflow question',
                        ),
                        minLines: 2,
                        maxLines: 6,
                      ),
                      FilledButton(
                        key: const Key('run-reply-send'),
                        onPressed: () => _reply(run),
                        child: const Text('Send reply'),
                      ),
                      const Padding(
                        padding: EdgeInsets.only(top: 8),
                        child: Text(
                          'Reply through the authorized session (ReplySession), not through Telegram or Chat threads.',
                        ),
                      ),
                    ],
                  ],
                );
              },
            ),
    );
  }
}

class AutomationFormPage extends StatefulWidget {
  const AutomationFormPage({
    super.key,
    required this.client,
    required this.draft,
  });
  final ClientContext client;
  final AutomationDraft draft;

  @override
  State<AutomationFormPage> createState() => _AutomationFormPageState();
}

class _AutomationFormPageState extends State<AutomationFormPage> {
  late final AutomationDraft _draft = widget.draft;

  @override
  void initState() {
    super.initState();
    unawaited(widget.client.automations?.loadReferences());
  }

  Future<void> _save() async {
    final err = _draft.validate();
    if (err != null) {
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(err)));
      return;
    }
    final auto = widget.client.automations;
    if (auto == null) return;
    final ok = _draft.isCreate
        ? await auto.create(_draft.build())
        : await auto.update(_draft.build());
    if (ok && mounted) {
      Navigator.pop(context);
    } else if (mounted && auto.writeError != null) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(auto.writeError!)));
    }
  }

  @override
  Widget build(BuildContext context) {
    final auto = widget.client.automations;
    final agents = widget.client.agents;
    final notifyGroups = auto?.notifyGroups ?? const <NotifyGroup>[];
    final destinations =
        auto?.telegramDestinations ?? const <TelegramDestination>[];
    return Scaffold(
      appBar: AppBar(
        title: Text(_draft.isCreate ? 'Add automation' : 'Edit automation'),
        actions: [
          TextButton(
            onPressed: auto?.writing == true ? null : _save,
            child: const Text('Save'),
          ),
        ],
      ),
      body: ListView(
        padding: const EdgeInsets.all(16),
        children: [
          TextFormField(
            decoration: const InputDecoration(labelText: 'Name'),
            enabled: _draft.isCreate,
            initialValue: _draft.name,
            onChanged: (v) => setState(() => _draft.name = v),
          ),
          SwitchListTile(
            title: const Text('Enabled'),
            value: _draft.enabled,
            onChanged: (v) => setState(() => _draft.enabled = v),
          ),
          DropdownButtonFormField<AutomationTriggerType>(
            decoration: const InputDecoration(labelText: 'Trigger'),
            initialValue: _draft.triggerType,
            items: [
              for (final t in AutomationTriggerType.values)
                if (t !=
                    AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_UNSPECIFIED)
                  DropdownMenuItem(
                    value: t,
                    enabled: automationTriggerUsable(t),
                    child: Text(automationTriggerLabel(t)),
                  ),
            ],
            onChanged: (v) {
              if (v != null && automationTriggerUsable(v)) {
                setState(() => _draft.triggerType = v);
              }
            },
          ),
          if (_draft.triggerType ==
              AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_SCHEDULE) ...[
            TextFormField(
              decoration: const InputDecoration(labelText: 'Schedule'),
              initialValue: _draft.schedule,
              onChanged: (v) => setState(() => _draft.schedule = v),
            ),
            TextFormField(
              decoration: const InputDecoration(
                labelText: 'Timezone',
                helperText: 'IANA name, or empty for UTC',
              ),
              initialValue: _draft.timezone,
              onChanged: (v) => setState(() => _draft.timezone = v),
            ),
          ],
          Row(
            mainAxisAlignment: MainAxisAlignment.spaceBetween,
            children: [
              Text('Steps', style: Theme.of(context).textTheme.titleMedium),
              TextButton.icon(
                onPressed: () => setState(() => _draft.steps.add(StepDraft())),
                icon: const Icon(Icons.add),
                label: const Text('Add step'),
              ),
            ],
          ),
          for (var i = 0; i < _draft.steps.length; i++)
            _StepEditor(
              key: ObjectKey(_draft.steps[i]),
              draft: _draft.steps[i],
              agents: agents,
              notifyGroups: notifyGroups,
              onChanged: () => setState(() {}),
              onRemove: () => setState(() => _draft.steps.removeAt(i)),
            ),
          const SizedBox(height: 8),
          Text('Delivery', style: Theme.of(context).textTheme.titleMedium),
          DropdownButtonFormField<AutomationDeliveryType>(
            key: const Key('delivery-type'),
            decoration: const InputDecoration(labelText: 'Type'),
            initialValue: _draft.deliveryType,
            items: [
              for (final t in AutomationDeliveryType.values)
                DropdownMenuItem(
                  value: t,
                  child: Text(automationDeliveryTypeLabel(t)),
                ),
            ],
            onChanged: (v) {
              if (v != null) setState(() => _draft.deliveryType = v);
            },
          ),
          if (_draft.deliveryType ==
              AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_WEBHOOK)
            TextFormField(
              decoration: const InputDecoration(
                labelText: 'Delivery webhook URL',
              ),
              initialValue: _draft.deliveryWebhookUrl,
              onChanged: (v) => setState(() => _draft.deliveryWebhookUrl = v),
            ),
          if (_draft.deliveryType ==
              AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP)
            DropdownButtonFormField<String>(
              decoration: const InputDecoration(labelText: 'Notify Group'),
              initialValue:
                  notifyGroups.any((g) => g.name == _draft.deliveryNotifyGroup)
                  ? _draft.deliveryNotifyGroup
                  : null,
              items: [
                for (final g in notifyGroups)
                  DropdownMenuItem(value: g.name, child: Text(g.name)),
              ],
              onChanged: (v) =>
                  setState(() => _draft.deliveryNotifyGroup = v ?? ''),
            ),
          if (_draft.deliveryType ==
              AutomationDeliveryType
                  .AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION)
            DropdownButtonFormField<String>(
              key: const Key('delivery-telegram-destination'),
              decoration: const InputDecoration(
                labelText: 'Telegram Destination',
              ),
              initialValue:
                  destinations.any(
                    (d) => d.id == _draft.deliveryTelegramDestinationId,
                  )
                  ? _draft.deliveryTelegramDestinationId
                  : null,
              items: [
                for (final d in destinations)
                  DropdownMenuItem(
                    value: d.id,
                    child: Text(d.name.isEmpty ? d.id : d.name),
                  ),
              ],
              onChanged: (v) => setState(
                () => _draft.deliveryTelegramDestinationId = v ?? '',
              ),
            ),
          DropdownButtonFormField<AutomationNotifyOn>(
            key: const Key('notify-on'),
            decoration: const InputDecoration(labelText: 'Notify On'),
            initialValue: _draft.notifyOn,
            items: [
              for (final n in AutomationNotifyOn.values)
                DropdownMenuItem(
                  value: n,
                  child: Text(automationNotifyOnLabel(n)),
                ),
            ],
            onChanged: (v) {
              if (v != null) setState(() => _draft.notifyOn = v);
            },
          ),
        ],
      ),
    );
  }
}

class _StepEditor extends StatelessWidget {
  const _StepEditor({
    super.key,
    required this.draft,
    required this.agents,
    required this.notifyGroups,
    required this.onChanged,
    required this.onRemove,
  });
  final StepDraft draft;
  final List<Agent> agents;
  final List<NotifyGroup> notifyGroups;
  final VoidCallback onChanged;
  final VoidCallback onRemove;

  @override
  Widget build(BuildContext context) {
    return Card(
      margin: const EdgeInsets.only(bottom: 12),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          children: [
            Row(
              children: [
                Expanded(
                  child: TextFormField(
                    decoration: const InputDecoration(labelText: 'Step name'),
                    initialValue: draft.name,
                    onChanged: (v) {
                      draft.name = v;
                      onChanged();
                    },
                  ),
                ),
                IconButton(
                  onPressed: onRemove,
                  icon: const Icon(Icons.delete_outline),
                ),
              ],
            ),
            DropdownButtonFormField<AutomationStepType>(
              decoration: const InputDecoration(labelText: 'Step type'),
              initialValue: draft.type,
              items: [
                for (final t in AutomationStepType.values)
                  if (t != AutomationStepType.AUTOMATION_STEP_TYPE_UNSPECIFIED)
                    DropdownMenuItem(
                      value: t,
                      child: Text(automationStepTypeLabel(t)),
                    ),
              ],
              onChanged: (v) {
                if (v != null) {
                  draft.type = v;
                  onChanged();
                }
              },
            ),
            if (draft.type ==
                AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT) ...[
              DropdownButtonFormField<String>(
                decoration: const InputDecoration(labelText: 'Agent'),
                initialValue: agents.any((a) => a.agentId == draft.agentId)
                    ? draft.agentId
                    : null,
                items: [
                  for (final a in agents)
                    DropdownMenuItem(value: a.agentId, child: Text(a.name)),
                ],
                onChanged: (v) {
                  draft.agentId = v ?? '';
                  onChanged();
                },
              ),
              TextFormField(
                decoration: const InputDecoration(labelText: 'Prompt'),
                initialValue: draft.agentInput,
                minLines: 1,
                maxLines: 6,
                onChanged: (v) {
                  draft.agentInput = v;
                  onChanged();
                },
              ),
            ],
            if (draft.type ==
                AutomationStepType.AUTOMATION_STEP_TYPE_CALL_WEBHOOK)
              TextFormField(
                decoration: const InputDecoration(labelText: 'Webhook URL'),
                initialValue: draft.webhookUrl,
                onChanged: (v) {
                  draft.webhookUrl = v;
                  onChanged();
                },
              ),
            if (draft.type ==
                AutomationStepType.AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP)
              DropdownButtonFormField<String>(
                decoration: const InputDecoration(labelText: 'Notify Group'),
                initialValue:
                    notifyGroups.any((g) => g.name == draft.notifyGroupName)
                    ? draft.notifyGroupName
                    : null,
                items: [
                  for (final g in notifyGroups)
                    DropdownMenuItem(value: g.name, child: Text(g.name)),
                ],
                onChanged: (v) {
                  draft.notifyGroupName = v ?? '';
                  onChanged();
                },
              ),
          ],
        ),
      ),
    );
  }
}
