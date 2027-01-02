import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/agent.pb.dart';
import '../../gen/agents/v1/telegram.pb.dart';
import 'telegram_controller.dart';
import 'telegram_draft.dart';
import 'telegram_labels.dart';

Future<void> openTelegram(BuildContext context, ClientContext client) async {
  final tg = client.telegram;
  if (tg == null) return;
  unawaited(tg.loadChannels());
  unawaited(tg.loadPlatformSettings());
  await openManagementPage(context, client, TelegramHubPage(client: client));
}

class TelegramHubPage extends StatelessWidget {
  const TelegramHubPage({super.key, required this.client});
  final ClientContext client;

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Telegram')),
    body: SafeArea(
      bottom: false,
      child: PageList(
        children: [
          CellGroup(
            children: [
              Cell(
                icon: Icons.router_outlined,
                title: 'Channels',
                subtitle: 'Bot transports, tokens and receive mode',
                onTap: () => Navigator.push<void>(
                  context,
                  MaterialPageRoute(
                    builder: (_) => TelegramChannelListPage(client: client),
                  ),
                ),
              ),
              Cell(
                icon: Icons.history,
                title: 'Processing records',
                subtitle: 'Inbound updates and delivery recovery',
                onTap: () => Navigator.push<void>(
                  context,
                  MaterialPageRoute(
                    builder: (_) => TelegramProcessingListPage(client: client),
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

mixin _TelegramPage<T extends StatefulWidget> on State<T> {
  TelegramController? get tg => (widget as dynamic).client.telegram;

  @override
  void initState() {
    super.initState();
    tg?.addListener(_onTelegramChange);
  }

  @override
  void dispose() {
    tg?.removeListener(_onTelegramChange);
    super.dispose();
  }

  void _onTelegramChange() {
    if (mounted) setState(() {});
  }

  /// A page with the error of the last write over its content.
  Widget page({
    required String title,
    List<Widget>? actions,
    required Widget child,
  }) => Scaffold(
    appBar: AppBar(title: Text(title), actions: actions),
    body: SafeArea(
      bottom: false,
      child: Column(
        children: [
          if (tg?.writeError case final error?)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: 16),
              child: ErrorLine(error),
            ),
          Expanded(child: child),
        ],
      ),
    ),
  );

  /// In place of a thing that has not been read, or could not be.
  Widget notLoaded({
    required bool loading,
    required String? error,
    required String retry,
    required VoidCallback onRetry,
  }) => PageList(
    children: [
      if (loading) const LoadingLine(),
      if (error != null) ErrorLine(error),
      TextButton(onPressed: loading ? null : onRetry, child: Text(retry)),
    ],
  );

  Widget refreshAction({
    required bool loading,
    required VoidCallback? onRefresh,
  }) => IconButton(
    tooltip: 'Refresh',
    onPressed: loading ? null : onRefresh,
    icon: const Icon(Icons.refresh),
  );

  bool get canManage => (widget as dynamic).client.canManageWorkspaceResources;
}

class TelegramChannelListPage extends StatefulWidget {
  const TelegramChannelListPage({super.key, required this.client});
  final ClientContext client;

  @override
  State<TelegramChannelListPage> createState() =>
      _TelegramChannelListPageState();
}

class _TelegramChannelListPageState extends State<TelegramChannelListPage>
    with _TelegramPage {
  Future<void> _refresh(TelegramController c) =>
      Future.wait([c.loadChannels(), c.loadPlatformSettings()]);

  @override
  Widget build(BuildContext context) {
    final c = tg;
    return page(
      title: 'Telegram channels',
      actions: [
        refreshAction(
          loading: c?.channelListState == TelegramLoad.loading,
          onRefresh: c == null ? null : () => _refresh(c),
        ),
      ],
      child: c == null
          ? const Center(child: Text('Sign in and choose a Workspace.'))
          : RefreshIndicator(
              onRefresh: () => _refresh(c),
              child: PageList(
                children: [
                  if (c.platformSettingsDenied &&
                      (c.platformWebhookBase == null ||
                          c.platformWebhookBase!.isEmpty))
                    const Note(
                      'Public webhook base URL is not configured. '
                      'A platform administrator must set it before Webhook mode can receive updates.',
                      tone: Tone.attention,
                    ),
                  CellGroup(
                    children: [
                      if (canManage)
                        Cell(
                          icon: Icons.add,
                          title: 'Add channel',
                          onTap: c.writeBlocked
                              ? null
                              : () => Navigator.push<void>(
                                  context,
                                  MaterialPageRoute(
                                    builder: (_) => TelegramChannelCreatePage(
                                      client: widget.client,
                                    ),
                                  ),
                                ),
                        ),
                    ],
                  ),
                  if (c.channelListState == TelegramLoad.loading)
                    const LoadingLine(),
                  if (c.channelListError != null)
                    ErrorLine(c.channelListError!),
                  if (c.channelListState == TelegramLoad.ready &&
                      c.channels.isEmpty)
                    const EmptyNote('No Telegram channels yet.'),
                  CellGroup(
                    title: 'Channels',
                    children: [
                      for (final ch in c.channels)
                        Cell(
                          tone: channelStateTone(ch),
                          title: ch.name.isEmpty ? ch.key : ch.name,
                          subtitle:
                              '@${ch.botUsername}\n${channelStateLabel(ch)}',
                          subtitleLines: 3,
                          onTap: () => Navigator.push<void>(
                            context,
                            MaterialPageRoute(
                              builder: (_) => TelegramChannelDetailPage(
                                client: widget.client,
                                channelId: ch.id,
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

class TelegramChannelCreatePage extends StatefulWidget {
  const TelegramChannelCreatePage({super.key, required this.client});
  final ClientContext client;

  @override
  State<TelegramChannelCreatePage> createState() =>
      _TelegramChannelCreatePageState();
}

class _TelegramChannelCreatePageState extends State<TelegramChannelCreatePage>
    with _TelegramPage {
  final _formKey = GlobalKey<FormState>();
  late final _draft = TelegramChannelDraft.create();
  final _token = TextEditingController();

  @override
  void dispose() {
    _token.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    final c = tg;
    if (c == null || !_formKey.currentState!.validate()) return;
    final err = _draft.validateCreate();
    if (err != null) {
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(err)));
      return;
    }
    final token = _token.text;
    _token.clear();
    final ok = await c.createChannel(_draft, token);
    if (!mounted) return;
    if (ok && c.channel != null) {
      Navigator.pop(context);
      Navigator.push<void>(
        context,
        MaterialPageRoute(
          builder: (_) => TelegramChannelDetailPage(
            client: widget.client,
            channelId: c.channel!.id,
          ),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = tg;
    return page(
      title: 'Add Telegram channel',
      child: c == null
          ? const Center(child: Text('Unavailable.'))
          : Form(
              key: _formKey,
              child: _FormBody(
                children: [
                  FieldGroup(
                    children: [
                      TextFormField(
                        decoration: const InputDecoration(labelText: 'Key'),
                        initialValue: _draft.key,
                        onChanged: (v) => _draft.key = v,
                        validator: (v) =>
                            v == null || v.trim().isEmpty ? 'Required.' : null,
                      ),
                      TextFormField(
                        decoration: const InputDecoration(labelText: 'Name'),
                        initialValue: _draft.name,
                        onChanged: (v) => _draft.name = v,
                      ),
                      _ReceiveModeField(
                        value: _draft.receiveMode,
                        onChanged: (v) =>
                            setState(() => _draft.receiveMode = v),
                      ),
                      TextFormField(
                        controller: _token,
                        obscureText: true,
                        enableSuggestions: false,
                        autocorrect: false,
                        decoration: const InputDecoration(
                          labelText: 'Bot token',
                          helperText: 'Write-only; never stored in the app.',
                        ),
                        validator: (v) =>
                            v == null || v.trim().isEmpty ? 'Required.' : null,
                      ),
                    ],
                  ),
                  const SizedBox(height: 24),
                  FilledButton(
                    onPressed: c.writeBlocked ? null : _save,
                    child: const Text('Create channel'),
                  ),
                ],
              ),
            ),
    );
  }
}

/// The fields of a form, all built at once: a field that is scrolled away must
/// still be validated and keep what was typed.
class _FormBody extends StatelessWidget {
  const _FormBody({required this.children});
  final List<Widget> children;
  @override
  Widget build(BuildContext context) => SingleChildScrollView(
    padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: children,
    ),
  );
}

class _ReceiveModeField extends StatelessWidget {
  const _ReceiveModeField({required this.value, required this.onChanged});
  final TelegramReceiveMode value;
  final ValueChanged<TelegramReceiveMode>? onChanged;
  @override
  Widget build(BuildContext context) =>
      DropdownButtonFormField<TelegramReceiveMode>(
        isExpanded: true,
        initialValue: value,
        decoration: const InputDecoration(labelText: 'Receive mode'),
        items: const [
          DropdownMenuItem(
            value: TelegramReceiveMode.TELEGRAM_RECEIVE_MODE_WEBHOOK,
            child: Text('Webhook'),
          ),
          DropdownMenuItem(
            value: TelegramReceiveMode.TELEGRAM_RECEIVE_MODE_LONG_POLLING,
            child: Text('Long polling'),
          ),
        ],
        onChanged: onChanged == null
            ? null
            : (v) => onChanged!(
                v ?? TelegramReceiveMode.TELEGRAM_RECEIVE_MODE_WEBHOOK,
              ),
      );
}

class TelegramChannelDetailPage extends StatefulWidget {
  const TelegramChannelDetailPage({
    super.key,
    required this.client,
    required this.channelId,
  });
  final ClientContext client;
  final String channelId;

  @override
  State<TelegramChannelDetailPage> createState() =>
      _TelegramChannelDetailPageState();
}

class _TelegramChannelDetailPageState extends State<TelegramChannelDetailPage>
    with _TelegramPage {
  TelegramChannelDraft? _draft;
  final _rotateToken = TextEditingController();

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    final c = tg;
    if (c == null) return;
    await c.loadChannel(widget.channelId);
    await c.loadChannelStatus(widget.channelId);
    await c.loadDestinations(channelId: widget.channelId);
    if (mounted && c.channel != null) {
      setState(() => _draft = TelegramChannelDraft.edit(c.channel!));
    }
  }

  @override
  void dispose() {
    _rotateToken.dispose();
    super.dispose();
  }

  Future<void> _saveSettings() async {
    final c = tg;
    final draft = _draft;
    if (c == null || draft == null) return;
    if (await c.updateChannel(draft) && mounted) {
      setState(() => _draft = TelegramChannelDraft.edit(c.channel!));
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('Channel saved')));
    }
  }

  Future<void> _rotate() async {
    final c = tg;
    if (c == null || _rotateToken.text.trim().isEmpty) return;
    final token = _rotateToken.text;
    _rotateToken.clear();
    if (await c.rotateChannelToken(widget.channelId, token) && mounted) {
      setState(() => _draft = TelegramChannelDraft.edit(c.channel!));
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('Bot token rotated')));
    }
  }

  Future<void> _toggle(bool inbound, bool outbound) async {
    final c = tg;
    final ch = c?.channel;
    if (c == null || ch == null) return;
    final result = await c.setChannelEnabled(
      channelId: ch.id,
      revision: ch.revision,
      inbound: inbound,
      outbound: outbound,
    );
    if (!mounted) return;
    if (result.ok) {
      setState(() => _draft = TelegramChannelDraft.edit(c.channel!));
      for (final w in result.warnings) {
        ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(w)));
      }
    }
  }

  Future<void> _delete() async {
    final c = tg;
    if (c == null) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Delete channel?'),
        content: Text(
          'Removes ${c.channel?.name ?? widget.channelId} and its stored token.',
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
    if (confirmed != true || !mounted) return;
    if (await c.deleteChannel(widget.channelId) && mounted) {
      Navigator.pop(context);
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = tg;
    // The controller may still hold what another page read.
    final ch = c?.channel?.id == widget.channelId ? c!.channel : null;
    final draft = _draft?.base?.id == widget.channelId ? _draft : null;
    return page(
      title: 'Telegram channel',
      child: c == null || ch == null || draft == null
          ? notLoaded(
              loading:
                  c?.channelState == TelegramLoad.loading ||
                  c?.statusState == TelegramLoad.loading ||
                  c?.destinationListState == TelegramLoad.loading,
              error: c?.channelError,
              retry: 'Load channel',
              onRetry: _load,
            )
          : _detail(context, c, ch, draft),
    );
  }

  Widget _detail(
    BuildContext context,
    TelegramController c,
    TelegramChannel ch,
    TelegramChannelDraft draft,
  ) {
    final st = c.channelStatus?.channelId == ch.id ? c.channelStatus : null;
    final waitsForUrl =
        st != null &&
        st.webhookUrl.isEmpty &&
        ch.receiveMode == TelegramReceiveMode.TELEGRAM_RECEIVE_MODE_WEBHOOK;
    return PageList(
      children: [
        DetailHeader(
          title: ch.name.isEmpty ? ch.key : ch.name,
          subtitle: '@${ch.botUsername} · bot ${ch.botId}',
          status: channelStateLabel(ch),
          tone: channelStateTone(ch),
        ),
        if (c.statusError != null) ErrorLine(c.statusError!),
        if (st != null) ...[
          for (final b in st.blockers) Note(b, tone: Tone.danger),
          for (final w in st.warnings) Note(w, tone: Tone.attention),
        ],
        CellGroup(
          title: 'Messages',
          children: [
            SwitchListTile(
              title: const Text('Receive updates'),
              value: ch.inboundEnabled,
              onChanged: !canManage || c.writeBlocked
                  ? null
                  : (v) => _toggle(v, v ? true : ch.outboundEnabled),
            ),
            SwitchListTile(
              title: const Text('Send messages'),
              value: ch.outboundEnabled,
              onChanged: !canManage || c.writeBlocked
                  ? null
                  : (v) => _toggle(v ? ch.inboundEnabled : false, v),
            ),
          ],
        ),
        if (st != null)
          CellGroup(
            title: 'Receiving',
            footer: waitsForUrl
                ? 'No callback URL yet. If blockers mention the webhook base URL, '
                      'a platform administrator must configure it.'
                : null,
            children: [
              FactCell('Receive mode', receiveModeLabel(st.receiveMode)),
              if (st.webhookUrl.isNotEmpty)
                FactCell('Callback', st.webhookUrl, mono: true),
              FactCell(
                'Webhook',
                webhookStateLabel(st.webhookState),
                tone: webhookStateTone(st.webhookState),
              ),
            ],
          ),
        CellGroup(
          title: 'Destinations',
          children: [
            if (canManage)
              Cell(
                icon: Icons.add,
                title: 'Add destination',
                onTap: c.writeBlocked
                    ? null
                    : () => Navigator.push<void>(
                        context,
                        MaterialPageRoute(
                          builder: (_) => TelegramDestinationFormPage(
                            client: widget.client,
                            channelId: widget.channelId,
                          ),
                        ),
                      ),
              ),
            for (final d in c.destinations)
              Cell(
                tone: d.verification.verified ? Tone.success : Tone.off,
                title: d.name.isEmpty ? d.key : d.name,
                subtitle:
                    '${formatAddress(d)}\n${d.verification.verified ? 'Verified' : 'Not verified yet'}',
                subtitleLines: 3,
                onTap: () => Navigator.push<void>(
                  context,
                  MaterialPageRoute(
                    builder: (_) => TelegramDestinationDetailPage(
                      client: widget.client,
                      destinationId: d.id,
                    ),
                  ),
                ),
              ),
          ],
        ),
        if (c.destinationListError != null) ErrorLine(c.destinationListError!),
        if (canManage) ...[
          FieldGroup(
            title: 'Settings',
            children: [
              TextFormField(
                initialValue: draft.name,
                decoration: const InputDecoration(labelText: 'Name'),
                onChanged: (v) => draft.name = v,
              ),
              _ReceiveModeField(
                value: draft.receiveMode,
                onChanged: c.writeBlocked
                    ? null
                    : (v) => setState(() => draft.receiveMode = v),
              ),
              FilledButton(
                onPressed: c.writeBlocked ? null : _saveSettings,
                child: const Text('Save settings'),
              ),
            ],
          ),
          FieldGroup(
            title: 'Bot token',
            children: [
              TextField(
                controller: _rotateToken,
                obscureText: true,
                decoration: const InputDecoration(
                  labelText: 'Replace Bot token',
                ),
              ),
              OutlinedButton(
                onPressed: c.writeBlocked ? null : _rotate,
                child: const Text('Rotate token'),
              ),
            ],
          ),
          const SizedBox(height: 12),
          CellGroup(
            children: [
              Cell(
                icon: Icons.delete_outline,
                title: 'Delete channel',
                danger: true,
                onTap: c.writeBlocked ? null : _delete,
              ),
            ],
          ),
        ],
      ],
    );
  }
}

class TelegramDestinationFormPage extends StatefulWidget {
  const TelegramDestinationFormPage({
    super.key,
    required this.client,
    required this.channelId,
    this.destinationId,
  });
  final ClientContext client;
  final String channelId;
  final String? destinationId;

  @override
  State<TelegramDestinationFormPage> createState() =>
      _TelegramDestinationFormPageState();
}

class _TelegramDestinationFormPageState
    extends State<TelegramDestinationFormPage>
    with _TelegramPage {
  final _formKey = GlobalKey<FormState>();
  TelegramDestinationDraft? _draft;
  bool _loading = true;

  @override
  void initState() {
    super.initState();
    unawaited(_initDraft());
  }

  Future<void> _initDraft() async {
    final c = tg;
    if (c == null) return;
    if (widget.destinationId != null) {
      await c.loadDestination(widget.destinationId!);
      if (c.destination != null) {
        _draft = TelegramDestinationDraft.edit(c.destination!);
      }
    } else {
      _draft = TelegramDestinationDraft.create(channelId: widget.channelId);
    }
    if (mounted) setState(() => _loading = false);
  }

  Agent? _selectedAgent(TelegramDestinationDraft draft) {
    for (final a in widget.client.agents) {
      if (a.agentId == draft.agentId) return a;
    }
    return null;
  }

  Future<void> _save() async {
    final c = tg;
    final draft = _draft;
    if (c == null || draft == null || !_formKey.currentState!.validate()) {
      return;
    }
    final agent = _selectedAgent(draft);
    final owns = draft.agentOwnsModel(agent);
    final err = draft.validate(ownsModel: owns);
    if (err != null) {
      ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(err)));
      return;
    }
    final ok = draft.isCreate
        ? await c.createDestination(draft, ownsModel: owns)
        : await c.updateDestination(draft, ownsModel: owns);
    if (!mounted) return;
    if (ok) {
      Navigator.pop(context);
      if (draft.isCreate && c.destination != null) {
        Navigator.push<void>(
          context,
          MaterialPageRoute(
            builder: (_) => TelegramDestinationDetailPage(
              client: widget.client,
              destinationId: c.destination!.id,
            ),
          ),
        );
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = tg;
    final draft = _draft;
    final isEdit = widget.destinationId != null;
    return page(
      title: isEdit ? 'Edit destination' : 'Add destination',
      child: _loading
          ? const PageList(children: [LoadingLine()])
          : c == null || draft == null
          ? PageList(
              children: [
                ErrorLine(
                  c?.destinationError ?? 'The destination could not be loaded.',
                ),
              ],
            )
          : Form(
              key: _formKey,
              child: _FormBody(children: _fields(c, draft, isEdit)),
            ),
    );
  }

  List<Widget> _fields(
    TelegramController c,
    TelegramDestinationDraft draft,
    bool isEdit,
  ) => [
    FieldGroup(
      title: 'Address',
      children: [
        if (draft.isCreate)
          TextFormField(
            decoration: const InputDecoration(labelText: 'Key'),
            onChanged: (v) => draft.key = v,
            validator: (v) =>
                v == null || v.trim().isEmpty ? 'Required.' : null,
          ),
        TextFormField(
          initialValue: draft.name,
          decoration: const InputDecoration(labelText: 'Name'),
          onChanged: (v) => draft.name = v,
        ),
        TextFormField(
          initialValue: draft.chatId,
          readOnly: isEdit,
          decoration: InputDecoration(
            labelText: 'Chat ID',
            helperText: isEdit
                ? 'Immutable decimal string.'
                : 'Decimal string, e.g. -1001234567890',
          ),
          keyboardType: TextInputType.number,
          inputFormatters: [FilteringTextInputFormatter.allow(RegExp(r'-?\d'))],
          onChanged: isEdit ? null : (v) => draft.chatId = v,
          validator: isEdit
              ? null
              : (v) => v != null && isTelegramDecimalId(v)
                    ? null
                    : 'Invalid chat ID.',
        ),
        TextFormField(
          initialValue: draft.messageThreadId,
          readOnly: isEdit,
          decoration: const InputDecoration(
            labelText: 'Topic ID (optional)',
            helperText: 'Empty means not a Forum topic address.',
          ),
          keyboardType: TextInputType.number,
          inputFormatters: [FilteringTextInputFormatter.digitsOnly],
          onChanged: isEdit ? null : (v) => draft.messageThreadId = v,
        ),
      ],
    ),
    CellGroup(
      title: 'Messages',
      children: [
        SwitchListTile(
          title: const Text('Inbound enabled'),
          value: draft.inboundEnabled,
          onChanged: (v) => setState(() => draft.inboundEnabled = v),
        ),
        SwitchListTile(
          title: const Text('Outbound enabled'),
          value: draft.outboundEnabled,
          onChanged: (v) => setState(() => draft.outboundEnabled = v),
        ),
      ],
    ),
    FieldGroup(
      title: 'Agent',
      children: [
        DropdownButtonFormField<String>(
          isExpanded: true,
          initialValue: draft.agentId.isEmpty ? null : draft.agentId,
          decoration: const InputDecoration(labelText: 'Default Agent'),
          items: [
            for (final a in widget.client.agents)
              DropdownMenuItem(
                value: a.agentId,
                child: Text(a.displayName.isEmpty ? a.name : a.displayName),
              ),
          ],
          onChanged: (v) => setState(() {
            draft.agentId = v ?? '';
            if (draft.agentOwnsModel(_selectedAgent(draft))) {
              draft.model = '';
              draft.selectableModels = '';
            }
          }),
        ),
        if (!draft.agentOwnsModel(_selectedAgent(draft))) ...[
          DropdownButtonFormField<String>(
            isExpanded: true,
            initialValue: draft.model.isEmpty ? null : draft.model,
            decoration: const InputDecoration(
              labelText: 'Model alias (optional)',
            ),
            items: [
              for (final alias in c.modelAliases())
                DropdownMenuItem(value: alias, child: Text(alias)),
            ],
            onChanged: (v) => setState(() => draft.model = v ?? ''),
          ),
          TextFormField(
            initialValue: draft.selectableAgentIds,
            decoration: const InputDecoration(
              labelText: 'Selectable Agent IDs',
            ),
            onChanged: (v) => draft.selectableAgentIds = v,
          ),
          TextFormField(
            initialValue: draft.selectableModels,
            decoration: const InputDecoration(
              labelText: 'Selectable model aliases',
            ),
            onChanged: (v) => draft.selectableModels = v,
          ),
        ],
      ],
    ),
    FieldGroup(
      title: 'Conversation',
      children: [
        DropdownButtonFormField<TelegramTriggerMode>(
          isExpanded: true,
          initialValue: draft.triggerMode,
          decoration: const InputDecoration(labelText: 'Trigger'),
          items: TelegramTriggerMode.values
              .where(
                (m) =>
                    m != TelegramTriggerMode.TELEGRAM_TRIGGER_MODE_UNSPECIFIED,
              )
              .map(
                (m) => DropdownMenuItem(
                  value: m,
                  child: Text(triggerModeLabel(m)),
                ),
              )
              .toList(),
          onChanged: (v) => setState(
            () => draft.triggerMode =
                v ?? TelegramTriggerMode.TELEGRAM_TRIGGER_MODE_ALL,
          ),
        ),
        DropdownButtonFormField<TelegramSessionPolicy>(
          isExpanded: true,
          initialValue: draft.sessionPolicy,
          decoration: const InputDecoration(labelText: 'Session policy'),
          items: TelegramSessionPolicy.values
              .where(
                (m) =>
                    m !=
                    TelegramSessionPolicy.TELEGRAM_SESSION_POLICY_UNSPECIFIED,
              )
              .map(
                (m) => DropdownMenuItem(
                  value: m,
                  child: Text(sessionPolicyLabel(m)),
                ),
              )
              .toList(),
          onChanged: (v) => setState(
            () => draft.sessionPolicy =
                v ?? TelegramSessionPolicy.TELEGRAM_SESSION_POLICY_DESTINATION,
          ),
        ),
        DropdownButtonFormField<TelegramReplyMode>(
          isExpanded: true,
          initialValue: draft.replyMode,
          decoration: const InputDecoration(labelText: 'Reply mode'),
          items: TelegramReplyMode.values
              .where(
                (m) => m != TelegramReplyMode.TELEGRAM_REPLY_MODE_UNSPECIFIED,
              )
              .map(
                (m) =>
                    DropdownMenuItem(value: m, child: Text(replyModeLabel(m))),
              )
              .toList(),
          onChanged: (v) => setState(
            () => draft.replyMode =
                v ?? TelegramReplyMode.TELEGRAM_REPLY_MODE_REPLY,
          ),
        ),
      ],
    ),
    CellGroup(
      children: [
        SwitchListTile(
          title: const Text('Debug output default on'),
          value: draft.debugDefault,
          onChanged: (v) => setState(() => draft.debugDefault = v),
        ),
      ],
    ),
    FieldGroup(
      title: 'People',
      children: [
        TextFormField(
          initialValue: draft.allowedUserIds,
          decoration: const InputDecoration(
            labelText: 'Allowed user IDs (optional)',
          ),
          onChanged: (v) => draft.allowedUserIds = v,
        ),
        TextFormField(
          initialValue: draft.controllerUserIds,
          decoration: const InputDecoration(
            labelText: 'Controller user IDs (optional)',
          ),
          onChanged: (v) => draft.controllerUserIds = v,
        ),
      ],
    ),
    if (canManage) ...[
      const SizedBox(height: 24),
      FilledButton(
        onPressed: c.writeBlocked ? null : _save,
        child: Text(isEdit ? 'Save destination' : 'Create destination'),
      ),
    ],
  ];
}

class TelegramDestinationDetailPage extends StatefulWidget {
  const TelegramDestinationDetailPage({
    super.key,
    required this.client,
    required this.destinationId,
  });
  final ClientContext client;
  final String destinationId;

  @override
  State<TelegramDestinationDetailPage> createState() =>
      _TelegramDestinationDetailPageState();
}

class _TelegramDestinationDetailPageState
    extends State<TelegramDestinationDetailPage>
    with _TelegramPage {
  final _testText = TextEditingController();

  @override
  void initState() {
    super.initState();
    unawaited(tg?.loadDestination(widget.destinationId));
  }

  @override
  void dispose() {
    _testText.dispose();
    super.dispose();
  }

  Future<void> _testSend() async {
    final c = tg;
    if (c == null) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Send test message?'),
        content: const Text(
          'This sends a real Telegram message to this destination.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(ctx, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(ctx, true),
            child: const Text('Send'),
          ),
        ],
      ),
    );
    if (confirmed != true || !mounted) return;
    final result = await c.sendTestMessage(
      widget.destinationId,
      text: _testText.text,
    );
    _testText.clear();
    if (!mounted) return;
    if (result.ok) {
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            result.messageIds.isEmpty
                ? 'Test message sent.'
                : 'Sent message IDs: ${result.messageIds.join(', ')}',
          ),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = tg;
    // The controller may still hold what another page read.
    final d = c?.destination?.id == widget.destinationId
        ? c!.destination
        : null;
    return page(
      title: 'Telegram destination',
      child: c == null || d == null
          ? notLoaded(
              loading: c?.destinationState == TelegramLoad.loading,
              error: c?.destinationError,
              retry: 'Load destination',
              onRetry: () => tg?.loadDestination(widget.destinationId),
            )
          : PageList(
              children: [
                DetailHeader(
                  title: d.name.isEmpty ? d.key : d.name,
                  status: d.verification.verified
                      ? 'Verified'
                      : 'Not verified yet — use test send.',
                  tone: d.verification.verified ? Tone.success : Tone.off,
                ),
                if (canManage) ...[
                  const SizedBox(height: 8),
                  FilledButton.icon(
                    onPressed: () => Navigator.push<void>(
                      context,
                      MaterialPageRoute(
                        builder: (_) => TelegramDestinationFormPage(
                          client: widget.client,
                          channelId: d.channelId,
                          destinationId: widget.destinationId,
                        ),
                      ),
                    ),
                    icon: const Icon(Icons.edit),
                    label: const Text('Edit'),
                  ),
                ],
                CellGroup(
                  children: [FactCell('Address', formatAddress(d), mono: true)],
                ),
                if (canManage)
                  FieldGroup(
                    title: 'Test',
                    children: [
                      TextField(
                        controller: _testText,
                        decoration: const InputDecoration(
                          labelText: 'Test message (optional)',
                        ),
                      ),
                      OutlinedButton(
                        onPressed: c.writeBlocked ? null : _testSend,
                        child: const Text('Send test message'),
                      ),
                    ],
                  ),
              ],
            ),
    );
  }
}

class TelegramProcessingListPage extends StatefulWidget {
  const TelegramProcessingListPage({super.key, required this.client});
  final ClientContext client;

  @override
  State<TelegramProcessingListPage> createState() =>
      _TelegramProcessingListPageState();
}

class _TelegramProcessingListPageState extends State<TelegramProcessingListPage>
    with _TelegramPage {
  @override
  void initState() {
    super.initState();
    unawaited(tg?.loadProcessingRecords());
  }

  @override
  Widget build(BuildContext context) {
    final c = tg;
    return page(
      title: 'Telegram processing',
      actions: [
        refreshAction(
          loading: c?.processingState == TelegramLoad.loading,
          onRefresh: c?.loadProcessingRecords,
        ),
      ],
      child: c == null
          ? const Center(child: Text('Unavailable.'))
          : RefreshIndicator(
              onRefresh: c.loadProcessingRecords,
              child: PageList(
                children: [
                  if (c.processingState == TelegramLoad.loading)
                    const LoadingLine(),
                  if (c.processingError != null) ErrorLine(c.processingError!),
                  if (c.processingState == TelegramLoad.ready &&
                      c.records.isEmpty)
                    const EmptyNote('No processing records.'),
                  CellGroup(
                    children: [
                      for (final r in c.records)
                        Cell(
                          tone: processingStatusTone(r.status),
                          title: r.id,
                          subtitle: processingStatusLabel(r.status),
                          value: r.hasCreatedAt()
                              ? shortTime(r.createdAt.toDateTime())
                              : null,
                          onTap: () => Navigator.push<void>(
                            context,
                            MaterialPageRoute(
                              builder: (_) => TelegramProcessingDetailPage(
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
    );
  }
}

class TelegramProcessingDetailPage extends StatefulWidget {
  const TelegramProcessingDetailPage({
    super.key,
    required this.client,
    required this.recordId,
  });
  final ClientContext client;
  final String recordId;

  @override
  State<TelegramProcessingDetailPage> createState() =>
      _TelegramProcessingDetailPageState();
}

class _TelegramProcessingDetailPageState
    extends State<TelegramProcessingDetailPage>
    with _TelegramPage {
  @override
  void initState() {
    super.initState();
    unawaited(tg?.loadProcessingRecord(widget.recordId));
  }

  Future<void> _resend() async {
    final c = tg;
    if (c == null) return;
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (ctx) => AlertDialog(
        title: const Text('Resend pending delivery?'),
        content: const Text(
          'Re-sends only segments that did not land. The Agent is never run again.',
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
    if (confirmed != true || !mounted) return;
    if (await c.resendReply(widget.recordId) && mounted) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(const SnackBar(content: Text('Resend completed')));
    }
  }

  @override
  Widget build(BuildContext context) {
    final c = tg;
    // The controller may still hold what another page read.
    final r = c?.record?.id == widget.recordId ? c!.record : null;
    final canResend =
        canManage &&
        r != null &&
        r.output.isNotEmpty &&
        (r.status ==
                TelegramProcessingStatus
                    .TELEGRAM_PROCESSING_STATUS_READY_TO_DELIVER ||
            r.status ==
                TelegramProcessingStatus.TELEGRAM_PROCESSING_STATUS_FAILED);
    return page(
      title: 'Processing record',
      child: c == null || r == null
          ? notLoaded(
              loading: c?.recordState == TelegramLoad.loading,
              error: c?.recordError,
              retry: 'Load record',
              onRetry: () => tg?.loadProcessingRecord(widget.recordId),
            )
          : PageList(
              children: [
                DetailHeader(
                  title: 'Update ${r.updateId}',
                  status: processingStatusLabel(r.status),
                  tone: processingStatusTone(r.status),
                ),
                if (canResend) ...[
                  const SizedBox(height: 8),
                  FilledButton(
                    onPressed: c.writeBlocked ? null : _resend,
                    child: const Text('Resend pending segments'),
                  ),
                ],
                if (!canManage)
                  const Note(
                    'Resending requires workspace owner or admin access.',
                  ),
                CellGroup(
                  children: [
                    if (r.error.isNotEmpty)
                      FactCell(
                        'Error',
                        r.error,
                        tone: processingStatusTone(r.status) == Tone.attention
                            ? Tone.attention
                            : Tone.danger,
                      ),
                    if (r.output.isNotEmpty)
                      FactCell('Stored output', '${r.output.length} chars'),
                    FactCell('Channel', r.channelId, mono: true),
                    FactCell('Record ID', r.id, mono: true),
                  ],
                ),
              ],
            ),
    );
  }
}
