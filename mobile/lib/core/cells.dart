import 'package:flutter/material.dart';

import 'app_theme.dart';

// The parts that pages outside the conversation are made of: a page is a list
// of groups, a group is a card of rows, and a row says one thing.

/// What a state means to the person who looks at it.
enum Tone { running, success, attention, danger, off }

Color toneColor(BuildContext context, Tone tone) {
  final colors = StatusColors.of(context);
  return switch (tone) {
    Tone.running => colors.running,
    Tone.success => colors.success,
    Tone.attention => colors.attention,
    Tone.danger => colors.danger,
    Tone.off => colors.off,
  };
}

/// A time for the end of a row: the hour today, else the day.
String shortTime(DateTime at, {DateTime? now}) {
  final local = at.toLocal(), today = (now ?? DateTime.now()).toLocal();
  String two(int n) => n.toString().padLeft(2, '0');
  if (local.year == today.year &&
      local.month == today.month &&
      local.day == today.day) {
    return '${two(local.hour)}:${two(local.minute)}';
  }
  return local.year == today.year
      ? '${two(local.month)}-${two(local.day)}'
      : '${local.year}-${two(local.month)}-${two(local.day)}';
}

/// A state as a dot. Color alone says nothing to many people, so the state is
/// always in the words next to it as well.
class StatusDot extends StatelessWidget {
  const StatusDot(this.tone, {super.key});
  final Tone tone;
  @override
  Widget build(BuildContext context) => SizedBox.square(
    dimension: 8,
    child: DecoratedBox(
      decoration: BoxDecoration(
        color: toneColor(context, tone),
        shape: BoxShape.circle,
      ),
    ),
  );
}

/// The scrolling body of a page.
class PageList extends StatelessWidget {
  const PageList({super.key, required this.children, this.controller});
  final List<Widget> children;
  final ScrollController? controller;
  @override
  Widget build(BuildContext context) => ListView(
    controller: controller,
    physics: const AlwaysScrollableScrollPhysics(),
    keyboardDismissBehavior: ScrollViewKeyboardDismissBehavior.onDrag,
    // It scrolls behind the system's bar at the bottom, and ends above it.
    padding: EdgeInsets.fromLTRB(
      16,
      0,
      16,
      32 + MediaQuery.paddingOf(context).bottom,
    ),
    children: children,
  );
}

/// Quiet words: what a page is for, or what follows from a choice.
class Note extends StatelessWidget {
  const Note(this.text, {super.key, this.tone});
  final String text;

  /// Null for plain explanations.
  final Tone? tone;
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(4, 4, 4, 4),
      child: Text(
        text,
        style: theme.textTheme.bodySmall?.copyWith(
          color: tone == null
              ? theme.colorScheme.onSurfaceVariant
              : toneColor(context, tone!),
        ),
      ),
    );
  }
}

/// The name over a group of rows or fields.
class SectionTitle extends StatelessWidget {
  const SectionTitle(this.text, {super.key, this.trailing});
  final String text;
  final Widget? trailing;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.fromLTRB(4, 20, 4, 8),
    child: Row(
      children: [
        Expanded(
          child: Semantics(
            header: true,
            child: Text(text, style: Theme.of(context).textTheme.labelMedium),
          ),
        ),
        if (trailing != null)
          Flexible(
            child: Align(alignment: Alignment.centerRight, child: trailing),
          ),
      ],
    ),
  );
}

/// Rows that belong together, on one card. Shows nothing without rows.
class CellGroup extends StatelessWidget {
  const CellGroup({
    super.key,
    this.title,
    this.footer,
    this.attention = false,
    this.gap = true,
    required this.children,
  });
  final String? title;
  final String? footer;

  /// Space above a group without a title; not after a [SectionTitle].
  final bool gap;

  /// The border says that somebody has to act here.
  final bool attention;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    if (children.isEmpty) return const SizedBox.shrink();
    final theme = Theme.of(context);
    final line = theme.colorScheme.outlineVariant;
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        if (title != null)
          SectionTitle(title!)
        else if (gap)
          const SizedBox(height: 12),
        // A Material of its own, so that the ink of a row stays inside.
        Material(
          color: theme.colorScheme.surfaceContainerLow,
          clipBehavior: Clip.antiAlias,
          shape: RoundedRectangleBorder(
            borderRadius: BorderRadius.circular(16),
            side: BorderSide(
              color: attention
                  ? toneColor(context, Tone.attention).withValues(alpha: 0.4)
                  : line,
            ),
          ),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              for (final (i, child) in children.indexed) ...[
                if (i > 0) Divider(height: 1, indent: 16, color: line),
                child,
              ],
            ],
          ),
        ),
        if (footer != null && footer!.isNotEmpty)
          Padding(padding: const EdgeInsets.only(top: 4), child: Note(footer!)),
      ],
    );
  }
}

/// One row: a thing that can be opened, or a thing that can be done.
class Cell extends StatelessWidget {
  const Cell({
    super.key,
    required this.title,
    this.subtitle,
    this.subtitleLines = 2,
    this.value,
    this.tone,
    this.icon,
    this.leading,
    this.trailing,
    this.onTap,
    this.danger = false,
    this.chevron,
    this.enabled,
  });
  final String title;
  final String? subtitle;
  final int subtitleLines;

  /// A short value at the end of the row.
  final String? value;

  /// The state of the thing, as a dot before its name.
  final Tone? tone;
  final IconData? icon;

  /// In place of [tone] or [icon], such as an avatar.
  final Widget? leading;

  /// In place of the chevron, such as a switch.
  final Widget? trailing;
  final VoidCallback? onTap;

  /// Something that takes away.
  final bool danger;

  /// Whether the row leads somewhere; by default when it can be tapped and has
  /// no [trailing].
  final bool? chevron;

  /// Whether the row looks usable. By default, one that is there to do
  /// something (it has an [icon], takes away or sets [chevron]) does not
  /// without [onTap]; one that only tells something always does.
  final bool? enabled;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final quiet = theme.colorScheme.onSurfaceVariant;
    final red = toneColor(context, Tone.danger);
    final acts = danger || icon != null || chevron != null;
    final enabled = this.enabled ?? (onTap != null || !acts);
    final next = chevron ?? (onTap != null && trailing == null && !danger);
    final lead =
        leading ??
        (tone != null
            ? SizedBox(width: 12, child: Center(child: StatusDot(tone!)))
            : icon != null
            ? Icon(
                icon,
                size: 22,
                color: !enabled
                    ? theme.disabledColor
                    : danger
                    ? red
                    : quiet,
              )
            : null);
    return ListTile(
      enabled: enabled,
      minLeadingWidth: 0,
      horizontalTitleGap: 12,
      minVerticalPadding: 10,
      contentPadding: const EdgeInsets.symmetric(horizontal: 16),
      leading: lead,
      title: Text(
        title,
        maxLines: 2,
        overflow: TextOverflow.ellipsis,
        style: danger && enabled ? TextStyle(color: red) : null,
      ),
      subtitle: subtitle == null || subtitle!.isEmpty
          ? null
          : Text(
              subtitle!,
              maxLines: subtitleLines,
              overflow: TextOverflow.ellipsis,
            ),
      trailing: value == null && trailing == null && !next
          ? null
          : Row(
              mainAxisSize: MainAxisSize.min,
              children: [
                if (value != null)
                  ConstrainedBox(
                    constraints: BoxConstraints(
                      maxWidth: MediaQuery.sizeOf(context).width * 0.4,
                    ),
                    child: Text(
                      value!,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.bodySmall?.copyWith(color: quiet),
                    ),
                  ),
                ?trailing,
                if (next) Icon(Icons.chevron_right, size: 20, color: quiet),
              ],
            ),
      onTap: enabled ? onTap : null,
    );
  }
}

/// A fact about a thing: its name small, the value below and selectable, for
/// values of any length.
class FactCell extends StatelessWidget {
  const FactCell(
    this.label,
    this.value, {
    super.key,
    this.mono = false,
    this.tone,
  });
  final String label;
  final String value;

  /// For IDs, addresses, schedules and the like.
  final bool mono;
  final Tone? tone;
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(16, 10, 16, 10),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(label, style: theme.textTheme.labelSmall),
          const SizedBox(height: 2),
          SelectableText(
            value,
            style: theme.textTheme.bodyMedium?.copyWith(
              fontFamily: mono ? 'monospace' : null,
              fontFamilyFallback: mono ? const ['Menlo', 'Courier'] : null,
              fontSize: mono ? 14 : null,
              color: tone == null ? null : toneColor(context, tone!),
            ),
          ),
        ],
      ),
    );
  }
}

/// The thing a detail page is about.
class DetailHeader extends StatelessWidget {
  const DetailHeader({
    super.key,
    required this.title,
    this.subtitle,
    this.leading,
    this.status,
    this.statusKey,
    this.tone,
  });
  final String title;
  final String? subtitle;
  final Widget? leading;

  /// The state in words, next to a dot in the color of [tone].
  final String? status;
  final Key? statusKey;
  final Tone? tone;
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(4, 8, 4, 8),
      child: Row(
        children: [
          if (leading != null) ...[leading!, const SizedBox(width: 14)],
          Expanded(
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                SelectableText(title, style: theme.textTheme.headlineSmall),
                if (subtitle != null && subtitle!.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.only(top: 2),
                    child: SelectableText(
                      subtitle!,
                      style: theme.textTheme.bodySmall?.copyWith(
                        color: theme.colorScheme.onSurfaceVariant,
                      ),
                    ),
                  ),
                if (status != null)
                  Padding(
                    padding: const EdgeInsets.only(top: 6),
                    child: Row(
                      children: [
                        StatusDot(tone ?? Tone.off),
                        const SizedBox(width: 8),
                        Expanded(
                          child: Text(
                            status!,
                            key: statusKey,
                            style: theme.textTheme.bodySmall,
                          ),
                        ),
                      ],
                    ),
                  ),
              ],
            ),
          ),
        ],
      ),
    );
  }
}

/// Something is being read, in the place where it will show.
class LoadingLine extends StatelessWidget {
  const LoadingLine({super.key, this.label = 'Loading'});
  final String label;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 16),
    child: LinearProgressIndicator(semanticsLabel: label),
  );
}

/// Nothing is here yet, and what to do about it.
class EmptyNote extends StatelessWidget {
  const EmptyNote(this.title, {super.key, this.text});
  final String title;
  final String? text;
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.fromLTRB(24, 48, 24, 24),
      child: Column(
        children: [
          Text(
            title,
            textAlign: TextAlign.center,
            style: theme.textTheme.heading,
          ),
          if (text != null) ...[
            const SizedBox(height: 4),
            Text(
              text!,
              textAlign: TextAlign.center,
              style: theme.textTheme.bodySmall?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
          ],
        ],
      ),
    );
  }
}

/// Fields of a form that belong together, with even space between them.
class FieldGroup extends StatelessWidget {
  const FieldGroup({super.key, this.title, this.note, required this.children});
  final String? title;
  final String? note;
  final List<Widget> children;
  @override
  Widget build(BuildContext context) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      if (title != null) SectionTitle(title!) else const SizedBox(height: 12),
      // The label of the first field sits on its upper edge.
      if (title != null && note == null) const SizedBox(height: 6),
      if (note != null)
        Padding(padding: const EdgeInsets.only(bottom: 8), child: Note(note!)),
      for (final (i, child) in children.indexed) ...[
        if (i > 0) const SizedBox(height: 16),
        child,
      ],
    ],
  );
}
