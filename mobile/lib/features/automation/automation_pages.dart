import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:protobuf/well_known_types/google/protobuf/timestamp.pb.dart';

import '../../app/client_context.dart';
import '../../core/automation_errors.dart';
import '../../core/cells.dart';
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
  return ts.toDateTime().toLocal().toString().split('.').first;
}

bool _isSettled(AutomationRunStatus s) =>
    s != AutomationRunStatus.AUTOMATION_RUN_STATUS_RUNNING &&
    s != AutomationRunStatus.AUTOMATION_RUN_STATUS_UNSPECIFIED;

/// Whether an automation is on, when it runs and what it does, for list rows.
String automationSummary(Automation a) {
  final trigger = a.hasTrigger() ? a.trigger : AutomationTrigger();
  final when =
      trigger.type == AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_SCHEDULE
      ? 'Schedule ${trigger.schedule.schedule}'
      : automationTriggerLabel(trigger.type);
  final steps = a.steps.length == 1 ? '1 step' : '${a.steps.length} steps';
  return '${a.enabled ? 'Enabled' : 'Disabled'} · $when · $steps';
}

Tone _enabledTone(bool enabled) => enabled ? Tone.success : Tone.off;

Tone _stepRunTone(AutomationStepRunStatus s) => switch (s) {
  AutomationStepRunStatus.AUTOMATION_STEP_RUN_STATUS_RUNNING => Tone.running,
  AutomationStepRunStatus.AUTOMATION_STEP_RUN_STATUS_SUCCEEDED => Tone.success,
  AutomationStepRunStatus.AUTOMATION_STEP_RUN_STATUS_FAILED => Tone.danger,
  _ => Tone.off,
};

/// What a run that waits for input asks: the answer of the Agent step that
/// paused, which is the last one that ran. Null when the server kept nothing
/// that can be read, such as an output that was cut.
String? _questionOf(List<AutomationStepRun> steps) {
  for (final step in steps.reversed) {
    if (step.stepType != AutomationStepType.AUTOMATION_STEP_TYPE_INVOKE_AGENT) {
      continue;
    }
    try {
      final output = jsonDecode(step.outputJson);
      if (output is Map && output['response'] is String) {
        final text = (output['response'] as String).trim();
        if (text.isNotEmpty) return text;
      }
    } on FormatException {
      // Cut by the server's limit; the step itself still shows it.
    }
  }
  return null;
}

class AutomationListPage extends StatelessWidget {
  const AutomationListPage({super.key, required this.client});
  final ClientContext client;

  @override
  Widget build(BuildContext context) {
    final auto = client.automations;
    if (auto == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: auto,
      builder: (context, _) => ConfigScaffold(
        controller: auto,
        title: 'Automations',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            onPressed: auto.listState == ConfigLoad.loading ? null : auto.load,
            icon: const Icon(Icons.refresh),
          ),
        ],
        child: RefreshIndicator(
          onRefresh: auto.load,
          child: PageList(
            children: [
              CellGroup(
                children: [
                  Cell(
                    key: const Key('add-automation'),
                    icon: Icons.add,
                    title: 'Add automation',
                    onTap: auto.writing || auto.unconfirmed
                        ? null
                        : () => openManagementPage(
                            context,
                            client,
                            AutomationFormPage(
                              client: client,
                              draft: AutomationDraft.create(),
                            ),
                          ),
                  ),
                ],
              ),
              if (auto.listState == ConfigLoad.loading) const LoadingLine(),
              if (auto.listError != null) ErrorLine(auto.listError!),
              if (auto.listState == ConfigLoad.ready && auto.items.isEmpty)
                const EmptyNote(
                  'No automations yet',
                  text: 'Add one to run steps by hand or on a schedule.',
                ),
              CellGroup(
                children: [
                  for (final a in auto.items)
                    Cell(
                      key: Key('automation-${a.name}'),
                      tone: _enabledTone(a.enabled),
                      title: a.name,
                      subtitle: automationSummary(a),
                      subtitleLines: 4,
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
            ],
          ),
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
    unawaited(_refresh());
    unawaited(widget.client.automations?.loadReferences());
  }

  Future<void> _refresh() async {
    final auto = widget.client.automations;
    if (auto == null) return;
    await Future.wait([auto.loadItem(widget.name), auto.loadRuns(widget.name)]);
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
    if (auto == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: auto,
      builder: (context, _) {
        final item = auto.item?.name == widget.name ? auto.item : null;
        final loading = auto.itemState == ConfigLoad.loading;
        return ConfigScaffold(
          controller: auto,
          title: 'Automation',
          actions: [
            IconButton(
              tooltip: 'Refresh',
              onPressed: loading ? null : _refresh,
              icon: const Icon(Icons.refresh),
            ),
          ],
          child: RefreshIndicator(
            onRefresh: _refresh,
            child: item == null
                ? PageList(
                    children: [
                      if (loading) const LoadingLine(),
                      if (auto.itemError != null) ErrorLine(auto.itemError!),
                    ],
                  )
                : _detail(context, auto, item),
          ),
        );
      },
    );
  }

  Widget _detail(
    BuildContext context,
    AutomationController auto,
    Automation item,
  ) {
    final simple = AutomationDraft.edit(item).isSimpleEditable;
    final trigger = item.hasTrigger() ? item.trigger : AutomationTrigger();
    final scheduled =
        trigger.type == AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_SCHEDULE;
    return PageList(
      children: [
        DetailHeader(
          title: item.name,
          status: item.enabled ? 'Enabled' : 'Disabled',
          tone: _enabledTone(item.enabled),
        ),
        const SizedBox(height: 8),
        FilledButton.icon(
          onPressed: auto.runBlocked || auto.unconfirmed || !item.enabled
              ? null
              : () => _confirmRun(auto),
          icon: auto.runSending
              ? const SizedBox.square(
                  dimension: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                )
              : const Icon(Icons.play_arrow),
          label: const Text('Run now'),
        ),
        if (auto.runError != null) ErrorLine(auto.runError!),
        CellGroup(
          children: [
            SwitchListTile(
              title: const Text('Enabled'),
              value: item.enabled,
              onChanged: auto.writing || auto.unconfirmed
                  ? null
                  : (v) => auto.setEnabled(item, v),
            ),
          ],
        ),
        CellGroup(
          title: 'When and where',
          children: [
            FactCell('Trigger', automationTriggerLabel(trigger.type)),
            if (scheduled) ...[
              FactCell('Schedule', trigger.schedule.schedule, mono: true),
              FactCell(
                'Timezone',
                trigger.schedule.timezone.isEmpty
                    ? 'UTC'
                    : trigger.schedule.timezone,
              ),
            ],
            if (item.hasDelivery() &&
                item.delivery.type !=
                    AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_UNSPECIFIED)
              FactCell(
                'Delivery',
                '${automationDeliveryTypeLabel(item.delivery.type)} · '
                    '${automationNotifyOnLabel(item.notifyOn)}',
              ),
          ],
        ),
        CellGroup(
          title: 'Steps',
          children: [
            for (final (i, step) in item.steps.indexed)
              Cell(
                title: '${i + 1}. ${step.name}',
                subtitle: automationStepTypeLabel(step.type),
              ),
          ],
        ),
        CellGroup(
          footer: simple
              ? null
              : 'This automation has settings the mobile form does not show '
                    '(such as conditions or a non-schedule trigger). They are '
                    'kept unchanged when you save.',
          children: [
            Cell(
              icon: Icons.edit_outlined,
              title: 'Edit automation',
              onTap: auto.writing || auto.unconfirmed
                  ? null
                  : () => openManagementPage(
                      context,
                      widget.client,
                      AutomationFormPage(
                        client: widget.client,
                        draft: AutomationDraft.edit(item),
                      ),
                    ),
            ),
          ],
        ),
        if (auto.runs.isEmpty) const SectionTitle('Recent runs'),
        if (auto.runState == ConfigLoad.loading && auto.runs.isEmpty)
          const LoadingLine(),
        if (auto.runsLoadError != null) ErrorLine(auto.runsLoadError!),
        if (auto.runState == ConfigLoad.ready && auto.runs.isEmpty)
          const Note('No runs yet.'),
        CellGroup(
          title: 'Recent runs',
          children: [
            for (final run in auto.runs)
              Cell(
                key: Key('run-${run.id}'),
                tone: automationRunTone(run.status),
                title: automationRunStatusLabel(run.status),
                subtitle: '${_formatTime(run.startedAt)}\n${run.id}',
                subtitleLines: 4,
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
          ],
        ),
      ],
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
      appBar: AppBar(title: const Text('Automation run')),
      body: auto == null
          ? const Center(child: CircularProgressIndicator())
          : SafeArea(
              bottom: false,
              child: ListenableBuilder(
                listenable: auto,
                builder: (context, _) => _body(context, auto),
              ),
            ),
    );
  }

  Widget _body(BuildContext context, AutomationController auto) {
    final run = auto.selectedRun;
    final waiting =
        run != null &&
        run.status == AutomationRunStatus.AUTOMATION_RUN_STATUS_WAITING_INPUT;
    return PageList(
      children: [
        DetailHeader(
          title: widget.automationName,
          subtitle: 'Run ${widget.runId}',
          status: run == null ? null : automationRunStatusLabel(run.status),
          statusKey: const Key('run-status'),
          tone: run == null ? null : automationRunTone(run.status),
        ),
        if (auto.selectedRunError != null) ErrorLine(auto.selectedRunError!),
        if (run == null && auto.selectedRunError == null) const LoadingLine(),
        if (waiting) _question(run, _questionOf(auto.stepRuns)),
        if (run != null)
          CellGroup(
            title: 'Run',
            children: [
              FactCell('Started', _formatTime(run.startedAt)),
              if (run.hasFinishedAt())
                FactCell('Finished', _formatTime(run.finishedAt)),
              if (run.error.isNotEmpty)
                FactCell('Error', run.error, tone: Tone.danger),
              if (waiting)
                FactCell(
                  'Session',
                  '${run.sessionAppName} / ${run.sessionUserId} / ${run.sessionId}',
                  mono: true,
                ),
            ],
          ),
        if (auto.stepError != null) ErrorLine(auto.stepError!),
        CellGroup(
          title: 'Steps',
          children: [
            for (final step in auto.stepRuns)
              Cell(
                tone: _stepRunTone(step.status),
                title: '${step.order}. ${step.stepName}',
                subtitle:
                    '${automationStepRunStatusLabel(step.status)}'
                    '${step.attemptCount > 1 ? ' · ${step.attemptCount} attempts' : ''}'
                    '${step.truncated ? ' · output truncated' : ''}',
                onTap: () => _showStep(step),
              ),
          ],
        ),
      ],
    );
  }

  Widget _question(AutomationRun run, String? question) => CellGroup(
    title: 'Waiting for human input',
    attention: true,
    footer:
        'Reply through the authorized session (ReplySession), not through Telegram or Chat threads.',
    children: [
      if (question != null) FactCell('Question', question),
      Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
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
            const SizedBox(height: 12),
            FilledButton(
              key: const Key('run-reply-send'),
              onPressed: () => _reply(run),
              child: const Text('Send reply'),
            ),
          ],
        ),
      ),
    ],
  );

  Future<void> _showStep(AutomationStepRun step) => showDialog<void>(
    context: context,
    builder: (ctx) => AlertDialog(
      title: Text(step.stepName),
      content: SingleChildScrollView(
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            if (step.error.isNotEmpty) Text('Error: ${step.error}'),
            if (step.outputJson.isNotEmpty) Text('Output: ${step.outputJson}'),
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
  );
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
    }
  }

  @override
  Widget build(BuildContext context) {
    final auto = widget.client.automations;
    if (auto == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: auto,
      builder: (context, _) => ConfigScaffold(
        controller: auto,
        title: _draft.isCreate ? 'Add automation' : 'Edit automation',
        child: SingleChildScrollView(
          keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              FieldGroup(
                children: [
                  TextFormField(
                    decoration: const InputDecoration(labelText: 'Name'),
                    enabled: _draft.isCreate,
                    initialValue: _draft.name,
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
              _trigger(),
              SectionTitle(
                'Steps',
                trailing: Align(
                  alignment: AlignmentDirectional.centerEnd,
                  child: TextButton.icon(
                    onPressed: () =>
                        setState(() => _draft.steps.add(StepDraft())),
                    icon: const Icon(Icons.add),
                    label: const Text('Add step'),
                  ),
                ),
              ),
              for (var i = 0; i < _draft.steps.length; i++)
                _StepEditor(
                  key: ObjectKey(_draft.steps[i]),
                  draft: _draft.steps[i],
                  agents: widget.client.agents,
                  notifyGroups: auto.notifyGroups,
                  onChanged: () => setState(() {}),
                  onRemove: () => setState(() => _draft.steps.removeAt(i)),
                ),
              _delivery(auto.notifyGroups, auto.telegramDestinations),
              const SizedBox(height: 24),
              FilledButton(
                onPressed: auto.writing ? null : _save,
                child: const Text('Save'),
              ),
            ],
          ),
        ),
      ),
    );
  }

  Widget _trigger() => FieldGroup(
    title: 'When it runs',
    children: [
      DropdownButtonFormField<AutomationTriggerType>(
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Trigger'),
        initialValue: _draft.triggerType,
        items: [
          for (final t in AutomationTriggerType.values)
            if (t != AutomationTriggerType.AUTOMATION_TRIGGER_TYPE_UNSPECIFIED)
              DropdownMenuItem(
                value: t,
                enabled: automationTriggerUsable(t),
                child: _choice(automationTriggerLabel(t)),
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
    ],
  );

  Widget _delivery(
    List<NotifyGroup> notifyGroups,
    List<TelegramDestination> destinations,
  ) => FieldGroup(
    title: 'Delivery',
    children: [
      DropdownButtonFormField<AutomationDeliveryType>(
        key: const Key('delivery-type'),
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Type'),
        initialValue: _draft.deliveryType,
        items: [
          for (final t in AutomationDeliveryType.values)
            DropdownMenuItem(
              value: t,
              child: _choice(automationDeliveryTypeLabel(t)),
            ),
        ],
        onChanged: (v) {
          if (v != null) setState(() => _draft.deliveryType = v);
        },
      ),
      if (_draft.deliveryType ==
          AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_WEBHOOK)
        TextFormField(
          decoration: const InputDecoration(labelText: 'Delivery webhook URL'),
          initialValue: _draft.deliveryWebhookUrl,
          onChanged: (v) => setState(() => _draft.deliveryWebhookUrl = v),
        ),
      if (_draft.deliveryType ==
          AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_NOTIFY_GROUP)
        DropdownButtonFormField<String>(
          isExpanded: true,
          decoration: const InputDecoration(labelText: 'Notify Group'),
          initialValue:
              notifyGroups.any((g) => g.name == _draft.deliveryNotifyGroup)
              ? _draft.deliveryNotifyGroup
              : null,
          items: [
            for (final g in notifyGroups)
              DropdownMenuItem(value: g.name, child: _choice(g.name)),
          ],
          onChanged: (v) =>
              setState(() => _draft.deliveryNotifyGroup = v ?? ''),
        ),
      if (_draft.deliveryType ==
          AutomationDeliveryType.AUTOMATION_DELIVERY_TYPE_TELEGRAM_DESTINATION)
        DropdownButtonFormField<String>(
          key: const Key('delivery-telegram-destination'),
          isExpanded: true,
          decoration: const InputDecoration(labelText: 'Telegram Destination'),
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
                child: _choice(d.name.isEmpty ? d.id : d.name),
              ),
          ],
          onChanged: (v) =>
              setState(() => _draft.deliveryTelegramDestinationId = v ?? ''),
        ),
      DropdownButtonFormField<AutomationNotifyOn>(
        key: const Key('notify-on'),
        isExpanded: true,
        decoration: const InputDecoration(labelText: 'Notify On'),
        initialValue: _draft.notifyOn,
        items: [
          for (final n in AutomationNotifyOn.values)
            DropdownMenuItem(
              value: n,
              child: _choice(automationNotifyOnLabel(n)),
            ),
        ],
        onChanged: (v) {
          if (v != null) setState(() => _draft.notifyOn = v);
        },
      ),
    ],
  );
}

/// The words of a choice in a menu, on one line whatever their length.
Widget _choice(String text) =>
    Text(text, maxLines: 1, overflow: TextOverflow.ellipsis);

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
  Widget build(BuildContext context) => Card(
    margin: const EdgeInsets.only(bottom: 12),
    child: Padding(
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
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
              const SizedBox(width: 4),
              IconButton(
                tooltip: 'Remove step',
                onPressed: onRemove,
                icon: const Icon(Icons.delete_outline),
              ),
            ],
          ),
          const SizedBox(height: 12),
          DropdownButtonFormField<AutomationStepType>(
            isExpanded: true,
            decoration: const InputDecoration(labelText: 'Step type'),
            initialValue: draft.type,
            items: [
              for (final t in AutomationStepType.values)
                if (t != AutomationStepType.AUTOMATION_STEP_TYPE_UNSPECIFIED)
                  DropdownMenuItem(
                    value: t,
                    child: _choice(automationStepTypeLabel(t)),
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
            const SizedBox(height: 12),
            DropdownButtonFormField<String>(
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Agent'),
              initialValue: agents.any((a) => a.agentId == draft.agentId)
                  ? draft.agentId
                  : null,
              items: [
                for (final a in agents)
                  DropdownMenuItem(value: a.agentId, child: _choice(a.name)),
              ],
              onChanged: (v) {
                draft.agentId = v ?? '';
                onChanged();
              },
            ),
            const SizedBox(height: 12),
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
              AutomationStepType.AUTOMATION_STEP_TYPE_CALL_WEBHOOK) ...[
            const SizedBox(height: 12),
            TextFormField(
              decoration: const InputDecoration(labelText: 'Webhook URL'),
              initialValue: draft.webhookUrl,
              onChanged: (v) {
                draft.webhookUrl = v;
                onChanged();
              },
            ),
          ],
          if (draft.type ==
              AutomationStepType.AUTOMATION_STEP_TYPE_SEND_NOTIFY_GROUP) ...[
            const SizedBox(height: 12),
            DropdownButtonFormField<String>(
              isExpanded: true,
              decoration: const InputDecoration(labelText: 'Notify Group'),
              initialValue:
                  notifyGroups.any((g) => g.name == draft.notifyGroupName)
                  ? draft.notifyGroupName
                  : null,
              items: [
                for (final g in notifyGroups)
                  DropdownMenuItem(value: g.name, child: _choice(g.name)),
              ],
              onChanged: (v) {
                draft.notifyGroupName = v ?? '';
                onChanged();
              },
            ),
          ],
        ],
      ),
    ),
  );
}
