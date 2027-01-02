import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';

import '../../app/client_context.dart';
import '../../core/cells.dart';
import '../../core/config_widgets.dart';
import '../../core/management_page.dart';
import 'avatar_selector.dart';

class ProfilePage extends StatefulWidget {
  const ProfilePage({super.key, required this.client});
  final ClientContext client;
  @override
  State<ProfilePage> createState() => _ProfilePageState();
}

class _ProfilePageState extends State<ProfilePage> {
  final _profileForm = GlobalKey<FormState>();
  final _passwordForm = GlobalKey<FormState>();
  late final _name = TextEditingController(
    text: widget.client.user!.displayName.isEmpty
        ? widget.client.user!.username
        : widget.client.user!.displayName,
  );
  final _current = TextEditingController();
  final _next = TextEditingController();
  final _confirm = TextEditingController();
  Uint8List? _avatar;
  bool _clearAvatar = false;
  bool _picking = false;
  bool _dirty = false;
  String? _notice;
  String? _localError;
  @override
  void dispose() {
    _name.dispose();
    _current.dispose();
    _next.dispose();
    _confirm.dispose();
    super.dispose();
  }

  Future<void> _pick() async {
    if (_picking || widget.client.busy) return;
    final scope = widget.client.scope;
    setState(() {
      _picking = true;
      _localError = null;
    });
    try {
      final bytes = await AvatarSelector().choose();
      if (!mounted || scope != widget.client.scope || bytes == null) return;
      setState(() {
        _avatar = bytes;
        _clearAvatar = false;
        _dirty = true;
        _notice = null;
      });
    } catch (failure) {
      if (mounted && scope == widget.client.scope) {
        setState(() => _localError = errorMessage(failure));
      }
    } finally {
      if (mounted) setState(() => _picking = false);
    }
  }

  @override
  Widget build(BuildContext context) => ManagementPage(
    client: widget.client,
    title: 'My profile',
    child: AnimatedBuilder(
      animation: widget.client,
      builder: (context, _) {
        final user = widget.client.user;
        final busy = widget.client.busy || _picking;
        return DraftGuard(
          dirty: _dirty,
          busy: busy,
          child: SingleChildScrollView(
            padding: const EdgeInsets.fromLTRB(16, 8, 16, 32),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              children: [
                if (_localError != null) ErrorLine(_localError!),
                if (_notice != null)
                  Semantics(liveRegion: true, child: Note(_notice!)),
                const SizedBox(height: 8),
                Center(child: _avatarView(user?.avatarUrl ?? '')),
                const SizedBox(height: 8),
                Wrap(
                  alignment: WrapAlignment.center,
                  spacing: 8,
                  children: [
                    TextButton.icon(
                      onPressed: busy ? null : _pick,
                      icon: const Icon(Icons.photo_library),
                      label: const Text('Choose avatar'),
                    ),
                    TextButton(
                      onPressed: busy ? null : _removeAvatar,
                      child: const Text('Remove avatar'),
                    ),
                  ],
                ),
                const Note(
                  'PNG, JPEG, GIF or WebP, up to 10 MiB (the server may set a smaller limit). Selecting a photo does not upload it until Save. Uploads require server avatar storage; ask an administrator if unavailable.',
                ),
                Form(
                  key: _profileForm,
                  onChanged: () => setState(() {
                    _dirty = true;
                    _notice = null;
                  }),
                  child: FieldGroup(
                    children: [
                      TextFormField(
                        controller: _name,
                        enabled: !busy,
                        decoration: const InputDecoration(
                          labelText: 'Display name',
                        ),
                        validator: (value) =>
                            value == null || value.trim().isEmpty
                            ? 'Enter a display name.'
                            : null,
                      ),
                      FilledButton(
                        onPressed: busy
                            ? null
                            : () async {
                                if (!_profileForm.currentState!.validate()) {
                                  return;
                                }
                                FocusScope.of(context).unfocus();
                                final ok = await widget.client.saveProfile(
                                  _name.text,
                                  avatar: _avatar,
                                  avatarUrl: _clearAvatar ? '' : null,
                                );
                                if (!mounted || !ok) return;
                                setState(() {
                                  _avatar = null;
                                  _clearAvatar = false;
                                  _dirty =
                                      _current.text.isNotEmpty ||
                                      _next.text.isNotEmpty ||
                                      _confirm.text.isNotEmpty;
                                  _notice = 'Profile saved.';
                                });
                              },
                        child: const Text('Save profile'),
                      ),
                    ],
                  ),
                ),
                CellGroup(
                  title: 'Account',
                  children: [
                    FactCell('Username', user?.username ?? ''),
                    FactCell('User ID', user?.id ?? '', mono: true),
                    if (user?.email.isNotEmpty == true)
                      FactCell('Email (read-only)', user!.email),
                  ],
                ),
                Form(
                  key: _passwordForm,
                  onChanged: () => setState(() {
                    _dirty = true;
                    _notice = null;
                  }),
                  child: FieldGroup(
                    title: 'Change my password',
                    children: [
                      _passwordField(
                        _current,
                        'Current password',
                        busy,
                        AutofillHints.password,
                      ),
                      _passwordField(
                        _next,
                        'New password',
                        busy,
                        AutofillHints.newPassword,
                      ),
                      TextFormField(
                        controller: _confirm,
                        enabled: !busy,
                        obscureText: true,
                        autocorrect: false,
                        enableSuggestions: false,
                        decoration: const InputDecoration(
                          labelText: 'Confirm new password',
                        ),
                        validator: (value) =>
                            value != _next.text ||
                                value == null ||
                                value.isEmpty
                            ? 'Passwords must match.'
                            : null,
                      ),
                      OutlinedButton(
                        onPressed: busy
                            ? null
                            : () async {
                                if (!_passwordForm.currentState!.validate()) {
                                  return;
                                }
                                FocusScope.of(context).unfocus();
                                final current = _current.text;
                                final next = _next.text;
                                // Passwords are never retained after a submission, including failure.
                                _current.clear();
                                _next.clear();
                                _confirm.clear();
                                final ok = await widget.client.changePassword(
                                  current,
                                  next,
                                );
                                if (mounted && ok) {
                                  setState(() => _notice = 'Password changed.');
                                }
                              },
                        child: const Text('Change password'),
                      ),
                    ],
                  ),
                ),
                const SizedBox(height: 12),
                CellGroup(
                  children: [
                    Cell(
                      icon: Icons.logout,
                      title: 'Sign out',
                      danger: true,
                      onTap: busy ? null : _signOut,
                    ),
                  ],
                ),
              ],
            ),
          ),
        );
      },
    ),
  );

  Future<void> _removeAvatar() async {
    if (await confirmChange(
          context,
          'Remove avatar?',
          'The stored avatar URL will be cleared when you save your profile.',
          action: 'Remove',
        ) &&
        mounted) {
      setState(() {
        _avatar = null;
        _clearAvatar = true;
        _dirty = true;
      });
    }
  }

  Future<void> _signOut() async {
    if (await confirmChange(
          context,
          'Sign out?',
          'Clears this account and all in-memory drafts. This does not stop server runs.',
          action: 'Sign out',
        ) &&
        mounted) {
      await widget.client.logout();
    }
  }

  Widget _avatarView(String url) {
    const size = 96.0;
    final colors = Theme.of(context).colorScheme;
    Widget none([_, _, _]) => ColoredBox(
      color: colors.surfaceContainerHighest,
      child: Icon(Icons.person, size: 48, color: colors.onSurfaceVariant),
    );
    final picked = _avatar;
    return Semantics(
      label: 'Profile avatar',
      image: true,
      child: ClipOval(
        child: SizedBox.square(
          dimension: size,
          child: picked != null
              ? Image.memory(picked, fit: BoxFit.cover, errorBuilder: none)
              : !_clearAvatar && url.isNotEmpty
              ? Image.network(url, fit: BoxFit.cover, errorBuilder: none)
              : none(),
        ),
      ),
    );
  }

  Widget _passwordField(
    TextEditingController controller,
    String label,
    bool busy,
    String hint,
  ) => TextFormField(
    controller: controller,
    enabled: !busy,
    obscureText: true,
    autocorrect: false,
    enableSuggestions: false,
    autofillHints: [hint],
    decoration: InputDecoration(labelText: label),
    validator: (value) => value == null || value.isEmpty ? 'Required.' : null,
  );
}
