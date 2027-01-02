import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import '../../app/client_context.dart';
import '../../core/management_page.dart';
import '../../core/motion.dart';
import '../../gen/agents/v1/agent.pb.dart';
import 'agent_avatar.dart';
import 'chat_controller.dart';
import 'chat_model.dart';
import 'composer.dart';
import 'image_chooser.dart';
import 'last_run_input.dart';
import 'notice_card.dart';
import 'a2ui_in_chat.dart';
import 'run_request.dart';
import 'threads.dart';

/// Threads of the selected Workspace, with search, rename and a new chat.
class ThreadListPage extends StatefulWidget {
  const ThreadListPage({
    super.key,
    required this.client,
    this.chooser = const ImageChooser(),
  });
  final ClientContext client;
  final ImageChooser chooser;
  @override
  State<ThreadListPage> createState() => _ThreadListPageState();
}

class _ThreadListPageState extends State<ThreadListPage> {
  late final ChatController? _chat = widget.client.chat;
  final _search = TextEditingController();
  bool _picking = false;

  @override
  void initState() {
    super.initState();
    unawaited(_chat?.loadThreads());
  }

  @override
  void dispose() {
    _search.dispose();
    super.dispose();
  }

  Future<void> _open(Widget page) async {
    await openManagementPage(context, widget.client, page);
    // Back on the list: titles and new threads are read again, once.
    if (mounted) unawaited(_chat?.loadThreads());
  }

  Future<void> _newChat() async {
    final chat = _chat!;
    setState(() => _picking = true);
    final agent = await showFocusPanel<Agent>(
      context,
      builder: (context) => _AgentPicker(agents: chat.agents),
    );
    if (!mounted) return;
    setState(() => _picking = false);
    if (agent == null) return;
    chat.startThread(agent);
    await _open(ChatPage(client: widget.client, chooser: widget.chooser));
  }

  Future<void> _openThread(ThreadRow row) async {
    final chat = _chat!;
    unawaited(chat.openThread(row));
    await _open(ChatPage(client: widget.client, chooser: widget.chooser));
  }

  Future<void> _rename(ThreadRow row) async {
    final chat = _chat!;
    chat.renameError = null;
    await showDialog<void>(
      context: context,
      builder: (context) => _RenameDialog(chat: chat, row: row),
    );
  }

  @override
  Widget build(BuildContext context) {
    final chat = _chat;
    if (chat == null) {
      return Scaffold(
        appBar: AppBar(title: const Text('Chat')),
        body: const Center(child: Text('Sign in and choose a Workspace.')),
      );
    }
    return AnimatedBuilder(
      animation: chat,
      builder: (context, _) {
        final rows = chat.visibleThreads;
        final loading = chat.threadsState == ThreadsState.loading;
        return Scaffold(
          // A tab of the home page, like the others next to it.
          appBar: AppBar(
            centerTitle: false,
            titleSpacing: Navigator.canPop(context) ? null : 20,
            titleTextStyle: Theme.of(context).textTheme.titleLarge,
            title: const Text('Chat'),
          ),
          // It makes room for the choice that it opens.
          floatingActionButton: AnimatedOpacity(
            opacity: _picking ? 0 : 1,
            duration: swapDuration(context),
            child: FloatingActionButton.extended(
              key: const Key('new-chat'),
              onPressed: _newChat,
              icon: const Icon(Icons.add),
              label: const Text('New chat'),
            ),
          ),
          body: SafeArea(
            child: Column(
              children: [
                Padding(
                  padding: const EdgeInsets.fromLTRB(16, 8, 16, 8),
                  child: TextField(
                    key: const Key('thread-search'),
                    controller: _search,
                    textInputAction: TextInputAction.search,
                    decoration: InputDecoration(
                      prefixIcon: const Icon(Icons.search, size: 20),
                      hintText: 'Search threads',
                      filled: true,
                      fillColor: Theme.of(context).colorScheme.surfaceContainer,
                      isDense: true,
                      border: OutlineInputBorder(
                        borderRadius: BorderRadius.circular(14),
                        borderSide: BorderSide.none,
                      ),
                    ),
                    onChanged: (value) => unawaited(chat.search(value)),
                  ),
                ),
                if (loading)
                  const LinearProgressIndicator(semanticsLabel: 'Loading'),
                if (chat.threadsError != null)
                  _ErrorRow(
                    text: chat.threadsError!,
                    action: 'Retry',
                    onAction: chat.loadThreads,
                  ),
                Expanded(
                  child: RefreshIndicator(
                    onRefresh: chat.loadThreads,
                    child: ListView(
                      physics: const AlwaysScrollableScrollPhysics(),
                      padding: const EdgeInsets.only(bottom: 88),
                      children: [
                        if (!loading &&
                            chat.threadsState == ThreadsState.ready &&
                            rows.isEmpty)
                          Padding(
                            padding: const EdgeInsets.all(24),
                            child: Text(
                              chat.query.trim().isEmpty
                                  ? 'No threads yet. Start a new chat.'
                                  : 'No threads match.',
                            ),
                          ),
                        for (final row in rows)
                          ListTile(
                            leading: AgentAvatar(
                              name: row.agent == null
                                  ? ''
                                  : agentLabel(row.agent!),
                              icon: agentIconUri(row.agent),
                            ),
                            title: Text(
                              row.title,
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                            subtitle: Text(
                              row.agent == null
                                  ? 'Agent unavailable'
                                  : agentLabel(row.agent!),
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                              style: Theme.of(context).textTheme.labelMedium,
                            ),
                            trailing: PopupMenuButton<String>(
                              tooltip: 'Thread options',
                              onSelected: (_) => _rename(row),
                              itemBuilder: (_) => const [
                                PopupMenuItem(
                                  value: 'rename',
                                  child: Text('Rename'),
                                ),
                              ],
                            ),
                            onTap: () => _openThread(row),
                          ),
                        if (chat.hasMoreThreads && chat.query.trim().isEmpty)
                          Padding(
                            padding: const EdgeInsets.all(12),
                            child: OutlinedButton(
                              onPressed: loading ? null : chat.moreThreads,
                              child: const Text('Load more threads'),
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
              ],
            ),
          ),
        );
      },
    );
  }
}

class _AgentPicker extends StatelessWidget {
  const _AgentPicker({required this.agents});
  final List<Agent> agents;
  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return SafeArea(
      child: ListView(
        shrinkWrap: true,
        reverse: true,
        padding: const EdgeInsets.fromLTRB(8, 24, 8, 16),
        children: [
          // From the bottom up: the list grows away from the thumb.
          for (final agent in agents.reversed)
            ListTile(
              shape: RoundedRectangleBorder(
                borderRadius: BorderRadius.circular(16),
              ),
              leading: AgentAvatar(
                name: agentLabel(agent),
                icon: agentIconUri(agent),
              ),
              title: Text(agentLabel(agent)),
              subtitle: agent.description.isEmpty
                  ? null
                  : Text(
                      agent.description,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: text.labelMedium,
                    ),
              onTap: () => Navigator.pop(context, agent),
            ),
          if (agents.isEmpty)
            const Padding(
              padding: EdgeInsets.all(16),
              child: Text('No agents to chat with in this Workspace.'),
            ),
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 0, 16, 12),
            child: Semantics(
              header: true,
              child: Text('Chat with', style: text.titleLarge),
            ),
          ),
        ],
      ),
    );
  }
}

class _RenameDialog extends StatefulWidget {
  const _RenameDialog({required this.chat, required this.row});
  final ChatController chat;
  final ThreadRow row;
  @override
  State<_RenameDialog> createState() => _RenameDialogState();
}

class _RenameDialogState extends State<_RenameDialog> {
  late final _title = TextEditingController(text: widget.row.session.title);
  bool _saving = false;

  @override
  void dispose() {
    _title.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    setState(() => _saving = true);
    final ok = await widget.chat.renameThread(widget.row, _title.text);
    if (!mounted) return;
    if (ok) {
      Navigator.pop(context);
    } else {
      setState(() => _saving = false);
    }
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    title: const Text('Rename thread'),
    content: Column(
      mainAxisSize: MainAxisSize.min,
      children: [
        TextField(
          key: const Key('rename-field'),
          controller: _title,
          autofocus: true,
          enabled: !_saving,
          decoration: const InputDecoration(labelText: 'Title'),
          onSubmitted: (_) => _saving ? null : _save(),
        ),
        if (widget.chat.renameError != null)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: Semantics(
              liveRegion: true,
              child: Text(
                widget.chat.renameError!,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            ),
          ),
      ],
    ),
    actions: [
      TextButton(
        onPressed: _saving ? null : () => Navigator.pop(context),
        child: const Text('Cancel'),
      ),
      FilledButton(
        onPressed: _saving ? null : _save,
        child: const Text('Save'),
      ),
    ],
  );
}

class _ErrorRow extends StatelessWidget {
  const _ErrorRow({required this.text, required this.action, this.onAction});
  final String text;
  final String action;
  final Future<void> Function()? onAction;
  @override
  Widget build(BuildContext context) => Semantics(
    liveRegion: true,
    child: Padding(
      padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 4),
      child: Row(
        children: [
          Expanded(
            child: Text(
              text,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            ),
          ),
          if (onAction != null)
            TextButton(onPressed: onAction, child: Text(action)),
        ],
      ),
    ),
  );
}

/// The open conversation. The thread is opened (or drafted) on the controller
/// before this page is pushed; leaving the page only detaches from a run.
class ChatPage extends StatefulWidget {
  const ChatPage({
    super.key,
    required this.client,
    this.chooser = const ImageChooser(),
  });
  final ClientContext client;
  final ImageChooser chooser;
  @override
  State<ChatPage> createState() => _ChatPageState();
}

class _ChatPageState extends State<ChatPage> {
  late final ChatController? _chat = widget.client.chat;
  // The thread this page was opened on; only that one is left with the page.
  late final String? _thread = _chat?.threadId;
  final _text = TextEditingController();
  final _focus = FocusNode();
  final _tray = ImageTray();
  // The messages that were drawn already; only a new one moves in.
  final _shown = <Key>{};
  String? _attachProblem;

  @override
  void initState() {
    super.initState();
    _text.addListener(() => setState(() {}));
  }

  @override
  void dispose() {
    _text.dispose();
    _focus.dispose();
    _leave();
    super.dispose();
  }

  /// Leaving only closes this device's view of a run. Never during the unmount
  /// itself (listeners rebuild), and only for the thread this page showed.
  void _leave() {
    final chat = _chat;
    if (chat == null || chat.threadId != _thread) return;
    scheduleMicrotask(() {
      if (chat.threadId == _thread) chat.leave();
    });
  }

  Future<void> _pick() async {
    final result = await widget.chooser.choose(
      maxImagesPerMessage - _tray.images.length,
    );
    if (!mounted) return;
    var problem = result.problem;
    setState(() {
      for (final image in result.images) {
        try {
          _tray.add(image);
        } on ChatInputError catch (error) {
          problem ??= error.message;
        }
      }
      _attachProblem = problem;
    });
  }

  void _applyRestorable(RestorableTurn turn) {
    _text.text = turn.text;
    _tray.clear();
    for (final image in turn.images) {
      try {
        _tray.add(image);
      } on ChatInputError {
        // Keep text-only restore when an image no longer fits.
      }
    }
    setState(() {});
  }

  Future<void> _send() async {
    final chat = _chat!;
    final text = _text.text;
    final images = List.of(_tray.images);
    unawaited(HapticFeedback.lightImpact());
    setState(() {
      _text.clear();
      _tray.clear();
      _attachProblem = null;
    });
    final sent = await chat.send(text, images);
    if (sent || !mounted) return;
    // Nothing was sent: the turn goes back to the composer.
    setState(() {
      if (_text.text.isEmpty) _text.text = text;
      for (final image in images) {
        try {
          _tray.add(image);
        } on ChatInputError {
          // Another turn was started meanwhile; keep what fits.
        }
      }
    });
  }

  @override
  Widget build(BuildContext context) {
    final chat = _chat;
    if (chat == null || chat.disposed) {
      return Scaffold(
        appBar: AppBar(title: const Text('Chat')),
        body: const Center(child: Text('Sign in and choose a Workspace.')),
      );
    }
    return AnimatedBuilder(
      animation: chat,
      builder: (context, _) {
        final agent = chat.agent;
        final name = agent == null ? 'Agent' : agentLabel(agent);
        final icon = agentIconUri(agent);
        final live = chat.liveReply;
        final items = <ChatMessage>[
          // The composer says that the agent thinks; there is nothing to read yet.
          if (live != null && live.parts.isNotEmpty) live,
          ...chat.messages.reversed,
        ];
        final surfaceLocked = chat.phase != ChatPhase.idle || chat.isPolling;
        // The composer already says that the server is being waited for.
        final notice = chat.isPolling ? null : chat.notice;
        return PopScope(
          onPopInvokedWithResult: (didPop, _) {
            if (didPop && chat.threadId == _thread) chat.leave();
          },
          child: Scaffold(
            appBar: AppBar(title: Text(agent == null ? 'Chat' : name)),
            body: SafeArea(
              child: Column(
                children: [
                  if (chat.openError != null)
                    _ErrorRow(
                      text: chat.openError!,
                      action: 'Retry',
                      onAction: chat.refresh,
                    ),
                  Expanded(
                    child: items.isEmpty
                        ? chat.opening
                              ? const SizedBox.expand()
                              : _Empty(agent: agent, icon: icon)
                        : _messages(
                            context,
                            chat,
                            items,
                            name,
                            icon,
                            surfaceLocked,
                          ),
                  ),
                  FocusSwitcher(
                    alignment: Alignment.bottomLeft,
                    fillsWidth: true,
                    child: notice == null
                        ? const SizedBox(width: double.infinity)
                        : NoticeCard(
                            key: ValueKey((notice.kind, notice.text)),
                            notice: notice,
                            questions: [
                              for (final interrupt in chat.interrupts)
                                if (interrupt.message.isNotEmpty)
                                  interrupt.message,
                            ],
                            restorable: chat.restorableInput,
                            onRefresh: chat.opening ? null : chat.refresh,
                            onRestore: (turn) {
                              _applyRestorable(turn);
                              chat.clearRestorable();
                            },
                          ),
                  ),
                  if (agent == null && chat.threadId != null && !chat.opening)
                    const Padding(
                      padding: EdgeInsets.symmetric(
                        horizontal: 20,
                        vertical: 8,
                      ),
                      child: Text(
                        'This thread\'s agent is not available, so it cannot be continued.',
                      ),
                    ),
                  Composer(
                    chat: chat,
                    agentName: agent == null ? null : name,
                    text: _text,
                    focus: _focus,
                    images: _tray.images,
                    problem: _attachProblem,
                    onPick: _pick,
                    onRemove: (i) => setState(() => _tray.removeAt(i)),
                    onSend: _send,
                  ),
                ],
              ),
            ),
          ),
        );
      },
    );
  }

  Widget _messages(
    BuildContext context,
    ChatController chat,
    List<ChatMessage> items,
    String name,
    Uri? icon,
    bool locked,
  ) {
    // Newest first. An ID can only come twice from a broken history.
    final keys = <Key>[];
    final at = <Key, int>{};
    for (final (index, message) in items.indexed) {
      Key key = ValueKey(message.id);
      if (at.containsKey(key)) key = ValueKey((message.id, index));
      at[key] = index;
      keys.add(key);
    }
    final running = chat.phase != ChatPhase.idle;
    final fresh = {
      for (final (index, key) in keys.indexed)
        if (running && index < 2 && !_shown.contains(key)) key,
    };
    _shown.addAll(keys);
    return SelectionArea(
      child: ListView.builder(
        reverse: true,
        keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
        padding: const EdgeInsets.fromLTRB(20, 16, 20, 16),
        itemCount: items.length + 1,
        findChildIndexCallback: (key) => at[key],
        itemBuilder: (context, index) {
          if (index == items.length) {
            return OrphanSurfacesBlock(chat: chat, locked: locked);
          }
          final message = items[index];
          return Entrance(
            key: keys[index],
            animate: fresh.contains(keys[index]),
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: 10),
              child: ChatMessageBlock(
                chat: chat,
                message: message,
                agentName: name,
                agentIcon: icon,
                locked: locked,
                live: identical(message, chat.liveReply),
              ),
            ),
          );
        },
      ),
    );
  }
}

/// A draft thread: who it is with, and nothing else yet.
class _Empty extends StatelessWidget {
  const _Empty({required this.agent, required this.icon});
  final Agent? agent;
  final Uri? icon;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final agent = this.agent;
    return Center(
      child: SingleChildScrollView(
        keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
        padding: const EdgeInsets.all(32),
        child: Column(
          children: [
            if (agent != null) ...[
              AgentAvatar(name: agentLabel(agent), icon: icon, radius: 28),
              const SizedBox(height: 16),
              if (agent.description.isNotEmpty) ...[
                Text(
                  agent.description,
                  textAlign: TextAlign.center,
                  maxLines: 4,
                  overflow: TextOverflow.ellipsis,
                  style: text.bodyMedium,
                ),
                const SizedBox(height: 8),
              ],
            ],
            Text('Send a message to begin.', style: text.labelMedium),
          ],
        ),
      ),
    );
  }
}
