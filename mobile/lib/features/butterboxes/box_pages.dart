import 'dart:async';

import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/butterbox.pb.dart';
import 'box_controller.dart';
import 'box_draft.dart';

/// Opens the Workspace's ButterBoxes. The list reads fresh from the server and
/// offers a reload when that read failed.
Future<void> openButterBoxes(BuildContext context, ClientContext client) async {
  final boxes = client.boxes;
  if (boxes == null) return;
  unawaited(boxes.loadBoxes());
  await openManagementPage(context, client, ButterBoxListPage(client: client));
}

Future<void> _openDetail(
  BuildContext context,
  ClientContext client,
  String id,
) => openManagementPage(
  context,
  client,
  ButterBoxDetailPage(client: client, id: id),
);

/// A scaffold that shows the controller's progress and safe errors the way
/// [ManagementPage] does for the client.
class _BoxScaffold extends StatelessWidget {
  const _BoxScaffold({
    required this.boxes,
    required this.title,
    required this.child,
    this.actions,
  });
  final ButterBoxController boxes;
  final String title;
  final List<Widget>? actions;
  final Widget child;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: boxes,
    builder: (context, _) => Scaffold(
      appBar: AppBar(title: Text(title), actions: actions),
      body: SafeArea(
        bottom: false,
        child: Column(
          children: [
            if (boxes.writing)
              const LinearProgressIndicator(semanticsLabel: 'Saving'),
            if (boxes.writeNotice != null)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: Semantics(
                  liveRegion: true,
                  child: Note(boxes.writeNotice!, tone: Tone.attention),
                ),
              ),
            if (boxes.writeError != null)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: ErrorLine(
                  boxes.writeError!,
                  key: const Key('box-write-error'),
                ),
              ),
            Expanded(child: child),
          ],
        ),
      ),
    ),
  );
}

String probeSummary(BoxProbe? probe) {
  if (probe == null) return 'Connection not tested';
  return switch (probe.state) {
    BoxProbeState.idle => 'Connection not tested',
    BoxProbeState.probing => 'Testing connection…',
    BoxProbeState.reachable =>
      'Reachable · ${probe.activeSessions} active session${probe.activeSessions == 1 ? '' : 's'}',
    BoxProbeState.unreachable =>
      probe.detail.isEmpty ? 'Unreachable' : 'Unreachable: ${probe.detail}',
    BoxProbeState.failed => 'Test failed: ${probe.detail}',
  };
}

/// A disabled box is quiet unless its last test says something is wrong.
Tone boxTone(ButterBox box, BoxProbe? probe) => switch (probe?.state) {
  BoxProbeState.probing => Tone.running,
  BoxProbeState.unreachable || BoxProbeState.failed => Tone.danger,
  BoxProbeState.reachable when box.enabled => Tone.success,
  _ => Tone.off,
};

class ButterBoxListPage extends StatelessWidget {
  const ButterBoxListPage({super.key, required this.client});
  final ClientContext client;

  @override
  Widget build(BuildContext context) {
    final boxes = client.boxes;
    if (boxes == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: boxes,
      builder: (context, _) => _BoxScaffold(
        boxes: boxes,
        title: 'ButterBoxes',
        actions: [
          IconButton(
            key: const Key('refresh-boxes'),
            tooltip: 'Refresh',
            onPressed: boxes.listState == BoxLoad.loading
                ? null
                : boxes.loadBoxes,
            icon: const Icon(Icons.refresh),
          ),
        ],
        child: RefreshIndicator(
          onRefresh: boxes.loadBoxes,
          child: PageList(
            children: [
              const Note(
                'A ButterBox is an agent VM that runs Pi and Cursor Agents. Butter holds its access token and talks to it; this app never connects to a Box.',
              ),
              CellGroup(
                children: [
                  Cell(
                    key: const Key('register-box'),
                    icon: Icons.add,
                    title: 'Register ButterBox',
                    enabled: !boxes.writing,
                    onTap: boxes.writing
                        ? null
                        : () => openManagementPage(
                            context,
                            client,
                            ButterBoxFormPage(client: client),
                          ),
                  ),
                ],
              ),
              if (boxes.listState == BoxLoad.loading) const LoadingLine(),
              if (boxes.listState == BoxLoad.failed)
                ErrorLine(
                  boxes.listError ?? 'ButterBoxes could not be loaded.',
                  key: const Key('box-list-error'),
                ),
              if (boxes.listState == BoxLoad.ready && boxes.boxes.isEmpty)
                const EmptyNote(
                  'No ButterBoxes yet',
                  text: 'Register a box to run Pi or Cursor Agents on it.',
                ),
              CellGroup(
                title: 'Boxes',
                children: [
                  for (final box in boxes.boxes)
                    Cell(
                      key: Key('box-${box.id}'),
                      tone: boxTone(box, boxes.probes[box.id]),
                      title: box.name,
                      subtitle: [
                        probeSummary(boxes.probes[box.id]),
                        [
                          box.enabled ? 'Enabled' : 'Disabled',
                          box.credentialSet
                              ? 'Access token set'
                              : 'No access token',
                        ].join(' · '),
                        box.baseUrl,
                      ].join('\n'),
                      subtitleLines: 12,
                      trailing: IconButton(
                        tooltip: 'Test connection to ${box.name}',
                        icon: const Icon(Icons.network_check),
                        onPressed:
                            boxes.probes[box.id]?.state == BoxProbeState.probing
                            ? null
                            : () => boxes.probe(box.id),
                      ),
                      onTap: () => _openDetail(context, client, box.id),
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

class ButterBoxDetailPage extends StatefulWidget {
  const ButterBoxDetailPage({
    super.key,
    required this.client,
    required this.id,
  });
  final ClientContext client;
  final String id;
  @override
  State<ButterBoxDetailPage> createState() => _ButterBoxDetailPageState();
}

class _ButterBoxDetailPageState extends State<ButterBoxDetailPage> {
  @override
  void initState() {
    super.initState();
    widget.client.boxes?.loadBox(widget.id);
  }

  Future<void> _replaceToken(ButterBoxController boxes, ButterBox box) async {
    final token = await showDialog<String>(
      context: context,
      builder: (_) => _TokenDialog(name: box.name),
    );
    if (token == null || !mounted) return;
    await boxes.replaceToken(box.id, token);
  }

  Future<void> _clearToken(ButterBoxController boxes, ButterBox box) async {
    final ok = await confirmChange(
      context,
      'Clear access token?',
      'Butter will stop sending a token to "${box.name}". Agents on it fail if the box requires one. The old token is not recoverable from here.',
      action: 'Clear token',
    );
    if (ok && mounted) await boxes.clearToken(box.id);
  }

  Future<void> _delete(ButterBoxController boxes, ButterBox box) async {
    final ok = await confirmChange(
      context,
      'Delete ButterBox?',
      'Delete "${box.name}"? Butter forgets this box and its access token; nothing is deleted on the box itself. A box that Agents still use cannot be deleted.',
      action: 'Delete',
    );
    if (!ok || !mounted) return;
    if (await boxes.delete(box.id) && mounted && Navigator.canPop(context)) {
      Navigator.pop(context);
    }
  }

  @override
  Widget build(BuildContext context) {
    final boxes = widget.client.boxes;
    if (boxes == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: boxes,
      builder: (context, _) {
        final box = boxes.box?.id == widget.id ? boxes.box : null;
        final loading = boxes.boxState == BoxLoad.loading;
        return _BoxScaffold(
          boxes: boxes,
          title: 'ButterBox',
          actions: [
            if (box != null)
              IconButton(
                key: const Key('refresh-box'),
                tooltip: 'Refresh',
                onPressed: loading ? null : () => boxes.loadBox(box.id),
                icon: const Icon(Icons.refresh),
              ),
          ],
          child: box == null
              ? PageList(
                  children: [
                    if (loading) const LoadingLine(),
                    if (boxes.boxError != null)
                      ErrorLine(
                        boxes.boxError!,
                        key: const Key('box-detail-error'),
                      ),
                    TextButton(
                      onPressed: loading
                          ? null
                          : () => boxes.loadBox(widget.id),
                      child: const Text('Load ButterBox'),
                    ),
                  ],
                )
              : _detail(context, boxes, box),
        );
      },
    );
  }

  Widget _detail(
    BuildContext context,
    ButterBoxController boxes,
    ButterBox box,
  ) {
    final probe = boxes.probes[box.id];
    final busy = boxes.writing;
    final probing = probe?.state == BoxProbeState.probing;
    final settled = !busy && !boxes.unconfirmed;
    return PageList(
      children: [
        DetailHeader(
          title: box.name,
          status: [
            if (!box.enabled) 'Disabled',
            probeSummary(probe),
          ].join(' · '),
          statusKey: const Key('box-probe'),
          tone: boxTone(box, probe),
        ),
        const SizedBox(height: 8),
        FilledButton.icon(
          key: const Key('edit-box'),
          onPressed: busy
              ? null
              : () => openManagementPage(
                  context,
                  widget.client,
                  ButterBoxFormPage(client: widget.client, base: box),
                ),
          icon: const Icon(Icons.edit),
          label: const Text('Edit'),
        ),
        CellGroup(
          title: 'Connection',
          footer:
              'The token is write-only: it is encrypted on the server and never shown again.',
          children: [
            FactCell('Address', box.baseUrl, mono: true),
            FactCell('ID', box.id, mono: true),
            FactCell(
              'State',
              box.enabled
                  ? 'Enabled'
                  : 'Disabled — not offered for new Agent bindings',
            ),
            FactCell(
              'Access token',
              box.credentialSet
                  ? 'Set${box.hasCredentialUpdatedAt() ? ' · updated ${box.credentialUpdatedAt.toDateTime().toLocal()}' : ''}'
                  : 'None',
              key: const Key('box-token-state'),
            ),
          ],
        ),
        CellGroup(
          children: [
            Cell(
              key: const Key('probe-box'),
              icon: Icons.network_check,
              title: 'Test connection',
              chevron: false,
              enabled: !probing,
              onTap: probing ? null : () => boxes.probe(box.id),
            ),
            Cell(
              key: const Key('replace-token'),
              icon: Icons.key,
              title: box.credentialSet
                  ? 'Replace access token'
                  : 'Set access token',
              chevron: false,
              enabled: settled,
              onTap: settled ? () => _replaceToken(boxes, box) : null,
            ),
          ],
        ),
        CellGroup(
          children: [
            if (box.credentialSet)
              Cell(
                key: const Key('clear-token'),
                icon: Icons.key_off,
                title: 'Clear access token',
                danger: true,
                enabled: settled,
                onTap: settled ? () => _clearToken(boxes, box) : null,
              ),
            Cell(
              key: const Key('delete-box'),
              icon: Icons.delete_outline,
              title: 'Delete',
              danger: true,
              enabled: settled,
              onTap: settled ? () => _delete(boxes, box) : null,
            ),
          ],
        ),
      ],
    );
  }
}

/// Asks for the replacement token. The text lives only in this dialog; it is
/// handed back once and never stored or logged.
class _TokenDialog extends StatefulWidget {
  const _TokenDialog({required this.name});
  final String name;
  @override
  State<_TokenDialog> createState() => _TokenDialogState();
}

class _TokenDialogState extends State<_TokenDialog> {
  final _controller = TextEditingController();
  bool _empty = true;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    title: const Text('Access token'),
    content: SingleChildScrollView(
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            'Enter the access token for "${widget.name}". It replaces the stored token and is never shown again. To remove the token, use Clear access token.',
          ),
          const SizedBox(height: 16),
          TextField(
            key: const Key('token-field'),
            controller: _controller,
            obscureText: true,
            autocorrect: false,
            enableSuggestions: false,
            autofillHints: const [],
            decoration: const InputDecoration(labelText: 'New access token'),
            onChanged: (v) => setState(() => _empty = v.trim().isEmpty),
          ),
        ],
      ),
    ),
    actions: [
      TextButton(
        onPressed: () => Navigator.pop(context),
        child: const Text('Cancel'),
      ),
      FilledButton(
        key: const Key('save-token'),
        onPressed: _empty
            ? null
            : () => Navigator.pop(context, _controller.text.trim()),
        child: const Text('Save token'),
      ),
    ],
  );
}

class ButterBoxFormPage extends StatefulWidget {
  const ButterBoxFormPage({super.key, required this.client, this.base});
  final ClientContext client;
  final ButterBox? base;
  @override
  State<ButterBoxFormPage> createState() => _ButterBoxFormPageState();
}

class _ButterBoxFormPageState extends State<ButterBoxFormPage> {
  final _form = GlobalKey<FormState>();
  late final _name = TextEditingController(text: widget.base?.name ?? '');
  late final _url = TextEditingController(text: widget.base?.baseUrl ?? '');
  final _token = TextEditingController();
  late bool _enabled = widget.base?.enabled ?? true;
  bool _dirty = false;
  bool _saved = false;

  @override
  void dispose() {
    _name.dispose();
    _url.dispose();
    _token.dispose();
    super.dispose();
  }

  Future<void> _save(ButterBoxController boxes) async {
    if (!_form.currentState!.validate()) return;
    FocusScope.of(context).unfocus();
    final base = widget.base;
    final ok = base == null
        ? await boxes.create(
            name: _name.text,
            baseUrl: _url.text,
            enabled: _enabled,
            accessToken: _token.text.trim(),
          )
        : await boxes.update(
            id: base.id,
            name: _name.text,
            baseUrl: _url.text,
            enabled: _enabled,
          );
    if (!mounted || !ok) return;
    // The token field is sensitive: drop it as soon as it was sent.
    _token.clear();
    setState(() {
      _saved = true;
      _dirty = false;
    });
    if (Navigator.canPop(context)) Navigator.pop(context);
  }

  @override
  Widget build(BuildContext context) {
    final boxes = widget.client.boxes;
    if (boxes == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: boxes,
      builder: (context, _) {
        final locked = boxes.writing || _saved;
        return DraftGuard(
          dirty: _dirty,
          busy: boxes.writing,
          child: _BoxScaffold(
            boxes: boxes,
            title: widget.base == null
                ? 'Register ButterBox'
                : 'Edit ButterBox',
            child: Form(
              key: _form,
              child: SingleChildScrollView(
                padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  children: [
                    FieldGroup(
                      children: [
                        TextFormField(
                          key: const Key('box-name'),
                          controller: _name,
                          enabled: !locked,
                          decoration: const InputDecoration(
                            labelText: 'Name',
                            helperText: 'Unique within the Workspace.',
                          ),
                          validator: validateBoxName,
                          onChanged: (_) => setState(() => _dirty = true),
                        ),
                        TextFormField(
                          key: const Key('box-url'),
                          controller: _url,
                          enabled: !locked,
                          keyboardType: TextInputType.url,
                          autocorrect: false,
                          decoration: const InputDecoration(
                            labelText: 'Base URL',
                            helperText:
                                'The box\'s HTTP address, e.g. https://box.example.com. The Butter server connects to it.',
                            helperMaxLines: 3,
                          ),
                          validator: validateBoxUrl,
                          onChanged: (_) => setState(() => _dirty = true),
                        ),
                      ],
                    ),
                    CellGroup(
                      children: [
                        SwitchListTile(
                          key: const Key('box-enabled'),
                          title: const Text('Enabled'),
                          subtitle: const Text(
                            'A disabled box is not offered for new Pi or Cursor Agent bindings. Agents already bound to it keep working.',
                          ),
                          value: _enabled,
                          onChanged: locked
                              ? null
                              : (v) => setState(() {
                                  _enabled = v;
                                  _dirty = true;
                                }),
                        ),
                      ],
                    ),
                    if (widget.base == null)
                      FieldGroup(
                        children: [
                          TextFormField(
                            key: const Key('box-token'),
                            controller: _token,
                            enabled: !locked,
                            obscureText: true,
                            autocorrect: false,
                            enableSuggestions: false,
                            autofillHints: const [],
                            decoration: const InputDecoration(
                              labelText: 'Access token (optional)',
                              helperText:
                                  'Write-only: encrypted on the server and never shown again.',
                            ),
                            onChanged: (_) => setState(() => _dirty = true),
                          ),
                        ],
                      )
                    else
                      const Padding(
                        padding: EdgeInsets.only(top: 12),
                        child: Note(
                          'The access token is managed separately: use Replace or Clear access token on the box\'s page. Saving here never changes it.',
                        ),
                      ),
                    const SizedBox(height: 24),
                    FilledButton(
                      key: const Key('save-box'),
                      onPressed: locked || boxes.unconfirmed
                          ? null
                          : () => _save(boxes),
                      child: Text(_saved ? 'Saved' : 'Save ButterBox'),
                    ),
                    if (boxes.unconfirmed)
                      const Note(
                        'Leave this form and refresh the ButterBox to reconcile the outcome before saving again.',
                      ),
                  ],
                ),
              ),
            ),
          ),
        );
      },
    );
  }
}
