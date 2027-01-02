import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import '../../gen/agents/v1/agent_service.pb.dart';
import '../chat/agent_avatar.dart';
import '../chat/message_view.dart';
import 'session_controller.dart';
import 'session_events.dart';
import 'session_key.dart';

/// A time without its fraction of a second.
String _wholeSeconds(DateTime at) => at.toLocal().toString().split('.').first;

Future<void> openSessions(BuildContext context, ClientContext client) async {
  final ctl = client.sessions;
  if (ctl == null) return;
  ctl.draftFilters = ctl.appliedFilters;
  unawaited(ctl.loadPage());
  await openManagementPage(context, client, SessionsPage(client: client));
}

class SessionsPage extends StatefulWidget {
  const SessionsPage({super.key, required this.client});
  final ClientContext client;

  @override
  State<SessionsPage> createState() => _SessionsPageState();
}

class _SessionsPageState extends State<SessionsPage> {
  SessionController? get _ctl => widget.client.sessions;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      final ctl = _ctl;
      if (ctl == null) return;
      ctl.draftFilters = ctl.appliedFilters;
      unawaited(ctl.loadPage());
    });
  }

  @override
  Widget build(BuildContext context) {
    final ctl = _ctl;
    if (ctl == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: ctl,
      builder: (context, _) => ManagementPage(
        client: widget.client,
        title: 'Sessions',
        actions: [
          IconButton(
            tooltip: 'Refresh',
            onPressed: ctl.listState == SessionLoad.loading
                ? null
                : ctl.loadPage,
            icon: const Icon(Icons.refresh),
          ),
        ],
        child: RefreshIndicator(
          onRefresh: ctl.loadPage,
          child: PageList(
            children: [
              const Note(
                'Browse ADK sessions you may access in this Workspace. '
                'Replies use ReplySession and do not open Chat threads for '
                'automations, Linear or other entry points.',
              ),
              _Filters(ctl: ctl),
              if (ctl.listState == SessionLoad.loading) const LoadingLine(),
              if (ctl.listError != null) ErrorLine(ctl.listError!),
              if (ctl.listState == SessionLoad.ready && ctl.sessions.isEmpty)
                const EmptyNote('No sessions match the current filters.'),
              CellGroup(
                children: [
                  for (final info in ctl.sessions)
                    _SessionRow(info: info, onTap: () => _openDetail(info)),
                ],
              ),
              const SizedBox(height: 8),
              _PaginationBar(ctl: ctl),
            ],
          ),
        ),
      ),
    );
  }

  Future<void> _openDetail(SessionInfo info) async {
    final ctl = _ctl;
    if (ctl == null) return;
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (_) => SessionDetailPage(
          client: widget.client,
          sessionKey: SessionKey.fromInfo(info),
        ),
      ),
    );
    if (mounted) unawaited(ctl.loadPage());
  }
}

class _Filters extends StatefulWidget {
  const _Filters({required this.ctl});
  final SessionController ctl;

  @override
  State<_Filters> createState() => _FiltersState();
}

class _FiltersState extends State<_Filters> {
  late final _app = TextEditingController(
    text: widget.ctl.draftFilters.appName,
  );
  late final _user = TextEditingController(
    text: widget.ctl.draftFilters.userId,
  );

  @override
  void dispose() {
    _app.dispose();
    _user.dispose();
    super.dispose();
  }

  Future<void> _pickStart() async {
    final date = await showDatePicker(
      context: context,
      firstDate: DateTime(2020),
      lastDate: DateTime.now().add(const Duration(days: 1)),
      initialDate: widget.ctl.draftFilters.startTime ?? DateTime.now(),
    );
    if (date == null || !mounted) return;
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(
        widget.ctl.draftFilters.startTime ?? DateTime.now(),
      ),
    );
    if (time == null || !mounted) return;
    setState(() {
      widget.ctl.draftFilters = widget.ctl.draftFilters.copyWith(
        startTime: DateTime(
          date.year,
          date.month,
          date.day,
          time.hour,
          time.minute,
        ),
      );
    });
  }

  Future<void> _pickEnd() async {
    final date = await showDatePicker(
      context: context,
      firstDate: DateTime(2020),
      lastDate: DateTime.now().add(const Duration(days: 1)),
      initialDate: widget.ctl.draftFilters.endTime ?? DateTime.now(),
    );
    if (date == null || !mounted) return;
    final time = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.fromDateTime(
        widget.ctl.draftFilters.endTime ?? DateTime.now(),
      ),
    );
    if (time == null || !mounted) return;
    setState(() {
      widget.ctl.draftFilters = widget.ctl.draftFilters.copyWith(
        endTime: DateTime(
          date.year,
          date.month,
          date.day,
          time.hour,
          time.minute,
        ),
      );
    });
  }

  /// What the list shows now, so that closed filters are not forgotten.
  String get _applied {
    final f = widget.ctl.appliedFilters;
    final parts = [
      if (f.appName.isNotEmpty) f.appName,
      if (f.userId.isNotEmpty) f.userId,
      if (f.startTime != null) 'from ${_wholeSeconds(f.startTime!)}',
      if (f.endTime != null) 'to ${_wholeSeconds(f.endTime!)}',
    ];
    return parts.isEmpty ? 'None applied' : parts.join(' · ');
  }

  @override
  Widget build(BuildContext context) {
    final draft = widget.ctl.draftFilters;
    return CellGroup(
      children: [
        ExpansionTile(
          key: const Key('session-filters'),
          title: const Text('Filters'),
          subtitle: Text(_applied),
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 8),
              child: Column(
                children: [
                  TextField(
                    controller: _app,
                    decoration: const InputDecoration(
                      labelText: 'Channel (app name)',
                      hintText: 'Empty = all channels',
                    ),
                    onChanged: (v) => widget.ctl.draftFilters = widget
                        .ctl
                        .draftFilters
                        .copyWith(appName: v.trim()),
                  ),
                  const SizedBox(height: 12),
                  TextField(
                    controller: _user,
                    decoration: const InputDecoration(
                      labelText: 'User ID',
                      helperText:
                          'Workspace owners and admins may filter another user.',
                    ),
                    onChanged: (v) => widget.ctl.draftFilters = widget
                        .ctl
                        .draftFilters
                        .copyWith(userId: v.trim()),
                  ),
                ],
              ),
            ),
            Cell(
              title: 'From',
              subtitle: draft.startTime == null
                  ? 'Any time'
                  : _wholeSeconds(draft.startTime!),
              trailing: IconButton(
                tooltip: 'Clear start time',
                onPressed: draft.startTime == null
                    ? null
                    : () => setState(
                        () => widget.ctl.draftFilters = widget.ctl.draftFilters
                            .copyWith(clearStart: true),
                      ),
                icon: const Icon(Icons.clear),
              ),
              onTap: _pickStart,
            ),
            Cell(
              title: 'To',
              subtitle: draft.endTime == null
                  ? 'Any time'
                  : _wholeSeconds(draft.endTime!),
              trailing: IconButton(
                tooltip: 'Clear end time',
                onPressed: draft.endTime == null
                    ? null
                    : () => setState(
                        () => widget.ctl.draftFilters = widget.ctl.draftFilters
                            .copyWith(clearEnd: true),
                      ),
                icon: const Icon(Icons.clear),
              ),
              onTap: _pickEnd,
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(16, 4, 16, 16),
              child: SizedBox(
                width: double.infinity,
                child: FilledButton(
                  onPressed: widget.ctl.listState == SessionLoad.loading
                      ? null
                      : () => widget.ctl.applyFilters(),
                  child: const Text('Apply filters'),
                ),
              ),
            ),
          ],
        ),
      ],
    );
  }
}

class _PaginationBar extends StatelessWidget {
  const _PaginationBar({required this.ctl});
  final SessionController ctl;

  @override
  Widget build(BuildContext context) => Row(
    children: [
      Expanded(
        child: Text(
          'Showing ${ctl.sessions.length} of ${ctl.total} sessions · page ${ctl.pageIndex + 1}',
          style: Theme.of(context).textTheme.labelMedium,
        ),
      ),
      IconButton(
        tooltip: 'Previous page',
        onPressed: ctl.canPrevPage && ctl.listState != SessionLoad.loading
            ? ctl.prevPage
            : null,
        icon: const Icon(Icons.chevron_left),
      ),
      IconButton(
        tooltip: 'Next page',
        onPressed: ctl.canNextPage && ctl.listState != SessionLoad.loading
            ? ctl.nextPage
            : null,
        icon: const Icon(Icons.chevron_right),
      ),
    ],
  );
}

class _SessionRow extends StatelessWidget {
  const _SessionRow({required this.info, required this.onTap});
  final SessionInfo info;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => Cell(
    title: info.title.isNotEmpty ? info.title : info.sessionId,
    subtitle: '${info.appName} · ${info.userId}\n${info.turnCount} turns',
    subtitleLines: 5,
    value: info.hasLastUpdateTime()
        ? shortTime(info.lastUpdateTime.toDateTime())
        : '—',
    onTap: onTap,
  );
}

class SessionDetailPage extends StatefulWidget {
  const SessionDetailPage({
    super.key,
    required this.client,
    required this.sessionKey,
  });
  final ClientContext client;
  final SessionKey sessionKey;

  @override
  State<SessionDetailPage> createState() => _SessionDetailPageState();
}

class _SessionDetailPageState extends State<SessionDetailPage> {
  SessionController? get _ctl => widget.client.sessions;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      unawaited(_ctl?.openSession(widget.sessionKey));
    });
  }

  @override
  Widget build(BuildContext context) {
    final ctl = _ctl;
    if (ctl == null) return const SizedBox.shrink();
    return ListenableBuilder(
      listenable: ctl,
      builder: (context, _) {
        final detail = ctl.detail;
        final info = detail?.session;
        return Scaffold(
          appBar: AppBar(
            title: const Text('Session'),
            actions: [
              IconButton(
                tooltip: 'Rename title',
                onPressed: ctl.renameBlocked ? null : () => _rename(ctl, info),
                icon: const Icon(Icons.edit),
              ),
              IconButton(
                tooltip: 'Delete session',
                onPressed: ctl.deleteBlocked ? null : () => _delete(ctl),
                icon: const Icon(Icons.delete_outline),
              ),
            ],
          ),
          body: SafeArea(child: _buildBody(ctl, detail, info)),
          // Below the conversation, which is read to its end before it is
          // answered.
          bottomNavigationBar: info == null
              ? null
              : SafeArea(
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(16, 8, 16, 8),
                    child: FilledButton.icon(
                      onPressed: ctl.replyBlocked ? null : () => _reply(ctl),
                      icon: const Icon(Icons.reply),
                      label: const Text('Reply'),
                    ),
                  ),
                ),
        );
      },
    );
  }

  Widget _buildBody(
    SessionController ctl,
    SessionDetail? detail,
    SessionInfo? info,
  ) {
    if (ctl.detailState == SessionLoad.loading && detail == null) {
      return const PageList(children: [LoadingLine()]);
    }
    if (ctl.detailError != null && detail == null) {
      return PageList(children: [ErrorLine(ctl.detailError!)]);
    }
    if (detail == null || info == null) {
      return const PageList(children: [EmptyNote('Session not found.')]);
    }
    final events = parseSessionEvents(detail.events);
    final partial =
        !ctl.showAllEvents &&
        events.length >= SessionController.recentEventsLimit;
    final duration = formatSessionDetailDuration(
      detail.hasDuration() ? detail.duration : null,
    );
    return PageList(
      children: [
        DetailHeader(
          title: info.title.isNotEmpty ? info.title : info.sessionId,
          subtitle: info.title.isNotEmpty ? info.sessionId : null,
        ),
        if (ctl.detailState == SessionLoad.loading) const LoadingLine(),
        if (ctl.renameOutcomeNotice != null)
          Semantics(
            liveRegion: true,
            child: Note(ctl.renameOutcomeNotice!, tone: Tone.attention),
          ),
        if (ctl.deleteError != null) ErrorLine(ctl.deleteError!),
        if (ctl.replyError != null) ErrorLine(ctl.replyError!),
        CellGroup(
          children: [
            ExpansionTile(
              key: const Key('session-facts'),
              title: const Text('Details'),
              subtitle: Text('${info.appName} · ${info.userId}'),
              children: [
                _FactList([
                  FactCell('User', info.userId, mono: true),
                  FactCell('Channel', info.appName, mono: true),
                  FactCell(
                    'Last update',
                    info.hasLastUpdateTime()
                        ? _wholeSeconds(info.lastUpdateTime.toDateTime())
                        : '—',
                  ),
                  FactCell(
                    partial ? 'Duration (recent)' : 'Duration',
                    duration,
                  ),
                  FactCell(
                    partial ? 'Turns (recent)' : 'Turns',
                    '${info.turnCount}',
                  ),
                ]),
              ],
            ),
            if (info.state.fields.isEmpty)
              const FactCell('Memory context', 'No session state recorded.')
            else
              ExpansionTile(
                key: const Key('session-state'),
                title: const Text('Memory context'),
                childrenPadding: const EdgeInsets.fromLTRB(16, 0, 16, 16),
                expandedAlignment: Alignment.centerLeft,
                children: [
                  _Json(info.state.fields.map((k, v) => MapEntry(k, '$v'))),
                ],
              ),
            Cell(
              icon: Icons.history,
              title: ctl.showAllEvents
                  ? 'Show recent ${SessionController.recentEventsLimit}'
                  : 'Show full history',
              chevron: false,
              onTap: ctl.detailState == SessionLoad.loading
                  ? null
                  : ctl.toggleFullHistory,
            ),
          ],
        ),
        SectionTitle('Event log (${events.length}${partial ? '+' : ''})'),
        if (partial)
          const Note(
            'Showing the most recent ${SessionController.recentEventsLimit} events. '
            'Duration and turn count reflect this range.',
          ),
        for (final (i, event) in events.indexed)
          _EventView(
            event: event,
            named: i == 0 || events[i - 1].author != event.author,
            icon: _iconOf(event.author),
          ),
      ],
    );
  }

  Uri? _iconOf(String author) {
    for (final agent in widget.client.agents) {
      if (agent.name == author) return agentIconUri(agent);
    }
    return null;
  }

  Future<void> _rename(SessionController ctl, SessionInfo? info) async {
    final controller = TextEditingController(text: info?.title ?? '');
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Rename session'),
        content: TextField(
          controller: controller,
          decoration: const InputDecoration(labelText: 'Title'),
          maxLength: 100,
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Cancel'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Save'),
          ),
        ],
      ),
    );
    if (ok != true || !mounted) return;
    await ctl.rename(widget.sessionKey, controller.text);
  }

  Future<void> _delete(SessionController ctl) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Delete session?'),
        content: Text(
          'Delete session "${widget.sessionKey.sessionId}" and its events? '
          'AG-UI threads are stopped on the server before deletion.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Keep'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Delete'),
          ),
        ],
      ),
    );
    if (ok != true || !mounted) return;
    final deleted = await ctl.deleteSession(widget.sessionKey);
    if (deleted && mounted) Navigator.pop(context);
  }

  Future<void> _reply(SessionController ctl) async {
    final agents = widget.client.agents;
    if (agents.isEmpty) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(content: Text('Load Agents in this Workspace first.')),
      );
      return;
    }
    var agentId = agents.first.agentId;
    final message = TextEditingController();
    final result = await showDialog<bool>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, setLocal) => AlertDialog(
          title: const Text('Reply to session'),
          content: SingleChildScrollView(
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Text(
                  'Sends one message through ReplySession with the Workspace header. '
                  'This does not open or migrate the session into Chat.',
                ),
                const SizedBox(height: 12),
                DropdownButtonFormField<String>(
                  isExpanded: true,
                  initialValue: agentId,
                  decoration: const InputDecoration(labelText: 'Agent'),
                  items: [
                    for (final a in agents)
                      DropdownMenuItem(
                        value: a.agentId,
                        child: Text(
                          a.displayName.isEmpty ? a.name : a.displayName,
                          maxLines: 1,
                          overflow: TextOverflow.ellipsis,
                        ),
                      ),
                  ],
                  onChanged: (v) => setLocal(() => agentId = v ?? agentId),
                ),
                const SizedBox(height: 12),
                TextField(
                  controller: message,
                  decoration: const InputDecoration(labelText: 'Message'),
                  minLines: 2,
                  maxLines: 6,
                ),
              ],
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context, false),
              child: const Text('Cancel'),
            ),
            FilledButton(
              onPressed: () => Navigator.pop(context, true),
              child: const Text('Send'),
            ),
          ],
        ),
      ),
    );
    if (result != true || !mounted) return;
    final reply = await ctl.reply(
      key: widget.sessionKey,
      agentId: agentId,
      message: message.text,
    );
    if (!mounted) return;
    if (reply.response != null) {
      await showDialog<void>(
        context: context,
        builder: (context) => AlertDialog(
          title: const Text('Agent reply'),
          content: SingleChildScrollView(
            child: SelectableText(reply.response!),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.pop(context),
              child: const Text('Close'),
            ),
          ],
        ),
      );
    } else if (reply.unconfirmed) {
      ScaffoldMessenger.of(context).showSnackBar(
        const SnackBar(
          content: Text(
            'Reply not confirmed; it may still have run. Reload before sending again.',
          ),
        ),
      );
    } else if (reply.error != null) {
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(reply.error!)));
    }
  }
}

/// Facts inside a row that opens, with the lines a [CellGroup] draws.
class _FactList extends StatelessWidget {
  const _FactList(this.facts);
  final List<Widget> facts;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      for (final fact in facts) ...[const Divider(height: 1, indent: 16), fact],
    ],
  );
}

class _Json extends StatelessWidget {
  const _Json(this.value);
  final Object? value;
  @override
  Widget build(BuildContext context) => SelectableText(
    const JsonEncoder.withIndent('  ').convert(value),
    style: const TextStyle(
      fontFamily: 'monospace',
      fontFamilyFallback: ['Menlo', 'Courier'],
      fontSize: 12,
    ),
  );
}

/// One event, as Chat shows a message: what the user said in a bubble on the
/// right, the Agent's words over the full width, tool calls as rows that open.
class _EventView extends StatelessWidget {
  const _EventView({required this.event, required this.named, this.icon});
  final ParsedSessionEvent event;

  /// Whether the author is named, which the events of one author after another
  /// do once.
  final bool named;
  final Uri? icon;

  bool get _user => event.author == 'user';

  Future<void> _openTrace() async {
    final url = event.traceUrl;
    if (url == null || url.isEmpty) return;
    final uri = Uri.tryParse(url);
    if (uri == null || uri.scheme != 'http' && uri.scheme != 'https') return;
    await launchUrl(uri, mode: LaunchMode.externalApplication);
  }

  @override
  Widget build(BuildContext context) {
    final empty =
        event.textParts.isEmpty &&
        event.functionCalls.isEmpty &&
        event.functionResponses.isEmpty;
    return Padding(
      padding: EdgeInsets.only(top: named ? 20 : 8),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          if (named && !_user) ...[_author(context), const SizedBox(height: 4)],
          for (final part in event.textParts)
            Padding(
              padding: const EdgeInsets.symmetric(vertical: 3),
              child: _user
                  ? _bubble(context, part.text)
                  : SelectionArea(child: ChatMarkdown(data: part.text)),
            ),
          for (final call in event.functionCalls)
            _ToolRow(
              title: 'Tool call: ${call.name}',
              icon: Icons.build_outlined,
              value: call.args,
            ),
          for (final response in event.functionResponses)
            _ToolRow(
              title: 'Tool response: ${response.name}',
              icon: Icons.subdirectory_arrow_left,
              value: response.response,
            ),
          if (empty)
            Align(
              alignment: _user ? Alignment.centerRight : Alignment.centerLeft,
              child: const Note('No content.'),
            ),
          _when(context),
        ],
      ),
    );
  }

  Widget _author(BuildContext context) => Row(
    children: [
      AgentAvatar(name: event.author, icon: icon, radius: 9),
      const SizedBox(width: 8),
      Flexible(
        child: Text(
          event.author,
          overflow: TextOverflow.ellipsis,
          style: Theme.of(context).textTheme.labelMedium,
        ),
      ),
    ],
  );

  Widget _bubble(BuildContext context, String text) => Align(
    alignment: Alignment.centerRight,
    child: ConstrainedBox(
      constraints: BoxConstraints(
        maxWidth: MediaQuery.sizeOf(context).width * 0.8,
      ),
      child: DecoratedBox(
        decoration: BoxDecoration(
          color: Theme.of(context).colorScheme.surfaceContainerHighest,
          borderRadius: const BorderRadius.all(
            Radius.circular(20),
          ).copyWith(bottomRight: const Radius.circular(6)),
        ),
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 10),
          child: SelectableText(text),
        ),
      ),
    ),
  );

  /// When it happened, and its trace.
  Widget _when(BuildContext context) {
    final style = Theme.of(context).textTheme.labelSmall;
    final url = event.traceUrl ?? '', id = event.traceId ?? '';
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: 4, vertical: 2),
      child: Wrap(
        alignment: _user ? WrapAlignment.end : WrapAlignment.start,
        crossAxisAlignment: WrapCrossAlignment.center,
        spacing: 8,
        children: [
          if (event.timestamp != null)
            Text(_wholeSeconds(event.timestamp!), style: style),
          if (url.isNotEmpty)
            TextButton(onPressed: _openTrace, child: const Text('Trace'))
          else if (id.isNotEmpty)
            Text(id.length > 12 ? '${id.substring(0, 12)}…' : id, style: style),
        ],
      ),
    );
  }
}

/// What went into a tool or came out of it, in full when opened.
class _ToolRow extends StatelessWidget {
  const _ToolRow({
    required this.title,
    required this.icon,
    required this.value,
  });
  final String title;
  final IconData icon;
  final Object? value;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 3),
    child: Card(
      clipBehavior: Clip.antiAlias,
      child: ExpansionTile(
        dense: true,
        minTileHeight: 44,
        tilePadding: const EdgeInsets.symmetric(horizontal: 14),
        leading: Icon(icon, size: 16),
        title: Text(
          title,
          style: Theme.of(context).textTheme.bodySmall?.copyWith(
            fontSize: 14,
            fontWeight: FontWeight.w500,
          ),
        ),
        childrenPadding: const EdgeInsets.fromLTRB(14, 0, 14, 12),
        expandedAlignment: Alignment.centerLeft,
        children: [_Json(value)],
      ),
    ),
  );
}
