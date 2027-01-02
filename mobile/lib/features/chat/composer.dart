import 'package:flutter/material.dart';

import '../../core/motion.dart';
import 'chat_controller.dart';
import 'chat_model.dart';
import 'run_request.dart';

/// What the open thread is doing, in a few words; null when it only waits for
/// the next message.
({String text, bool active})? chatActivity(ChatController chat) {
  if (chat.opening) return (text: 'Loading…', active: true);
  if (chat.stopping) return (text: 'Stopping…', active: true);
  if (chat.isPolling) return (text: 'Finishing on the server…', active: true);
  switch (chat.phase) {
    case ChatPhase.sending:
      return (text: 'Sending…', active: true);
    case ChatPhase.streaming:
      final text = switch (chat.liveReply?.parts.lastOrNull) {
        null => 'Thinking…',
        ToolPart(status: ToolStatus.done) => 'Thinking…',
        ToolPart(:final name) when name.isNotEmpty => 'Using $name…',
        ToolPart() => 'Using a tool…',
        _ => 'Writing…',
      };
      return (text: text, active: true);
    case ChatPhase.idle:
      return chat.notice?.kind == NoticeKind.waitingInput
          ? (text: 'Your answer', active: false)
          : null;
  }
}

/// One card for everything about the next message: the text, its images, what
/// the thread is doing, and the one action that is possible now. Its parts
/// change where they are; nothing opens over the conversation.
class Composer extends StatelessWidget {
  const Composer({
    super.key,
    required this.chat,
    required this.agentName,
    required this.text,
    required this.focus,
    required this.images,
    required this.problem,
    required this.onPick,
    required this.onRemove,
    required this.onSend,
  });
  final ChatController chat;
  final String? agentName;
  final TextEditingController text;
  final FocusNode focus;
  final List<ChatImage> images;
  final String? problem;
  final VoidCallback onPick;
  final void Function(int index) onRemove;
  final VoidCallback onSend;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final activity = chatActivity(chat);
    final working = activity?.active ?? false;
    final running = chat.phase != ChatPhase.idle || chat.isPolling;
    final hasTurn = text.text.trim().isNotEmpty || images.isNotEmpty;
    final enabled = chat.agent != null && !chat.isPolling;
    final errors = [?chat.sendError, ?chat.stopError, ?problem];
    return AnimatedContainer(
      duration: settleDuration(context),
      curve: Curves.easeOutCubic,
      margin: const EdgeInsets.fromLTRB(12, 4, 12, 12),
      decoration: BoxDecoration(
        color: scheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(20),
        border: Border.all(
          color: working
              ? scheme.primary.withValues(alpha: 0.28)
              : scheme.outlineVariant,
        ),
        // A warm light behind the card says from the corner of the eye that the
        // agent is at work.
        boxShadow: [
          BoxShadow(
            color: scheme.primary.withValues(alpha: working ? 0.14 : 0),
            blurRadius: 36,
          ),
        ],
      ),
      child: GestureDetector(
        behavior: HitTestBehavior.opaque,
        excludeFromSemantics: true,
        onTap: enabled ? focus.requestFocus : null,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            for (final error in errors)
              Padding(
                padding: const EdgeInsets.fromLTRB(16, 12, 16, 0),
                child: Semantics(
                  liveRegion: true,
                  child: Text(
                    error,
                    style: theme.textTheme.bodySmall?.copyWith(
                      color: scheme.error,
                    ),
                  ),
                ),
              ),
            SmoothSize(
              alignment: Alignment.topCenter,
              child: images.isEmpty
                  ? const SizedBox(width: double.infinity)
                  : _Images(images: images, onRemove: onRemove),
            ),
            TextField(
              key: const Key('composer'),
              controller: text,
              focusNode: focus,
              enabled: enabled,
              minLines: 1,
              maxLines: 6,
              keyboardType: TextInputType.multiline,
              textInputAction: TextInputAction.newline,
              style: theme.textTheme.bodyMedium,
              cursorColor: scheme.primary,
              decoration: InputDecoration(
                hintText: agentName == null ? 'Message' : 'Message $agentName',
                hintStyle: theme.textTheme.bodyMedium?.copyWith(
                  color: scheme.onSurfaceVariant,
                ),
                hintMaxLines: 1,
                // The card is the field: none of what the theme draws around one.
                filled: false,
                border: InputBorder.none,
                enabledBorder: InputBorder.none,
                focusedBorder: InputBorder.none,
                disabledBorder: InputBorder.none,
                isDense: true,
                contentPadding: const EdgeInsets.fromLTRB(16, 14, 16, 4),
              ),
            ),
            Padding(
              padding: const EdgeInsets.fromLTRB(4, 0, 8, 6),
              child: Row(
                children: [
                  IconButton(
                    tooltip: 'Attach image',
                    color: scheme.onSurfaceVariant,
                    iconSize: 22,
                    icon: const Icon(Icons.image_outlined),
                    onPressed: chat.canSend ? onPick : null,
                  ),
                  Expanded(child: _Status(activity: activity)),
                  const SizedBox(width: 8),
                  _Action(
                    running: running,
                    onPressed: running
                        ? (chat.canStop ? () => chat.stopRun() : null)
                        : (chat.canSend && hasTurn ? onSend : null),
                  ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _Status extends StatelessWidget {
  const _Status({required this.activity});
  final ({String text, bool active})? activity;

  @override
  Widget build(BuildContext context) {
    final activity = this.activity;
    final theme = Theme.of(context);
    return Semantics(
      liveRegion: true,
      child: Align(
        alignment: Alignment.centerLeft,
        child: Row(
          children: [
            if (activity != null) ...[
              PulseGlyph(active: activity.active),
              const SizedBox(width: 8),
            ],
            Flexible(
              child: FocusSwitcher(
                child: Text(
                  activity?.text ?? '',
                  key: ValueKey(activity?.text),
                  maxLines: 1,
                  overflow: TextOverflow.ellipsis,
                  style: theme.textTheme.bodySmall?.copyWith(
                    fontSize: 14,
                    fontWeight: FontWeight.w500,
                    color: theme.colorScheme.onSurface,
                  ),
                ),
              ),
            ),
          ],
        ),
      ),
    );
  }
}

/// Send, or Stop while a run is going: one button that changes its word. It
/// lights up when it can be used.
class _Action extends StatelessWidget {
  const _Action({required this.running, required this.onPressed});
  final bool running;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final enabled = onPressed != null;
    final solid = enabled && !running;
    final color = solid
        ? scheme.surface
        : enabled
        ? scheme.onSurface
        : scheme.onSurfaceVariant.withValues(alpha: 0.6);
    return Semantics(
      button: true,
      enabled: enabled,
      label: running ? 'Stop run' : 'Send',
      onTap: onPressed,
      excludeSemantics: true,
      child: InkWell(
        onTap: onPressed,
        borderRadius: BorderRadius.circular(24),
        // The pill is smaller than what a finger needs.
        child: Padding(
          padding: const EdgeInsets.symmetric(vertical: 6),
          child: AnimatedContainer(
            duration: swapDuration(context),
            curve: Curves.easeOutCubic,
            constraints: const BoxConstraints(minHeight: 36),
            padding: const EdgeInsets.symmetric(horizontal: 14),
            decoration: BoxDecoration(
              color: solid
                  ? scheme.onSurface
                  : running
                  ? scheme.surfaceContainerHighest
                  : scheme.onSurface.withValues(alpha: 0),
              borderRadius: BorderRadius.circular(18),
            ),
            child: Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                FocusSwitcher(
                  alignment: Alignment.center,
                  child: Row(
                    key: Key(running ? 'stop-run' : 'send'),
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        running ? 'Stop' : 'Send',
                        style: theme.textTheme.bodySmall?.copyWith(
                          fontSize: 15,
                          fontWeight: FontWeight.w600,
                          color: color,
                        ),
                      ),
                      const SizedBox(width: 6),
                      Icon(
                        running
                            ? Icons.stop_rounded
                            : Icons.arrow_upward_rounded,
                        size: 18,
                        color: color,
                      ),
                    ],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}

class _Images extends StatelessWidget {
  const _Images({required this.images, required this.onRemove});
  final List<ChatImage> images;
  final void Function(int index) onRemove;

  @override
  Widget build(BuildContext context) => SizedBox(
    height: 84,
    child: ListView(
      scrollDirection: Axis.horizontal,
      padding: const EdgeInsets.fromLTRB(12, 12, 12, 0),
      children: [
        for (final (i, image) in images.indexed)
          Padding(
            padding: const EdgeInsets.only(right: 8),
            child: Stack(
              children: [
                ClipRRect(
                  borderRadius: BorderRadius.circular(12),
                  child: Image.memory(
                    image.bytes,
                    width: 72,
                    height: 72,
                    cacheWidth: 216,
                    fit: BoxFit.cover,
                    semanticLabel: 'Image ${i + 1}: ${image.name}',
                  ),
                ),
                Positioned(
                  top: -6,
                  right: -6,
                  child: IconButton(
                    tooltip: 'Remove image ${i + 1}',
                    visualDensity: VisualDensity.compact,
                    iconSize: 20,
                    color: Colors.white,
                    icon: const Icon(
                      Icons.cancel,
                      shadows: [Shadow(blurRadius: 4)],
                    ),
                    onPressed: () => onRemove(i),
                  ),
                ),
              ],
            ),
          ),
      ],
    ),
  );
}
