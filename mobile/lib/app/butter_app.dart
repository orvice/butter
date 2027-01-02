import 'dart:async';

import 'package:flutter/material.dart';

import 'client_context.dart';
import 'app_preferences.dart';
import '../core/app_theme.dart';
import '../core/cells.dart';
import '../core/management_page.dart';
import '../features/profile/profile_page.dart';
import '../features/settings/settings_page.dart';
import '../features/workspaces/workspace_pages.dart';
import 'home_shell.dart';

class ButterApp extends StatefulWidget {
  const ButterApp({super.key, required this.context, this.preferences});
  final ClientContext context;
  final AppPreferences? preferences;
  @override
  State<ButterApp> createState() => _ButterAppState();
}

class _ButterAppState extends State<ButterApp> with WidgetsBindingObserver {
  late final _preferences = widget.preferences ?? AppPreferences();
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    if (widget.preferences == null) unawaited(_preferences.start());
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    if (widget.preferences == null) _preferences.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.resumed) {
      unawaited(widget.context.revalidate());
    }
    if (state == AppLifecycleState.paused) widget.context.suspend();
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: _preferences,
    builder: (context, _) => MaterialApp(
      title: 'Butter Dev',
      themeMode: _preferences.theme,
      theme: appTheme(Brightness.light),
      darkTheme: appTheme(Brightness.dark),
      home: _Home(client: widget.context, preferences: _preferences),
    ),
  );
}

class _Home extends StatelessWidget {
  const _Home({required this.client, required this.preferences});
  final ClientContext client;
  final AppPreferences preferences;

  void _openAppearance(BuildContext context) => Navigator.push<void>(
    context,
    MaterialPageRoute(builder: (_) => SettingsPage(preferences: preferences)),
  );

  void _openProfile(BuildContext context) =>
      openManagementPage(context, client, ProfilePage(client: client));

  Future<void> _changeServer(BuildContext context) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Change server?'),
        content: const Text(
          'This clears your credentials and cached data. It does not stop server runs.',
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(context, false),
            child: const Text('Keep server'),
          ),
          FilledButton(
            onPressed: () => Navigator.pop(context, true),
            child: const Text('Continue'),
          ),
        ],
      ),
    );
    if (confirmed != true || !context.mounted) return;
    await Navigator.push<void>(
      context,
      MaterialPageRoute(
        builder: (context) => Scaffold(
          appBar: AppBar(title: const Text('Server address')),
          body: _ServerForm(
            client: client,
            onSaved: () => Navigator.pop(context),
          ),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: client,
    builder: (context, _) {
      final status = _ClientStatus(client: client);
      if (client.stage == ClientStage.agents) {
        final user = client.user!;
        return HomeShell(
          key: ValueKey(client.workspace!.id),
          client: client,
          preferences: preferences,
          status: status,
          account: [
            Cell(
              icon: Icons.account_circle_outlined,
              title: 'My profile',
              subtitle: user.displayName.isEmpty
                  ? user.username
                  : user.displayName,
              onTap: client.busy ? null : () => _openProfile(context),
            ),
            Cell(
              icon: Icons.palette_outlined,
              title: 'Appearance and display',
              onTap: preferences.busy ? null : () => _openAppearance(context),
            ),
            Cell(
              icon: Icons.cloud_outlined,
              title: 'Change server',
              subtitle: client.address.toString(),
              onTap: client.busy ? null : () => _changeServer(context),
            ),
            Cell(
              icon: Icons.logout,
              title: 'Sign out',
              danger: true,
              onTap: client.busy ? null : client.logout,
            ),
          ],
        );
      }
      return Scaffold(
        appBar: AppBar(
          title: const Text('Butter Dev'),
          actions: [
            IconButton(
              tooltip: 'Appearance and display',
              icon: const Icon(Icons.palette),
              onPressed: preferences.busy
                  ? null
                  : () => _openAppearance(context),
            ),
            if (client.user != null)
              IconButton(
                tooltip: 'My profile',
                icon: const Icon(Icons.account_circle),
                onPressed: client.busy ? null : () => _openProfile(context),
              ),
            if (client.address != null)
              IconButton(
                tooltip: 'Change server',
                icon: const Icon(Icons.settings),
                onPressed: client.busy ? null : () => _changeServer(context),
              ),
            if (client.user != null)
              IconButton(
                tooltip: 'Sign out',
                icon: const Icon(Icons.logout),
                onPressed: client.busy ? null : client.logout,
              ),
          ],
        ),
        body: SafeArea(
          bottom: false,
          child: Column(
            children: [
              status,
              Expanded(
                child: switch (client.stage) {
                  ClientStage.server => _ServerForm(client: client),
                  ClientStage.login => _LoginForm(
                    key: ValueKey(client.address.toString()),
                    client: client,
                  ),
                  _ => _Workspaces(client: client),
                },
              ),
            ],
          ),
        ),
      );
    },
  );
}

/// What the client is busy with, or why something failed.
class _ClientStatus extends StatelessWidget {
  const _ClientStatus({required this.client});
  final ClientContext client;
  @override
  Widget build(BuildContext context) => Column(
    children: [
      if (client.busy) const LinearProgressIndicator(semanticsLabel: 'Loading'),
      if (client.error != null)
        Semantics(
          liveRegion: true,
          child: Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16),
            child: Note(client.error!, tone: Tone.danger),
          ),
        ),
    ],
  );
}

class _ServerForm extends StatefulWidget {
  const _ServerForm({required this.client, this.onSaved});
  final ClientContext client;
  final VoidCallback? onSaved;
  @override
  State<_ServerForm> createState() => _ServerFormState();
}

class _ServerFormState extends State<_ServerForm> {
  final _form = GlobalKey<FormState>();
  late final _address = TextEditingController(
    text: widget.client.address?.toString(),
  );
  @override
  void dispose() {
    _address.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (!_form.currentState!.validate()) return;
    FocusScope.of(context).unfocus();
    await widget.client.setServer(_address.text);
    if (mounted &&
        widget.client.address != null &&
        widget.client.error == null) {
      widget.onSaved?.call();
    }
  }

  @override
  Widget build(BuildContext context) => AnimatedBuilder(
    animation: widget.client,
    builder: (context, _) => ListView(
      padding: const EdgeInsets.all(24),
      children: [
        Text(
          'Connect to Butter',
          style: Theme.of(context).textTheme.headlineSmall,
        ),
        const SizedBox(height: 4),
        Text(
          'Enter your one Butter server address. HTTPS is used by default.',
          style: Theme.of(context).textTheme.labelMedium,
        ),
        const SizedBox(height: 16),
        Form(
          key: _form,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              TextFormField(
                key: const Key('server-address'),
                controller: _address,
                enabled: !widget.client.busy,
                keyboardType: TextInputType.url,
                autocorrect: false,
                decoration: const InputDecoration(
                  labelText: 'Server address',
                  hintText: 'https://butter.example.org',
                ),
                validator: (value) => value == null || value.trim().isEmpty
                    ? 'Enter a server address.'
                    : null,
                onFieldSubmitted: (_) => widget.client.busy ? null : _submit(),
              ),
              const SizedBox(height: 20),
              FilledButton(
                onPressed: widget.client.busy ? null : _submit,
                child: const Text('Verify and save'),
              ),
            ],
          ),
        ),
        if (widget.onSaved != null && widget.client.error != null)
          Padding(
            padding: const EdgeInsets.only(top: 16),
            child: Text(widget.client.error!),
          ),
      ],
    ),
  );
}

class _LoginForm extends StatefulWidget {
  const _LoginForm({super.key, required this.client});
  final ClientContext client;
  @override
  State<_LoginForm> createState() => _LoginFormState();
}

class _LoginFormState extends State<_LoginForm> {
  final _form = GlobalKey<FormState>();
  final _username = TextEditingController();
  final _password = TextEditingController();
  @override
  void dispose() {
    _username.dispose();
    _password.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (!_form.currentState!.validate()) return;
    final password = _password.text;
    _password.clear();
    FocusScope.of(context).unfocus();
    await widget.client.login(_username.text, password);
  }

  @override
  Widget build(BuildContext context) => ListView(
    padding: const EdgeInsets.all(24),
    children: [
      Text('Sign in', style: Theme.of(context).textTheme.headlineSmall),
      Text(
        'to ${widget.client.address}',
        style: Theme.of(context).textTheme.labelMedium,
      ),
      const SizedBox(height: 16),
      Form(
        key: _form,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextFormField(
              key: const Key('username'),
              controller: _username,
              enabled: !widget.client.busy,
              autofillHints: const [AutofillHints.username],
              decoration: const InputDecoration(labelText: 'Username'),
              validator: (value) => value == null || value.trim().isEmpty
                  ? 'Enter your username.'
                  : null,
            ),
            const SizedBox(height: 12),
            TextFormField(
              key: const Key('password'),
              controller: _password,
              enabled: !widget.client.busy,
              obscureText: true,
              autocorrect: false,
              enableSuggestions: false,
              autofillHints: const [AutofillHints.password],
              decoration: const InputDecoration(labelText: 'Password'),
              validator: (value) => value == null || value.isEmpty
                  ? 'Enter your password.'
                  : null,
              onFieldSubmitted: (_) => widget.client.busy ? null : _submit(),
            ),
            const SizedBox(height: 20),
            FilledButton(
              key: const Key('sign-in'),
              onPressed: widget.client.busy ? null : _submit,
              child: const Text('Sign in'),
            ),
          ],
        ),
      ),
      if (widget.client.oauthWaitingFor case final provider?)
        _OAuthWaiting(client: widget.client, provider: provider)
      else if (widget.client.oauthProviders.isNotEmpty)
        _OAuthProviders(client: widget.client),
    ],
  );
}

/// Sign-in through a provider's page in the system browser.
class _OAuthProviders extends StatelessWidget {
  const _OAuthProviders({required this.client});
  final ClientContext client;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 24),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const Divider(),
        const SizedBox(height: 8),
        for (final provider in client.oauthProviders)
          Padding(
            padding: const EdgeInsets.only(top: 8),
            child: OutlinedButton(
              key: Key('oauth-${provider.name}'),
              onPressed: client.busy
                  ? null
                  : () => client.beginOAuth(provider.name),
              child: Text(
                'Continue with ${provider.displayName.isEmpty ? provider.name : provider.displayName}',
              ),
            ),
          ),
      ],
    ),
  );
}

/// Shown while the browser leg is open; the App never sees the provider page.
class _OAuthWaiting extends StatelessWidget {
  const _OAuthWaiting({required this.client, required this.provider});
  final ClientContext client;
  final String provider;
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: 24),
    child: Semantics(
      liveRegion: true,
      child: Card(
        child: Padding(
          padding: const EdgeInsets.all(16),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                'Finish signing in with $provider in your browser.',
                style: Theme.of(context).textTheme.heading,
              ),
              const SizedBox(height: 8),
              const Text('Butter opens again when you are done.'),
              const SizedBox(height: 8),
              Align(
                alignment: Alignment.centerRight,
                child: TextButton(
                  key: const Key('oauth-cancel'),
                  onPressed: client.cancelOAuth,
                  child: const Text('Cancel'),
                ),
              ),
            ],
          ),
        ),
      ),
    ),
  );
}

class _Workspaces extends StatelessWidget {
  const _Workspaces({required this.client});
  final ClientContext client;
  @override
  Widget build(BuildContext context) => RefreshIndicator(
    onRefresh: client.refreshWorkspaces,
    child: PageList(
      children: [
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 4),
          child: Text(
            'Choose Workspace',
            style: Theme.of(context).textTheme.headlineSmall,
          ),
        ),
        if (client.user case final user?)
          Note(
            '${user.displayName.isEmpty ? user.username : user.displayName} on ${client.address}',
          ),
        if (!client.busy && client.workspaces.isEmpty)
          const EmptyNote(
            'No accessible Workspaces. Ask a Workspace owner for access.',
          ),
        CellGroup(
          children: [
            for (final workspace in client.workspaces)
              Cell(
                title: workspace.name,
                subtitle: workspace.description.isNotEmpty
                    ? workspace.description
                    : workspace.id == workspace.name
                    ? null
                    : workspace.id,
                trailing: IconButton(
                  tooltip: 'Manage ${workspace.name}',
                  icon: const Icon(Icons.more_horiz),
                  onPressed: client.busy
                      ? null
                      : () =>
                            openWorkspaceDetails(context, client, workspace.id),
                ),
                onTap: client.busy
                    ? null
                    : () => client.selectWorkspace(workspace.id),
              ),
          ],
        ),
        CellGroup(
          children: [
            Cell(
              icon: Icons.add,
              title: 'Create Workspace',
              chevron: false,
              onTap: client.busy
                  ? null
                  : () => openManagementPage(
                      context,
                      client,
                      WorkspaceFormPage(client: client),
                    ),
            ),
            Cell(
              icon: Icons.refresh,
              title: 'Refresh Workspaces',
              chevron: false,
              onTap: client.busy ? null : client.refreshWorkspaces,
            ),
          ],
        ),
      ],
    ),
  );
}
