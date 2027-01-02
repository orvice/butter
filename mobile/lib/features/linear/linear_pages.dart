import 'dart:async';

import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/agent.pb.dart';
import '../../gen/agents/v1/linear.pb.dart';
import '../agents/leaf_draft.dart';
import 'linear_controller.dart';
import 'linear_draft.dart';
import 'linear_install_flow.dart';
import 'linear_secrets.dart';

Future<void> openLinearApps(BuildContext context, ClientContext client) async {
  final linear = client.linear;
  if (linear == null) return;
  unawaited(linear.loadApps());
  unawaited(linear.loadPlatformSettings());
  await openManagementPage(context, client, LinearListPage(client: client));
}

/// An App's inbound switch and secrets, in words.
String linearAppStateLabel(LinearApp app) =>
    'Inbound ${app.inboundEnabled ? 'on' : 'off'} · ${switch (app.credentialState) {
      LinearAppCredentialState.LINEAR_APP_CREDENTIAL_STATE_COMPLETE => 'secrets complete',
      LinearAppCredentialState.LINEAR_APP_CREDENTIAL_STATE_INCOMPLETE => 'secrets incomplete',
      _ => 'secrets unknown',
    }}';

Tone linearAppStateTone(LinearApp app) => switch (app.credentialState) {
  LinearAppCredentialState.LINEAR_APP_CREDENTIAL_STATE_INCOMPLETE =>
    Tone.attention,
  _ => app.inboundEnabled ? Tone.success : Tone.off,
};

String linearProcessingStatusLabel(LinearProcessingStatus status) =>
    switch (status) {
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_QUEUED => 'Queued',
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_RECEIVED => 'Received',
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_PROCESSING =>
        'Processing',
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_READY_TO_DELIVER =>
        'Ready to deliver',
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_SUCCEEDED => 'Succeeded',
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_FAILED => 'Failed',
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_FAILED_UNCERTAIN =>
        'Failed (uncertain)',
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_CANCELLED => 'Cancelled',
      _ => 'Unknown',
    };

/// What a delivery's state asks of a person: FAILED_UNCERTAIN means that the
/// Agent may have run, so somebody has to look.
Tone linearProcessingStatusTone(LinearProcessingStatus status) =>
    switch (status) {
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_QUEUED ||
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_RECEIVED ||
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_PROCESSING ||
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_READY_TO_DELIVER =>
        Tone.running,
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_SUCCEEDED => Tone.success,
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_FAILED => Tone.danger,
      LinearProcessingStatus.LINEAR_PROCESSING_STATUS_FAILED_UNCERTAIN =>
        Tone.attention,
      _ => Tone.off,
    };

/// A page with the error of the last write over its content.
class _LinearPage extends StatelessWidget {
  const _LinearPage({
    required this.linear,
    required this.title,
    required this.child,
    this.actions,
  });
  final LinearController? linear;
  final String title;
  final List<Widget>? actions;
  final Widget child;

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: Text(title), actions: actions),
    body: SafeArea(
      bottom: false,
      child: Column(
        children: [
          if (linear?.writing == true)
            const LinearProgressIndicator(semanticsLabel: 'Saving'),
          if (linear?.writeError case final error?)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16),
              child: ErrorLine(error),
            ),
          Expanded(child: child),
        ],
      ),
    ),
  );
}

class LinearListPage extends StatefulWidget {
  const LinearListPage({super.key, required this.client});
  final ClientContext client;

  @override
  State<LinearListPage> createState() => _LinearListPageState();
}

class _LinearListPageState extends State<LinearListPage> {
  LinearController? get _linear => widget.client.linear;

  @override
  void initState() {
    super.initState();
    _linear?.addListener(_onChange);
  }

  @override
  void dispose() {
    _linear?.removeListener(_onChange);
    super.dispose();
  }

  void _onChange() {
    if (mounted) setState(() {});
  }

  @override
  Widget build(BuildContext context) {
    final linear = _linear;
    if (linear == null) {
      return const Scaffold(
        body: Center(child: Text('Sign in to a Workspace.')),
      );
    }
    Future<void> refresh() =>
        Future.wait([linear.loadApps(), linear.loadPlatformSettings()]);
    return _LinearPage(
      linear: linear,
      title: 'Linear Apps',
      actions: [
        IconButton(
          onPressed: linear.listState == LinearLoad.loading ? null : refresh,
          icon: const Icon(Icons.refresh),
          tooltip: 'Refresh',
        ),
      ],
      child: RefreshIndicator(
        onRefresh: refresh,
        child: PageList(
          children: [
            _PlatformUrlNote(linear: linear),
            CellGroup(
              children: [
                if (widget.client.canManageWorkspaceResources)
                  Cell(
                    icon: Icons.add,
                    title: 'Register App',
                    onTap: linear.writing || linear.unconfirmed
                        ? null
                        : () => Navigator.push<void>(
                            context,
                            MaterialPageRoute(
                              builder: (_) => LinearEditorPage(
                                client: widget.client,
                                draft: LinearAppDraft.create(),
                                creating: true,
                              ),
                            ),
                          ),
                  ),
                Cell(
                  icon: Icons.history,
                  title: 'Processing deliveries',
                  onTap: () => Navigator.push<void>(
                    context,
                    MaterialPageRoute(
                      builder: (_) =>
                          LinearProcessingListPage(client: widget.client),
                    ),
                  ),
                ),
              ],
            ),
            if (linear.listState == LinearLoad.loading) const LoadingLine(),
            if (linear.listError != null) ErrorLine(linear.listError!),
            if (linear.listState == LinearLoad.ready && linear.apps.isEmpty)
              const EmptyNote('No Linear Apps yet.'),
            CellGroup(
              title: 'Apps',
              children: [
                for (final app in linear.apps)
                  Cell(
                    tone: linearAppStateTone(app),
                    title: app.displayName.isEmpty ? app.id : app.displayName,
                    subtitle:
                        'Agent ${app.agentId}\n${linearAppStateLabel(app)}',
                    subtitleLines: 3,
                    onTap: () => Navigator.push<void>(
                      context,
                      MaterialPageRoute(
                        builder: (_) => LinearDetailPage(
                          client: widget.client,
                          appId: app.id,
                        ),
                      ),
                    ),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

class _PlatformUrlNote extends StatelessWidget {
  const _PlatformUrlNote({required this.linear});
  final LinearController linear;

  @override
  Widget build(BuildContext context) {
    if (linear.platformState != LinearLoad.ready) {
      return const SizedBox.shrink();
    }
    if (linear.platformSettingsDenied) {
      return const Note(
        'The public Linear base URL is configured by a platform administrator. '
        'Until it is set, callback and webhook URLs on each App stay empty and inbound cannot be enabled.',
      );
    }
    if ((linear.platformBaseUrl ?? '').isEmpty) {
      return const Note(
        'No public base URL is configured yet. Ask a platform administrator to set it in the Web console.',
        tone: Tone.attention,
      );
    }
    return CellGroup(
      children: [
        FactCell(
          'Public base URL (read-only)',
          linear.platformBaseUrl!,
          mono: true,
        ),
      ],
    );
  }
}

class LinearDetailPage extends StatefulWidget {
  const LinearDetailPage({
    super.key,
    required this.client,
    required this.appId,
  });
  final ClientContext client;
  final String appId;

  @override
  State<LinearDetailPage> createState() => _LinearDetailPageState();
}

class _LinearDetailPageState extends State<LinearDetailPage> {
  LinearController? get _linear => widget.client.linear;

  @override
  void initState() {
    super.initState();
    _linear?.addListener(_onChange);
    unawaited(_linear?.loadApp(widget.appId));
    unawaited(_linear?.loadInstallations(widget.appId));
  }

  @override
  void dispose() {
    _linear?.removeListener(_onChange);
    super.dispose();
  }

  void _onChange() {
    if (mounted) setState(() {});
  }

  Future<void> _confirmDelete(LinearApp app) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Delete Linear App?'),
        content: Text(
          'Delete "${app.displayName}" and remove every installation? This cannot be undone.',
        ),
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
    if (ok != true || !mounted) return;
    if (await _linear!.deleteApp(app.id) && mounted) Navigator.pop(context);
  }

  @override
  Widget build(BuildContext context) {
    final linear = _linear;
    if (linear == null) {
      return const Scaffold(
        body: Center(child: Text('Sign in to a Workspace.')),
      );
    }
    // The controller may still hold what another page read.
    final app = linear.selected?.id == widget.appId ? linear.selected : null;
    final loading = linear.detailState == LinearLoad.loading;
    return _LinearPage(
      linear: linear,
      title: 'Linear App',
      child: PageList(
        children: [
          if (loading) const LoadingLine(),
          if (linear.detailError != null) ErrorLine(linear.detailError!),
          if (app == null)
            TextButton(
              onPressed: loading
                  ? null
                  : () {
                      unawaited(linear.loadApp(widget.appId));
                      unawaited(linear.loadInstallations(widget.appId));
                    },
              child: const Text('Load Linear App'),
            )
          else
            ..._detail(context, linear, app),
        ],
      ),
    );
  }

  List<Widget> _detail(
    BuildContext context,
    LinearController linear,
    LinearApp app,
  ) {
    final canManage = widget.client.canManageWorkspaceResources;
    return [
      DetailHeader(
        title: app.displayName.isEmpty ? app.id : app.displayName,
        status: linearAppStateLabel(app),
        tone: linearAppStateTone(app),
      ),
      if (canManage) ...[
        const SizedBox(height: 8),
        FilledButton.icon(
          onPressed: linear.writing
              ? null
              : () => Navigator.push<void>(
                  context,
                  MaterialPageRoute(
                    builder: (_) => LinearEditorPage(
                      client: widget.client,
                      draft: LinearAppDraft.fromStored(app),
                      creating: false,
                    ),
                  ),
                ),
          icon: const Icon(Icons.edit),
          label: const Text('Edit'),
        ),
      ],
      CellGroup(
        title: 'Installations',
        children: [
          if (canManage)
            Cell(
              icon: Icons.open_in_browser,
              title: 'Install to organization',
              onTap: linear.install.phase == LinearInstallPhase.waiting
                  ? null
                  : () => linear.beginInstall(app.id),
            ),
          if (canManage &&
              linear.install.appId == app.id &&
              linear.install.phase != LinearInstallPhase.idle) ...[
            _InstallStatus(view: linear.install),
            if (linear.install.phase == LinearInstallPhase.waiting)
              Cell(
                icon: Icons.close,
                title: 'Stop waiting',
                chevron: false,
                onTap: linear.stopWaitingForInstall,
              ),
          ],
          for (final inst in linear.installations)
            _InstallationCell(linear: linear, inst: inst, appId: app.id),
        ],
      ),
      if (linear.installListState == LinearLoad.loading)
        const LoadingLine(label: 'Loading installations'),
      if (linear.installListError != null) ErrorLine(linear.installListError!),
      if (linear.installListState == LinearLoad.ready &&
          linear.installations.isEmpty)
        const Note('Not installed to an organization yet.'),
      CellGroup(
        title: 'App',
        children: [
          FactCell('Agent', app.agentId, mono: true),
          FactCell('Inbound', app.inboundEnabled ? 'Enabled' : 'Disabled'),
          FactCell('Client ID', app.clientId, mono: true),
          FactCell('Revision', '${app.revision}'),
        ],
      ),
      CellGroup(
        title: 'Addresses for Linear',
        children: [
          if (app.callbackUrl.isNotEmpty)
            FactCell('Callback', app.callbackUrl, mono: true),
          if (app.webhookUrl.isNotEmpty)
            FactCell('Webhook', app.webhookUrl, mono: true),
        ],
      ),
      if (app.callbackUrl.isEmpty)
        const Note(
          'Callback URL unavailable until a platform admin configures the public base URL.',
          tone: Tone.attention,
        ),
      LinearSecretsCard(
        linear: linear,
        appId: app.id,
        clientSecretSet: app.clientSecretSet,
        webhookSecretSet: app.webhookSecretSet,
        inboundEnabled: app.inboundEnabled,
        canManage: canManage,
      ),
      if (canManage) ...[
        const SizedBox(height: 12),
        CellGroup(
          children: [
            Cell(
              icon: Icons.delete_outline,
              title: 'Delete App',
              danger: true,
              onTap: linear.writing ? null : () => _confirmDelete(app),
            ),
          ],
        ),
      ],
    ];
  }
}

class _InstallStatus extends StatelessWidget {
  const _InstallStatus({required this.view});
  final LinearInstallView view;

  @override
  Widget build(BuildContext context) => Semantics(
    liveRegion: true,
    child: FactCell(
      switch (view.phase) {
        LinearInstallPhase.idle => 'Not started',
        LinearInstallPhase.starting => 'Starting',
        LinearInstallPhase.waiting => 'Waiting',
        LinearInstallPhase.installed => 'Installed',
        LinearInstallPhase.failed => 'Failed',
        LinearInstallPhase.cancelled => 'Stopped',
        LinearInstallPhase.timedOut => 'Timed out',
      },
      view.message ?? 'Opening the browser…',
      tone: switch (view.phase) {
        LinearInstallPhase.failed => Tone.danger,
        LinearInstallPhase.waiting => Tone.attention,
        LinearInstallPhase.installed => Tone.success,
        _ => null,
      },
    ),
  );
}

class _InstallationCell extends StatelessWidget {
  const _InstallationCell({
    required this.linear,
    required this.inst,
    required this.appId,
  });
  final LinearController linear;
  final LinearInstallation inst;
  final String appId;

  @override
  Widget build(BuildContext context) {
    final state = inst.credentialState;
    final needsReinstall =
        state ==
        LinearInstallationCredentialState
            .LINEAR_INSTALLATION_CREDENTIAL_STATE_NEEDS_REINSTALL;
    final valid =
        state ==
        LinearInstallationCredentialState
            .LINEAR_INSTALLATION_CREDENTIAL_STATE_VALID;
    return Cell(
      tone: needsReinstall
          ? Tone.attention
          : valid
          ? Tone.success
          : Tone.off,
      title: inst.organizationName.isEmpty
          ? inst.organizationId
          : inst.organizationName,
      subtitle: needsReinstall
          ? 'Needs reinstall${inst.lastCredentialError.isNotEmpty ? ': ${inst.lastCredentialError}' : ''}'
          : valid
          ? 'Access valid'
          : 'Access unknown',
      subtitleLines: 5,
      trailing: linear.writing
          ? null
          : IconButton(
              icon: const Icon(Icons.delete_outline),
              tooltip: 'Remove installation',
              onPressed: () async {
                final ok = await showDialog<bool>(
                  context: context,
                  builder: (ctx) => AlertDialog(
                    title: const Text('Remove installation?'),
                    content: Text(
                      'Remove ${inst.organizationName} from this App?',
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
                if (ok == true) await linear.deleteInstallation(appId, inst.id);
              },
            ),
    );
  }
}

class LinearEditorPage extends StatefulWidget {
  const LinearEditorPage({
    super.key,
    required this.client,
    required this.draft,
    required this.creating,
  });
  final ClientContext client;
  final LinearAppDraft draft;
  final bool creating;

  @override
  State<LinearEditorPage> createState() => _LinearEditorPageState();
}

class _LinearEditorPageState extends State<LinearEditorPage> {
  late LinearAppDraft _draft;
  String? _validation;
  RunLimitMode _runMode = RunLimitMode.serverDefault;
  late final TextEditingController _nameCtrl;
  late final TextEditingController _clientCtrl;
  late final TextEditingController _allowCtrl;
  late final TextEditingController _runSecondsCtrl;
  late final TextEditingController _clientSecretCtrl;
  late final TextEditingController _webhookSecretCtrl;

  @override
  void initState() {
    super.initState();
    _draft = widget.draft;
    _runMode = _draft.runLimitMode;
    _nameCtrl = TextEditingController(text: _draft.displayName);
    _clientCtrl = TextEditingController(text: _draft.clientId);
    _allowCtrl = TextEditingController(
      text: LinearAppDraft.formatAllowedUserIds(_draft.allowedUserIds),
    );
    _runSecondsCtrl = TextEditingController(
      text: _runMode == RunLimitMode.seconds
          ? '${_draft.stored.maxRunSeconds}'
          : '',
    );
    _clientSecretCtrl = TextEditingController();
    _webhookSecretCtrl = TextEditingController();
  }

  @override
  void dispose() {
    _nameCtrl.dispose();
    _clientCtrl.dispose();
    _allowCtrl.dispose();
    _runSecondsCtrl.dispose();
    _clientSecretCtrl.dispose();
    _webhookSecretCtrl.dispose();
    super.dispose();
  }

  List<Agent> get _agents =>
      widget.client.agents.where((a) => a.agentId.isNotEmpty).toList();

  Future<void> _save() async {
    _draft.displayName = _nameCtrl.text;
    _draft.clientId = _clientCtrl.text;
    _draft.allowedUserIds = LinearAppDraft.parseAllowedUserIds(_allowCtrl.text);
    _validation = _draft.validate(creating: widget.creating);
    if (_runMode == RunLimitMode.seconds) {
      final parsed = parseRunSeconds(_runSecondsCtrl.text);
      if (parsed == null) {
        _validation = validateRunSeconds(_runSecondsCtrl.text);
      } else {
        _draft.runLimitMode = RunLimitMode.seconds;
        _draft.setRunLimitSeconds(parsed);
      }
    } else {
      _draft.runLimitMode = _runMode;
    }
    setState(() {});
    if (_validation != null) return;
    final linear = widget.client.linear!;
    final ok = widget.creating
        ? await linear.createApp(_draft)
        : await linear.updateApp(_draft);
    if (ok && mounted) Navigator.pop(context);
  }

  @override
  Widget build(BuildContext context) {
    final linear = widget.client.linear;
    return ListenableBuilder(
      listenable: linear ?? ValueNotifier<int>(0),
      builder: (context, _) => _LinearPage(
        linear: linear,
        title: widget.creating ? 'Register Linear App' : 'Edit Linear App',
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: _fields(linear),
          ),
        ),
      ),
    );
  }

  List<Widget> _fields(LinearController? linear) {
    final canManage = widget.client.canManageWorkspaceResources;
    return [
      FieldGroup(
        children: [
          TextField(
            decoration: const InputDecoration(labelText: 'Display name'),
            onChanged: (v) => _draft.displayName = v,
            controller: _nameCtrl,
          ),
          TextField(
            decoration: const InputDecoration(labelText: 'Client ID'),
            enabled: widget.creating,
            onChanged: (v) => _draft.clientId = v,
            controller: _clientCtrl,
          ),
        ],
      ),
      if (widget.creating)
        FieldGroup(
          title: 'Secrets (write-only)',
          children: [
            TextField(
              decoration: const InputDecoration(
                labelText: 'Client secret (write-only)',
              ),
              obscureText: true,
              onChanged: (v) => _draft.clientSecret = v,
              controller: _clientSecretCtrl,
            ),
            TextField(
              decoration: const InputDecoration(
                labelText: 'Webhook secret (write-only)',
              ),
              obscureText: true,
              onChanged: (v) => _draft.webhookSecret = v,
              controller: _webhookSecretCtrl,
            ),
          ],
        ),
      FieldGroup(
        title: 'Agent',
        children: [
          DropdownButtonFormField<String>(
            isExpanded: true,
            initialValue: _draft.agentId.isEmpty ? null : _draft.agentId,
            decoration: const InputDecoration(labelText: 'Routed Agent'),
            items: [
              for (final a in _agents)
                DropdownMenuItem(value: a.agentId, child: Text(a.name)),
            ],
            onChanged: canManage
                ? (v) => setState(() => _draft.agentId = v ?? '')
                : null,
          ),
          DropdownButtonFormField<RunLimitMode>(
            isExpanded: true,
            initialValue: _runMode,
            decoration: const InputDecoration(labelText: 'Max run time'),
            items: const [
              DropdownMenuItem(
                value: RunLimitMode.serverDefault,
                child: Text('Server default (1800 s)'),
              ),
              DropdownMenuItem(
                value: RunLimitMode.unlimited,
                child: Text('Unlimited (0)'),
              ),
              DropdownMenuItem(
                value: RunLimitMode.seconds,
                child: Text('Set seconds'),
              ),
            ],
            onChanged: canManage
                ? (v) => setState(() => _runMode = v ?? _runMode)
                : null,
          ),
          if (_runMode == RunLimitMode.seconds)
            TextField(
              decoration: const InputDecoration(labelText: 'Seconds'),
              keyboardType: TextInputType.number,
              controller: _runSecondsCtrl,
            ),
        ],
      ),
      CellGroup(
        title: 'Inbound',
        children: [
          SwitchListTile(
            title: const Text('Inbound enabled'),
            value: _draft.inboundEnabled,
            onChanged: canManage
                ? (v) => setState(() => _draft.inboundEnabled = v)
                : null,
          ),
        ],
      ),
      FieldGroup(
        children: [
          TextField(
            decoration: const InputDecoration(
              labelText: 'Allowed Linear user IDs',
              helperText: 'One per line, empty = all.',
            ),
            maxLines: 3,
            onChanged: (v) =>
                _draft.allowedUserIds = LinearAppDraft.parseAllowedUserIds(v),
            controller: _allowCtrl,
          ),
        ],
      ),
      if (_validation != null) ...[
        const SizedBox(height: 8),
        ErrorLine(_validation!),
      ],
      const SizedBox(height: 24),
      FilledButton(
        onPressed: !canManage || linear?.writing == true ? null : _save,
        child: const Text('Save'),
      ),
    ];
  }
}

class LinearProcessingListPage extends StatefulWidget {
  const LinearProcessingListPage({super.key, required this.client});
  final ClientContext client;

  @override
  State<LinearProcessingListPage> createState() =>
      _LinearProcessingListPageState();
}

class _LinearProcessingListPageState extends State<LinearProcessingListPage> {
  @override
  void initState() {
    super.initState();
    unawaited(widget.client.linear?.loadRecords());
  }

  @override
  Widget build(BuildContext context) {
    final linear = widget.client.linear;
    if (linear == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: linear,
      builder: (context, _) => _LinearPage(
        linear: linear,
        title: 'Linear deliveries',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            onPressed: linear.recordsState == LinearLoad.loading
                ? null
                : linear.loadRecords,
            icon: const Icon(Icons.refresh),
          ),
        ],
        child: RefreshIndicator(
          onRefresh: linear.loadRecords,
          child: PageList(
            children: [
              if (linear.recordsState == LinearLoad.loading)
                const LoadingLine(),
              if (linear.recordsError != null) ErrorLine(linear.recordsError!),
              if (linear.recordsState == LinearLoad.ready &&
                  linear.records.isEmpty)
                const EmptyNote('No deliveries yet.'),
              CellGroup(
                children: [
                  for (final r in linear.records)
                    Cell(
                      tone: linearProcessingStatusTone(r.status),
                      title: r.issueIdentifier.isEmpty
                          ? r.id
                          : r.issueIdentifier,
                      subtitle:
                          '${r.action} · ${linearProcessingStatusLabel(r.status)}',
                      value: r.hasCreatedAt()
                          ? shortTime(r.createdAt.toDateTime())
                          : null,
                      onTap: () => Navigator.push<void>(
                        context,
                        MaterialPageRoute(
                          builder: (_) => LinearProcessingDetailPage(
                            client: widget.client,
                            recordId: r.id,
                          ),
                        ),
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

class LinearProcessingDetailPage extends StatefulWidget {
  const LinearProcessingDetailPage({
    super.key,
    required this.client,
    required this.recordId,
  });
  final ClientContext client;
  final String recordId;

  @override
  State<LinearProcessingDetailPage> createState() =>
      _LinearProcessingDetailPageState();
}

class _LinearProcessingDetailPageState
    extends State<LinearProcessingDetailPage> {
  @override
  void initState() {
    super.initState();
    unawaited(widget.client.linear?.loadRecord(widget.recordId));
  }

  Future<void> _resend(LinearController linear, String id) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Resend persisted reply?'),
        content: const Text(
          'Posts the saved reply again. The Agent is not run.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Resend'),
          ),
        ],
      ),
    );
    if (ok == true) await linear.resendReply(id);
  }

  @override
  Widget build(BuildContext context) {
    final linear = widget.client.linear;
    if (linear == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: linear,
      builder: (context, _) {
        // The controller may still hold what another page read.
        final r = linear.selectedRecord?.id == widget.recordId
            ? linear.selectedRecord
            : null;
        return _LinearPage(
          linear: linear,
          title: 'Delivery detail',
          child: PageList(
            children: r == null
                ? [
                    if (linear.recordsError case final error?)
                      ErrorLine(error)
                    else
                      const LoadingLine(),
                    TextButton(
                      onPressed: () => linear.loadRecord(widget.recordId),
                      child: const Text('Load delivery'),
                    ),
                  ]
                : _detail(linear, r),
          ),
        );
      },
    );
  }

  List<Widget> _detail(LinearController linear, LinearProcessingRecord r) {
    final tone = linearProcessingStatusTone(r.status);
    final canResend =
        widget.client.canManageWorkspaceResources &&
        r.status == LinearProcessingStatus.LINEAR_PROCESSING_STATUS_FAILED;
    return [
      DetailHeader(
        title: r.issueIdentifier.isEmpty ? r.id : r.issueIdentifier,
        status: linearProcessingStatusLabel(r.status),
        tone: tone,
      ),
      if (canResend) ...[
        const SizedBox(height: 8),
        FilledButton(
          onPressed: linear.writing ? null : () => _resend(linear, r.id),
          child: const Text('Resend reply'),
        ),
      ],
      CellGroup(
        children: [
          if (r.error.isNotEmpty)
            FactCell(
              'Error',
              r.error,
              tone: tone == Tone.attention ? Tone.attention : Tone.danger,
            ),
          if (r.output.isNotEmpty) FactCell('Reply', r.output),
          FactCell('Action', r.action),
          FactCell('Record ID', r.id, mono: true),
        ],
      ),
    ];
  }
}
