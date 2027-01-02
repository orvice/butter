import 'package:flutter/material.dart';

import 'cells.dart';
import 'config_resource_controller.dart';
import 'url_validation.dart';

/// A scaffold that shows a configuration controller's write progress, its
/// unconfirmed-change notice and its safe write error.
class ConfigScaffold extends StatelessWidget {
  const ConfigScaffold({
    super.key,
    required this.controller,
    required this.title,
    required this.child,
    this.actions,
  });
  final ConfigResourceController controller;
  final String title;
  final List<Widget>? actions;
  final Widget child;

  @override
  Widget build(BuildContext context) => ListenableBuilder(
    listenable: controller,
    builder: (context, _) => Scaffold(
      appBar: AppBar(title: Text(title), actions: actions),
      body: SafeArea(
        bottom: false,
        child: Column(
          children: [
            if (controller.writing)
              const LinearProgressIndicator(semanticsLabel: 'Saving'),
            if (controller.writeNotice != null)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: Semantics(
                  liveRegion: true,
                  child: Note(
                    controller.writeNotice!,
                    key: const Key('config-write-notice'),
                    tone: Tone.attention,
                  ),
                ),
              ),
            if (controller.writeError != null)
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: 16),
                child: ErrorLine(
                  controller.writeError!,
                  key: const Key('config-write-error'),
                ),
              ),
            Expanded(child: child),
          ],
        ),
      ),
    ),
  );
}

/// A line of text that reports a problem, announced to screen readers.
class ErrorLine extends StatelessWidget {
  const ErrorLine(this.text, {super.key});
  final String text;
  @override
  Widget build(BuildContext context) =>
      Semantics(liveRegion: true, child: Note(text, tone: Tone.danger));
}

/// Keep, replace or clear one stored credential. A stored value is never
/// displayed; a replacement is typed into a masked field.
class SecretField extends StatelessWidget {
  const SecretField({
    super.key,
    required this.label,
    required this.stored,
    required this.edit,
    required this.value,
    required this.onEdit,
    required this.onValue,
    this.enabled = true,
    this.error,
    this.generation = 0,
    this.uncertain = false,
  });
  final String label;
  final bool stored;

  /// The server did not say whether the [stored] value exists.
  final bool uncertain;
  final SecretEdit edit;
  final String value;
  final ValueChanged<SecretEdit> onEdit;
  final ValueChanged<String> onValue;
  final bool enabled;
  final String? error;

  /// Changing it rebuilds the typed field empty (after its value was sent).
  final int generation;

  @override
  Widget build(BuildContext context) {
    // Without a stored value the only choices are none or a new one.
    final choices = stored
        ? SecretEdit.values
        : const [SecretEdit.keep, SecretEdit.replace];
    String name(SecretEdit e) => switch (e) {
      SecretEdit.keep => stored ? 'Keep' : 'None',
      SecretEdit.replace => 'Replace',
      SecretEdit.clear => 'Clear',
    };
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: Theme.of(context).textTheme.titleSmall),
        Note(
          !stored
              ? 'No value is stored.'
              : uncertain
              ? 'A value may be stored; it is never shown.'
              : 'A value is stored and is never shown.',
        ),
        const SizedBox(height: 4),
        SegmentedButton<SecretEdit>(
          key: Key('secret-choice-$label'),
          segments: [
            for (final e in choices)
              ButtonSegment(value: e, label: Text(name(e))),
          ],
          selected: {edit},
          showSelectedIcon: false,
          onSelectionChanged: enabled ? (s) => onEdit(s.first) : null,
        ),
        if (edit == SecretEdit.replace)
          Padding(
            key: ValueKey(generation),
            padding: const EdgeInsets.only(top: 12),
            child: TextFormField(
              key: Key('secret-value-$label'),
              initialValue: value,
              enabled: enabled,
              obscureText: true,
              autocorrect: false,
              enableSuggestions: false,
              autofillHints: const [],
              decoration: InputDecoration(labelText: 'New $label'),
              onChanged: onValue,
            ),
          ),
        if (edit == SecretEdit.clear)
          const Note(
            'The stored value will be removed when you save.',
            tone: Tone.attention,
          ),
        if (error != null) ErrorLine(error!),
      ],
    );
  }
}
