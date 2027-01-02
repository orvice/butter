import 'package:flutter/material.dart';

import 'chat_controller.dart';
import 'last_run_input.dart';

/// Why the thread stands still, and what can be done about it.
///
/// It is given what it says: while it goes away, the controller has already moved
/// on.
class NoticeCard extends StatelessWidget {
  const NoticeCard({
    super.key,
    required this.notice,
    required this.questions,
    required this.restorable,
    required this.onRefresh,
    required this.onRestore,
  });
  final ChatNotice notice;

  /// What the agent asked and waits for.
  final List<String> questions;
  final RestorableTurn? restorable;
  final VoidCallback? onRefresh;
  final void Function(RestorableTurn turn) onRestore;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final refused = notice.kind == NoticeKind.refused;
    final failure = refused || notice.kind == NoticeKind.failed;
    final color = failure
        ? scheme.error
        : notice.kind == NoticeKind.waitingInput
        ? scheme.primary
        : scheme.onSurfaceVariant;
    final canRefresh = switch (notice.kind) {
      NoticeKind.connectionLost ||
      NoticeKind.unconfirmed ||
      NoticeKind.fallback => true,
      _ => false,
    };
    final restorable = this.restorable;
    final canRestore =
        restorable != null &&
        !restorable.isEmpty &&
        restorableNotices.contains(notice.kind);
    final small = theme.textTheme.bodySmall?.copyWith(fontSize: 14);
    final actions = [
      if (canRestore)
        TextButton(
          key: const Key('restore-input'),
          onPressed: () => onRestore(restorable),
          child: const Text('Restore input'),
        ),
      if (canRefresh)
        TextButton(onPressed: onRefresh, child: const Text('Refresh')),
    ];
    return Padding(
      padding: const EdgeInsets.fromLTRB(20, 8, 20, 4),
      child: Row(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.only(top: 6, right: 10),
            child: SizedBox.square(
              dimension: 7,
              child: DecoratedBox(
                decoration: BoxDecoration(color: color, shape: BoxShape.circle),
              ),
            ),
          ),
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              mainAxisSize: MainAxisSize.min,
              children: [
                // An error of the server can be long; the composer stays on the
                // screen.
                ConstrainedBox(
                  constraints: const BoxConstraints(maxHeight: 132),
                  child: SingleChildScrollView(
                    child: Semantics(
                      liveRegion: true,
                      child: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Text(
                            notice.text,
                            style: small?.copyWith(
                              color: failure ? scheme.error : scheme.onSurface,
                            ),
                          ),
                          for (final question in questions)
                            Padding(
                              padding: const EdgeInsets.only(top: 4),
                              child: Text('“$question”', style: small),
                            ),
                          if (canRestore && !refused)
                            Padding(
                              padding: const EdgeInsets.only(top: 4),
                              child: Text(
                                'Sending again starts a new run and may repeat '
                                'side effects on external systems.',
                                style: theme.textTheme.labelSmall,
                              ),
                            ),
                        ],
                      ),
                    ),
                  ),
                ),
                if (actions.isNotEmpty)
                  // In line with the words, not with the button's own padding.
                  Transform.translate(
                    offset: const Offset(-12, 0),
                    child: Wrap(children: actions),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}
