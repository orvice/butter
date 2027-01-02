import 'package:flutter/material.dart';

import '../../app/app_preferences.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';

class SettingsPage extends StatefulWidget {
  const SettingsPage({super.key, required this.preferences});
  final AppPreferences preferences;
  @override
  State<SettingsPage> createState() => _SettingsPageState();
}

class _SettingsPageState extends State<SettingsPage> {
  late ThemeMode _theme = widget.preferences.theme;
  late bool _identifiers = widget.preferences.showIdentifiers;
  bool _dirty = false;
  String? _notice;
  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.preferences,
    builder: (context, _) => Scaffold(
      appBar: AppBar(title: const Text('Appearance and display')),
      body: SafeArea(
        bottom: false,
        child: DraftGuard(
          dirty: _dirty,
          busy: widget.preferences.busy,
          child: PageList(
            children: [
              FieldGroup(
                children: [
                  DropdownButtonFormField<ThemeMode>(
                    initialValue: _theme,
                    isExpanded: true,
                    decoration: const InputDecoration(labelText: 'Theme'),
                    items: [
                      for (final theme in ThemeMode.values)
                        DropdownMenuItem(value: theme, child: Text(theme.name)),
                    ],
                    onChanged: widget.preferences.busy
                        ? null
                        : (value) => setState(() {
                            _theme = value!;
                            _dirty = true;
                            _notice = null;
                          }),
                  ),
                ],
              ),
              CellGroup(
                footer:
                    'Text follows the system font size and screen-reader settings.',
                children: [
                  CheckboxListTile(
                    title: const Text('Show resource identifiers'),
                    subtitle: const Text(
                      'Show Agent IDs in lists. Management details always show IDs.',
                    ),
                    value: _identifiers,
                    onChanged: widget.preferences.busy
                        ? null
                        : (value) => setState(() {
                            _identifiers = value!;
                            _dirty = true;
                            _notice = null;
                          }),
                  ),
                ],
              ),
              const Note(
                'Development client: language support and formal tablet acceptance are not yet confirmed. These settings do not choose a release language or OS minimum.',
              ),
              if (widget.preferences.busy)
                const LoadingLine(label: 'Saving appearance'),
              if (widget.preferences.error != null)
                ErrorLine(widget.preferences.error!),
              if (_notice != null)
                Semantics(liveRegion: true, child: Note(_notice!)),
              const SizedBox(height: 24),
              FilledButton(
                onPressed: widget.preferences.busy
                    ? null
                    : () async {
                        final ok = await widget.preferences.save(
                          theme: _theme,
                          showIdentifiers: _identifiers,
                        );
                        if (mounted && ok) {
                          setState(() {
                            _dirty = false;
                            _notice = 'Appearance saved.';
                          });
                        }
                      },
                child: const Text('Save appearance'),
              ),
            ],
          ),
        ),
      ),
    ),
  );
}
